package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/pjy02/dnsproxy-unlock/internal/atomicfile"
	"github.com/pjy02/dnsproxy-unlock/internal/command"
	"github.com/pjy02/dnsproxy-unlock/internal/config"
	"github.com/pjy02/dnsproxy-unlock/internal/dnsproxy"
	"github.com/pjy02/dnsproxy-unlock/internal/model"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
	"github.com/pjy02/dnsproxy-unlock/internal/platform"
	"github.com/pjy02/dnsproxy-unlock/internal/resolver"
	"github.com/pjy02/dnsproxy-unlock/internal/rules"
	"github.com/pjy02/dnsproxy-unlock/internal/service"
	"github.com/pjy02/dnsproxy-unlock/internal/systemdns"
	"github.com/pjy02/dnsproxy-unlock/internal/upstream"
)

type App struct {
	Paths     paths.Paths
	Store     *config.Store
	Rules     *rules.Manager
	Service   *service.Manager
	SystemDNS *systemdns.Manager
	Runner    command.Runner
}

type Status struct {
	Installed      bool
	Running        bool
	TimerEnabled   bool
	DNSTakenOver   bool
	RuleSources    int
	RuleCount      int
	ConfigPath     string
	RulesPath      string
	ListenEndpoint string
}

type Check struct {
	Name    string
	OK      bool
	Details string
}

func New(p paths.Paths) *App {
	return &App{
		Paths:     p,
		Store:     config.New(p),
		Rules:     rules.New(p),
		Service:   service.New(p),
		SystemDNS: systemdns.New(p),
		Runner:    command.New(),
	}
}

func (a *App) RequireSystem() error {
	if a.Paths.Root != "" {
		return nil
	}
	if runtime.GOOS != "linux" {
		return errors.New("dnsproxy-unlock 的系统管理功能仅支持 Linux")
	}
	if !platform.IsRoot() {
		return errors.New("该操作需要 root 权限，请使用 sudo")
	}
	if !a.Runner.Exists("systemctl") {
		return errors.New("系统没有 systemctl，本项目当前需要 systemd")
	}
	return nil
}

func (a *App) Status(ctx context.Context) (Status, error) {
	cfg, err := a.Store.Load()
	if err != nil {
		return Status{}, err
	}
	_, installErr := os.Stat(a.Paths.DNSProxyBinary)
	status := Status{
		Installed:      installErr == nil,
		ConfigPath:     a.Paths.ConfigFile,
		RulesPath:      a.Paths.RulesFile,
		ListenEndpoint: net.JoinHostPort(cfg.ListenAddress, fmt.Sprint(cfg.ListenPort)),
		DNSTakenOver:   a.SystemDNS.IsTakenOver(cfg.ListenAddress, cfg.ListenPort),
	}
	for _, source := range cfg.RuleSources {
		if source.Enabled {
			status.RuleSources++
		}
	}
	if data, err := os.ReadFile(a.Paths.RulesFile); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "[/") {
				status.RuleCount++
			}
		}
	}
	if runtime.GOOS == "linux" && a.Runner.Exists("systemctl") {
		status.Running = a.Service.Active(ctx, "dnsproxy.service")
		status.TimerEnabled = a.Service.Enabled(ctx, "dnsproxy-unlock-update.timer")
	}
	return status, nil
}

func (a *App) InstallDNSProxy(ctx context.Context, allowUnverified bool) (string, error) {
	if err := a.RequireSystem(); err != nil {
		return "", err
	}
	return dnsproxy.NewInstaller(a.Paths).InstallLatest(ctx, allowUnverified)
}

func (a *App) InstallService(ctx context.Context) error {
	if err := a.RequireSystem(); err != nil {
		return err
	}
	cfg, err := a.Store.Load()
	if err != nil {
		return err
	}
	return a.Service.Install(ctx, cfg)
}

func (a *App) UpdateRules(ctx context.Context, restart bool) (rules.UpdateResult, error) {
	if err := a.RequireSystem(); err != nil {
		return rules.UpdateResult{}, err
	}
	cfg, err := a.Store.Load()
	if err != nil {
		return rules.UpdateResult{}, err
	}
	result, err := a.Rules.Update(ctx, cfg)
	if err != nil {
		return result, err
	}
	if restart && a.Service.Active(ctx, "dnsproxy.service") && result.Changed {
		if err := a.Service.Control(ctx, "restart"); err != nil {
			return result, err
		}
	}
	return result, nil
}

