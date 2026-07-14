package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/pjy02/dnsproxy-unlock/internal/app"
	"github.com/pjy02/dnsproxy-unlock/internal/dnsproxy"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
	"github.com/pjy02/dnsproxy-unlock/internal/ui"
	"github.com/pjy02/dnsproxy-unlock/internal/upstream"
	"github.com/pjy02/dnsproxy-unlock/internal/version"
)

func main() {
	ctx := context.Background()
	a := app.New(paths.Default())
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "menu" {
		fatal(ui.New(a).Run(ctx))
		return
	}
	var err error
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println(version.String())
	case "help", "--help", "-h":
		usage()
	case "status":
		err = status(ctx, a, has(args, "--json"))
	case "doctor":
		err = doctor(ctx, a, has(args, "--json"))
	case "migrate":
		_, err = a.Config()
		if err == nil {
			fmt.Println("配置已初始化；如检测到旧版 /opt/dnsproxy，已自动导入。")
		}
	case "install":
		_, err = a.InstallDNSProxy(ctx, has(args, "--allow-unverified"))
		if err == nil {
			err = a.InstallService(ctx)
		}
	case "apply":
		var result any
		result, err = a.Apply(ctx, !has(args, "--no-takeover"))
		printJSON(result)
	case "daemon":
		err = dnsproxy.RunDaemon(ctx, a.Paths, a.Store)
	case "dnsproxy":
		err = dnsproxyCommand(ctx, a, args[1:])
	case "rules":
		err = rulesCommand(ctx, a, args[1:])
	case "upstream":
		err = upstreamCommand(ctx, a, args[1:])
	case "service":
		err = serviceCommand(ctx, a, args[1:])
	case "dns":
		err = dnsCommand(ctx, a, args[1:])
	case "timer":
		err = timerCommand(ctx, a, args[1:])
	case "uninstall":
		err = a.Uninstall(ctx, !has(args, "--keep-dns"))
	default:
		err = fmt.Errorf("未知命令: %s", args[0])
	}
	fatal(err)
}

func dnsproxyCommand(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return errors.New("用法: dnsproxy-unlock dnsproxy <install|update|version|rollback>")
	}
	switch args[0] {
	case "install", "update":
		ver, err := a.InstallDNSProxy(ctx, has(args, "--allow-unverified"))
		if err == nil {
			fmt.Println("dnsproxy", ver)
		}
		return err
	case "version":
		cmd := exec.CommandContext(ctx, a.Paths.DNSProxyBinary, "--version")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	case "rollback":
		if err := dnsproxy.NewInstaller(a.Paths).Rollback(); err != nil {
			return err
		}
		if a.Service.Active(ctx, "dnsproxy.service") {
			return a.Service.Control(ctx, "restart")
		}
		return nil
	}
	return fmt.Errorf("未知 dnsproxy 命令: %s", args[0])
}

func rulesCommand(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return errors.New("用法: dnsproxy-unlock rules <list|update|add|remove|preview|ignored|conflicts>")
	}
	switch args[0] {
	case "list":
		cfg, err := a.Config()
		if err == nil {
			printJSON(cfg.RuleSources)
		}
		return err
	case "update":
		result, err := a.UpdateRules(ctx, !has(args, "--no-restart"))
		printJSON(result)
		return err
	case "add":
		if len(args) != 3 && len(args) != 4 {
			return errors.New("用法: rules add <名称> [URL] <上游ID>；省略 URL 时按名称自动推导")
		}
		url, upstreamID := "", args[2]
		if len(args) == 4 {
			url, upstreamID = args[2], args[3]
		}
		item, err := a.AddRuleSource(args[1], url, upstreamID)
		printJSON(item)
		return err
	case "add-builtin":
		if len(args) < 3 {
			return errors.New("用法: rules add-builtin <上游ID> <分组...>")
		}
		return a.AddBuiltinRules(args[2:], args[1])
	case "remove":
		if len(args) != 2 {
			return errors.New("用法: rules remove <ID>")
		}
		return a.RemoveRuleSource(args[1])
	case "preview":
		return printFile(a.Paths.RulesFile)
	case "ignored":
		return printFile(a.Paths.IgnoredFile)
	case "conflicts":
		return printFile(a.Paths.ConflictFile)
	}
	return fmt.Errorf("未知 rules 命令: %s", args[0])
}

func upstreamCommand(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return errors.New("用法: dnsproxy-unlock upstream <list|add|remove|test>")
	}
	switch args[0] {
	case "list":
		cfg, err := a.Config()
		if err == nil {
			printJSON(cfg.Upstreams)
		}
		return err
	case "add":
		if len(args) < 3 || len(args) > 4 {
			return errors.New("用法: upstream add <名称> <地址> [provider]")
		}
		provider := "custom"
		if len(args) == 4 {
			provider = args[3]
		}
		item, err := a.AddUpstream(args[1], args[2], provider)
		printJSON(item)
		return err
	case "remove":
		if len(args) != 2 {
			return errors.New("用法: upstream remove <ID>")
		}
		return a.RemoveUpstream(args[1])
	case "test":
		if len(args) != 2 {
			return errors.New("用法: upstream test <地址>")
		}
		testCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		result, err := upstream.Test(testCtx, upstream.Normalize(args[1]))
		printJSON(result)
		return err
	}
	return fmt.Errorf("未知 upstream 命令: %s", args[0])
}