func (a *App) Apply(ctx context.Context, takeover bool) (result rules.UpdateResult, err error) {
	if err = a.RequireSystem(); err != nil {
		return result, err
	}
	cfg, err := a.Store.Load()
	if err != nil {
		return result, err
	}
	wasRunning := a.Service.Active(ctx, "dnsproxy.service")
	wasTakenOver := a.SystemDNS.IsTakenOver(cfg.ListenAddress, cfg.ListenPort)
	if !wasRunning {
		if conflicts := a.PortConflicts(ctx, cfg.ListenAddress, cfg.ListenPort); len(conflicts) > 0 {
			return result, fmt.Errorf("监听地址 %s:%d 存在端口冲突:\n%s", cfg.ListenAddress, cfg.ListenPort, strings.Join(conflicts, "\n"))
		}
	}
	oldRules, oldRulesErr := os.ReadFile(a.Paths.RulesFile)
	rollbackRules := func() {
		if oldRulesErr == nil {
			_ = atomicfile.Write(a.Paths.RulesFile, oldRules, 0o600)
		} else {
			_ = os.Remove(a.Paths.RulesFile)
		}
	}
	recoverService := func() error {
		rollbackRules()
		action := "stop"
		if wasRunning {
			action = "restart"
		}
		serviceErr := a.Service.Control(ctx, action)
		if !wasTakenOver {
			return serviceErr
		}

		keepTakeover := wasRunning && serviceErr == nil
		if keepTakeover {
			checkCtx, checkCancel := context.WithTimeout(ctx, 5*time.Second)
			_, _, checkErr := resolver.Health(checkCtx, cfg.ListenAddress, cfg.ListenPort, "cloudflare.com")
			checkCancel()
			keepTakeover = checkErr == nil
		}
		if keepTakeover {
			return nil
		}
		return errors.Join(serviceErr, a.SystemDNS.RestoreOriginal(ctx))
	}
	result, err = a.Rules.Update(ctx, cfg)
	if err != nil {
		return result, err
	}
	if err = a.Service.Install(ctx, cfg); err != nil {
		rollbackRules()
		if !wasRunning && wasTakenOver {
			err = errors.Join(err, a.SystemDNS.RestoreOriginal(ctx))
		}
		return result, err
	}
	action := "start"
	if wasRunning {
		action = "restart"
	}
	if err = a.Service.Control(ctx, action); err != nil {
		recoveryErr := recoverService()
		return result, errors.Join(err, recoveryErr)
	}
	healthCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, _, err = resolver.Health(healthCtx, cfg.ListenAddress, cfg.ListenPort, "cloudflare.com")
	cancel()
	if err != nil {
		recoveryErr := recoverService()
		return result, errors.Join(fmt.Errorf("dnsproxy 健康检查失败，未接管系统 DNS，规则已回滚: %w", err), recoveryErr)
	}
	if takeover {
		preTakeover, backupErr := a.SystemDNS.Backup(ctx, "snapshot-before-apply", false)
		if backupErr != nil {
			return result, fmt.Errorf("接管前 DNS 快照失败: %w", backupErr)
		}
		if err = a.SystemDNS.Takeover(ctx, cfg.ListenAddress, cfg.ListenPort, cfg.LockResolvConf); err != nil {
			return result, err
		}
		verifyCtx, verifyCancel := context.WithTimeout(ctx, 8*time.Second)
		_, verifyErr := net.DefaultResolver.LookupHost(verifyCtx, "example.com")
		verifyCancel()
		if verifyErr != nil {
			restoreErr := a.SystemDNS.Restore(ctx, preTakeover)
			return result, errors.Join(fmt.Errorf("接管后的系统解析验证失败，已恢复接管前 DNS: %w", verifyErr), restoreErr)
		}
	}
	return result, nil
}

func (a *App) StartService(ctx context.Context, action string) error {
	if err := a.RequireSystem(); err != nil {
		return err
	}
	if action == "start" && !a.Service.Active(ctx, "dnsproxy.service") {
		cfg, err := a.Store.Load()
		if err != nil {
			return err
		}
		if conflicts := a.PortConflicts(ctx, cfg.ListenAddress, cfg.ListenPort); len(conflicts) > 0 {
			return fmt.Errorf("端口冲突:\n%s", strings.Join(conflicts, "\n"))
		}
	}
	return a.Service.Control(ctx, action)
}

func (a *App) PortConflicts(ctx context.Context, address string, port int) []string {
	endpoint := net.JoinHostPort(address, fmt.Sprint(port))
	var conflicts []string
	if listener, err := net.Listen("tcp", endpoint); err != nil {
		conflicts = append(conflicts, "TCP "+endpoint+": "+err.Error())
	} else {
		_ = listener.Close()
	}
	if listener, err := net.ListenPacket("udp", endpoint); err != nil {
		conflicts = append(conflicts, "UDP "+endpoint+": "+err.Error())
	} else {
		_ = listener.Close()
	}
	if len(conflicts) == 0 || !a.Runner.Exists("ss") {
		return conflicts
	}
	output, err := a.Runner.Output(ctx, "ss", "-H", "-lntup")
	if err != nil {
		return conflicts
	}
	portSuffix := ":" + fmt.Sprint(port)
	details := []string{}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "dnsproxy") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		local := fields[4]
		if !strings.HasSuffix(local, portSuffix) {
			continue
		}
		wildcard := strings.HasPrefix(local, "0.0.0.0:") || strings.HasPrefix(local, "[::]:") || strings.HasPrefix(local, "*:") || strings.HasPrefix(local, ":::")
		desiredWildcard := address == "0.0.0.0" || address == "::" || address == "*"
		exact := local == address+portSuffix || local == "["+address+"]"+portSuffix
		if wildcard || desiredWildcard || exact {
			details = append(details, line)
		}
	}
	if len(details) > 0 {
		return details
	}
	return conflicts
}

func (a *App) Health(ctx context.Context, domain string) ([]string, time.Duration, error) {
	cfg, err := a.Store.Load()
	if err != nil {
		return nil, 0, err
	}
	return resolver.Health(ctx, cfg.ListenAddress, cfg.ListenPort, domain)
}

func (a *App) AddUpstream(name, address, provider string) (model.Upstream, error) {
	address = upstream.Normalize(address)
	if err := upstream.Validate(address); err != nil {
		return model.Upstream{}, err
	}
	cfg, err := a.Store.Load()
	if err != nil {
		return model.Upstream{}, err
	}
	id := model.Slug(name)
	if id == "" {
		return model.Upstream{}, errors.New("上游名称无效")
	}
	item := model.Upstream{ID: id, Name: name, Address: address, Provider: provider, Enabled: true}
	replaced := false
	for idx := range cfg.Upstreams {
		if cfg.Upstreams[idx].ID == id {
			cfg.Upstreams[idx] = item
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.Upstreams = append(cfg.Upstreams, item)
	}
	return item, a.Store.Save(cfg)
}

func (a *App) RemoveUpstream(id string) error {
	cfg, err := a.Store.Load()
	if err != nil {
		return err
	}
	for _, source := range cfg.RuleSources {
		if source.UpstreamID == id {
			return fmt.Errorf("上游仍被规则源 %s 使用", source.Name)
		}
	}
	filtered := cfg.Upstreams[:0]
	for _, item := range cfg.Upstreams {
		if item.ID != id {
			filtered = append(filtered, item)
		}
	}
	if len(filtered) == len(cfg.Upstreams) {
		return fmt.Errorf("没有找到上游: %s", id)
	}
	cfg.Upstreams = filtered
	return a.Store.Save(cfg)
}

func (a *App) AddBuiltinRules(names []string, upstreamID string) error {
	cfg, err := a.Store.Load()
	if err != nil {
		return err
	}
	foundUpstream := false
	for _, item := range cfg.Upstreams {
		if item.ID == upstreamID && item.Enabled {
			foundUpstream = true
		}
	}
	if !foundUpstream {
		return fmt.Errorf("上游不存在或未启用: %s", upstreamID)
	}
	selected := map[string]bool{}
	for _, name := range names {
		selected[name] = true
	}
	priority := nextPriority(cfg.RuleSources)
	for _, name := range model.BuiltinRuleNames {
		if !selected[name] {
			continue
		}
		rule := model.BuiltinRule(name, upstreamID, priority)
		priority += 10
		replaced := false
		for idx := range cfg.RuleSources {
			if cfg.RuleSources[idx].ID == rule.ID {
				rule.Priority = cfg.RuleSources[idx].Priority
				cfg.RuleSources[idx] = rule
				replaced = true
			}
		}
		if !replaced {
			cfg.RuleSources = append(cfg.RuleSources, rule)
		}
	}
	return a.Store.Save(cfg)
}

func (a *App) AddRuleSource(name, url, upstreamID string) (model.RuleSource, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.RuleSource{}, errors.New("规则源名称不能为空")
	}
	if strings.TrimSpace(url) == "" {
		url = model.RuleURL(name)
	}
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return model.RuleSource{}, errors.New("规则 URL 必须使用 http:// 或 https://")
	}
	cfg, err := a.Store.Load()
	if err != nil {
		return model.RuleSource{}, err
	}
	id := model.Slug(name)
	item := model.RuleSource{ID: id, Name: name, URL: url, UpstreamID: upstreamID, Enabled: true, Priority: nextPriority(cfg.RuleSources)}
	for idx := range cfg.RuleSources {
		if cfg.RuleSources[idx].ID == id {
			item.Priority = cfg.RuleSources[idx].Priority
			cfg.RuleSources[idx] = item
			return item, a.Store.Save(cfg)
		}
	}
	cfg.RuleSources = append(cfg.RuleSources, item)
	return item, a.Store.Save(cfg)
}