func serviceCommand(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return errors.New("用法: dnsproxy-unlock service <install|start|stop|restart|status|logs>")
	}
	switch args[0] {
	case "install":
		return a.InstallService(ctx)
	case "start", "stop", "restart":
		return a.StartService(ctx, args[0])
	case "status":
		return a.Runner.Run(ctx, "systemctl", "status", "dnsproxy.service", "--no-pager")
	case "logs":
		params := []string{"-u", "dnsproxy.service", "-n", "100", "--no-pager"}
		if has(args, "--follow") {
			params = []string{"-u", "dnsproxy.service", "-f"}
		}
		return a.Runner.Run(ctx, "journalctl", params...)
	}
	return fmt.Errorf("未知 service 命令: %s", args[0])
}

func dnsCommand(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return errors.New("用法: dnsproxy-unlock dns <show|takeover|restore|backup|backups|fallback|lock|unlock|disable-resolved|enable-resolved>")
	}
	switch args[0] {
	case "show":
		content, link, err := a.SystemDNS.Current()
		if link != "" {
			fmt.Println("symlink:", link)
		}
		fmt.Print(content)
		return err
	case "takeover":
		cfg, err := a.Config()
		if err != nil {
			return err
		}
		return a.SystemDNS.Takeover(ctx, cfg.ListenAddress, cfg.ListenPort, cfg.LockResolvConf)
	case "restore":
		return a.SystemDNS.RestoreOriginal(ctx)
	case "backup":
		backup, err := a.SystemDNS.Backup(ctx, "cli-manual", false)
		printJSON(backup)
		return err
	case "backups":
		backups, err := a.SystemDNS.ListBackups()
		printJSON(backups)
		return err
	case "fallback":
		return a.SystemDNS.WriteFallback(ctx)
	case "lock":
		return a.SystemDNS.Lock(ctx, true)
	case "unlock":
		return a.SystemDNS.Lock(ctx, false)
	case "disable-resolved":
		return a.SystemDNS.DisableResolved(ctx)
	case "enable-resolved":
		return a.SystemDNS.EnableResolved(ctx)
	}
	return fmt.Errorf("未知 dns 命令: %s", args[0])
}

func timerCommand(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return errors.New("用法: dnsproxy-unlock timer <enable|disable|status>")
	}
	switch args[0] {
	case "enable":
		return a.EnableTimer(ctx)
	case "disable":
		return a.Service.DisableTimer(ctx)
	case "status":
		return a.Runner.Run(ctx, "systemctl", "status", "dnsproxy-unlock-update.timer", "--no-pager")
	}
	return fmt.Errorf("未知 timer 命令: %s", args[0])
}

func status(ctx context.Context, a *app.App, jsonOutput bool) error {
	result, err := a.Status(ctx)
	if err != nil {
		return err
	}
	if jsonOutput {
		printJSON(result)
		return nil
	}
	fmt.Printf("dnsproxy: installed=%t running=%t\nsystem DNS: takeover=%t\nrules: groups=%d rules=%d\ntimer: enabled=%t\nlisten: %s\n", result.Installed, result.Running, result.DNSTakenOver, result.RuleSources, result.RuleCount, result.TimerEnabled, result.ListenEndpoint)
	return nil
}

func doctor(ctx context.Context, a *app.App, jsonOutput bool) error {
	checks := a.Doctor(ctx)
	if jsonOutput {
		printJSON(checks)
		return nil
	}
	failed := false
	for _, check := range checks {
		icon := "OK"
		if !check.OK {
			icon, failed = "FAIL", true
		}
		fmt.Printf("[%s] %-18s %s\n", icon, check.Name, check.Details)
	}
	if failed {
		return errors.New("健康检查存在失败项目")
	}
	return nil
}

func printJSON(value any) {
	if value == nil {
		return
	}
	data, _ := json.MarshalIndent(value, "", "  ")
	fmt.Println(string(data))
}

func printFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	fmt.Print(string(data))
	return nil
}

func has(args []string, wanted string) bool {
	for _, arg := range args {
		if arg == wanted {
			return true
		}
	}
	return false
}

func fatal(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(strings.TrimSpace(`dnsproxy-unlock - AdGuard dnsproxy DNS 分流管理工具

用法:
  dnsproxy-unlock                       打开交互菜单
  dnsproxy-unlock install               安装 dnsproxy 和 systemd 服务
  dnsproxy-unlock apply [--no-takeover] 更新规则、启动服务并安全应用
  dnsproxy-unlock status [--json]       查看状态
  dnsproxy-unlock doctor [--json]       一键诊断
  dnsproxy-unlock dnsproxy ...          管理 dnsproxy 二进制
  dnsproxy-unlock upstream ...          管理解锁上游
  dnsproxy-unlock rules ...             管理和更新规则
  dnsproxy-unlock service ...           管理 systemd 服务
  dnsproxy-unlock dns ...               管理系统 DNS 和备份
  dnsproxy-unlock timer ...             管理自动更新
  dnsproxy-unlock migrate               导入旧版 /opt/dnsproxy 配置
  dnsproxy-unlock uninstall             恢复 DNS 后卸载服务
  dnsproxy-unlock version               显示版本

运行 dnsproxy-unlock <命令> 可查看子命令错误提示。
`) + "\n")
}