func (a *App) DetectDefaultDNS(ctx context.Context) (upstreams, bootstraps []string) {
	hasIPv4, hasIPv6 := true, false
	if a.Runner.Exists("ip") {
		_, ipv4Err := a.Runner.Output(ctx, "ip", "-4", "route", "get", "1.1.1.1")
		_, ipv6Err := a.Runner.Output(ctx, "ip", "-6", "route", "get", "2606:4700:4700::1111")
		hasIPv4, hasIPv6 = ipv4Err == nil, ipv6Err == nil
	}
	if hasIPv4 {
		upstreams = append(upstreams, "1.1.1.1:53", "8.8.8.8:53")
		bootstraps = append(bootstraps, "1.1.1.1:53", "8.8.8.8:53")
	}
	if hasIPv6 {
		upstreams = append(upstreams, "[2606:4700:4700::1111]:53", "[2001:4860:4860::8888]:53")
		bootstraps = append(bootstraps, "[2606:4700:4700::1111]:53", "[2001:4860:4860::8888]:53")
	}
	if len(upstreams) == 0 {
		upstreams = []string{"1.1.1.1:53", "8.8.8.8:53"}
		bootstraps = append([]string(nil), upstreams...)
	}
	return upstreams, bootstraps
}

func (a *App) RemoveRuleSource(id string) error {
	cfg, err := a.Store.Load()
	if err != nil {
		return err
	}
	filtered := cfg.RuleSources[:0]
	for _, source := range cfg.RuleSources {
		if source.ID != id {
			filtered = append(filtered, source)
		}
	}
	if len(filtered) == len(cfg.RuleSources) {
		return fmt.Errorf("没有找到规则源: %s", id)
	}
	cfg.RuleSources = filtered
	return a.Store.Save(cfg)
}

func (a *App) ConfigureDefaultDNS(upstreams, bootstraps []string) error {
	if len(upstreams) == 0 {
		return errors.New("默认 DNS 不能为空")
	}
	for idx := range upstreams {
		upstreams[idx] = upstream.Normalize(upstreams[idx])
		if err := upstream.Validate(upstreams[idx]); err != nil {
			return err
		}
	}
	for idx := range bootstraps {
		bootstraps[idx] = upstream.Normalize(bootstraps[idx])
		if err := upstream.Validate(bootstraps[idx]); err != nil {
			return fmt.Errorf("bootstrap DNS 无效: %w", err)
		}
	}
	cfg, err := a.Store.Load()
	if err != nil {
		return err
	}
	cfg.DefaultUpstreams, cfg.BootstrapUpstreams = upstreams, bootstraps
	return a.Store.Save(cfg)
}

func (a *App) EnableTimer(ctx context.Context) error {
	if err := a.RequireSystem(); err != nil {
		return err
	}
	cfg, err := a.Store.Load()
	if err != nil {
		return err
	}
	return a.Service.EnableTimer(ctx, cfg)
}

func (a *App) Doctor(ctx context.Context) []Check {
	checks := []Check{{Name: "Linux", OK: runtime.GOOS == "linux", Details: runtime.GOOS}, {Name: "root", OK: platform.IsRoot() || a.Paths.Root != "", Details: "系统管理操作需要 root"}}
	checks = append(checks, Check{Name: "systemd", OK: a.Runner.Exists("systemctl"), Details: "需要 systemctl"})
	cfg, err := a.Store.Load()
	checks = append(checks, Check{Name: "配置", OK: err == nil, Details: errorText(err, a.Paths.ConfigFile)})
	_, err = os.Stat(a.Paths.DNSProxyBinary)
	checks = append(checks, Check{Name: "dnsproxy", OK: err == nil, Details: errorText(err, a.Paths.DNSProxyBinary)})
	if cfg != nil {
		_, latency, healthErr := a.Health(ctx, "cloudflare.com")
		checks = append(checks, Check{Name: "DNS 解析", OK: healthErr == nil, Details: errorText(healthErr, latency.String())})
		checks = append(checks, Check{Name: "系统 DNS", OK: a.SystemDNS.IsTakenOver(cfg.ListenAddress, cfg.ListenPort), Details: "是否由 dnsproxy 接管"})
	}
	if a.Runner.Exists("ss") {
		output, portErr := a.Runner.Output(ctx, "ss", "-H", "-lntup")
		portLines := []string{}
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Fields(line)
			localAddress := ""
			if len(fields) > 4 {
				localAddress = fields[4]
			}
			if strings.Contains(line, ":53 ") || strings.HasSuffix(localAddress, ":53") {
				portLines = append(portLines, line)
			}
		}
		checks = append(checks, Check{Name: "53 端口检查", OK: portErr == nil, Details: strings.Join(portLines, " | ")})
	}
	return checks
}

func (a *App) Uninstall(ctx context.Context, restoreDNS bool) error {
	if err := a.RequireSystem(); err != nil {
		return err
	}
	if restoreDNS {
		if err := a.SystemDNS.RestoreOriginal(ctx); err != nil {
			return fmt.Errorf("为避免卸载后 DNS 失效，恢复系统 DNS 失败，已停止卸载: %w", err)
		}
	}
	_ = a.Service.Control(ctx, "stop")
	_ = a.Service.DisableTimer(ctx)
	for _, path := range []string{a.Paths.ServiceFile, a.Paths.UpdateServiceFile, a.Paths.UpdateTimerFile, a.Paths.DNSProxyBinary, a.Paths.DNSProxyPrevious} {
		_ = os.Remove(path)
	}
	_ = a.Runner.Run(ctx, "systemctl", "daemon-reload")
	return nil
}

func (a *App) Config() (*model.Config, error) { return a.Store.Load() }

func (a *App) SaveConfig(cfg *model.Config) error { return a.Store.Save(cfg) }

func (a *App) LegacyScript() string {
	for _, candidate := range []string{a.Paths.LegacyMenu, filepath.Join(filepath.Dir(a.Paths.ManagerBinary), "dnsproxy-unlock.sh"), filepath.Join(a.Paths.LegacyDir, "dnsproxy-unlock.sh")} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func SortUpstreams(values []model.Upstream) {
	sort.Slice(values, func(i, j int) bool { return values[i].Name < values[j].Name })
}

func nextPriority(values []model.RuleSource) int {
	result := 10
	for _, item := range values {
		if item.Priority >= result {
			result = item.Priority + 10
		}
	}
	return result
}

func errorText(err error, success string) string {
	if err != nil {
		return err.Error()
	}
	return success
}
