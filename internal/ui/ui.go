package ui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/pjy02/dnsproxy-unlock/internal/app"
	"github.com/pjy02/dnsproxy-unlock/internal/model"
	"github.com/pjy02/dnsproxy-unlock/internal/resolver"
	"github.com/pjy02/dnsproxy-unlock/internal/upstream"
	"github.com/pjy02/dnsproxy-unlock/internal/version"
)

const (
	reset  = "\033[0m"
	cyan   = "\033[36m"
	blue   = "\033[34m"
	green  = "\033[32m"
	yellow = "\033[33m"
	red    = "\033[31m"
	bold   = "\033[1m"
)

type UI struct {
	App      *app.App
	Reader   *bufio.Reader
	NoColor  bool
	closed   bool
	rendered bool
}

func New(a *app.App) *UI {
	return &UI{App: a, Reader: bufio.NewReader(os.Stdin), NoColor: os.Getenv("NO_COLOR") != ""}
}

func (u *UI) Run(ctx context.Context) error {
	for {
		if u.closed {
			return nil
		}
		status, statusErr := u.App.Status(ctx)
		u.clear()
		u.dashboard(status, statusErr)
		fmt.Println()
		u.box("主菜单", []string{
			" 1) 快速开始 / 一键配置",
			" 2) DNS 服务管理",
			" 3) 解锁上游管理",
			" 4) 在线规则管理",
			" 5) 系统 DNS 管理",
			" 6) 自动更新与计划任务",
			" 7) 测试、诊断与日志",
			" 8) 备份与恢复",
			" 9) 高级设置",
			"10) 程序更新与卸载",
			" 0) 退出",
		})
		choice := u.ask("请选择")
		if u.closed {
			return nil
		}
		switch choice {
		case "1":
			u.quickSetup(ctx)
		case "2":
			u.serviceMenu(ctx)
		case "3":
			u.upstreamMenu(ctx)
		case "4":
			u.rulesMenu(ctx)
		case "5":
			u.dnsMenu(ctx)
		case "6":
			u.timerMenu(ctx)
		case "7":
			u.diagnosticsMenu(ctx)
		case "8":
			u.backupMenu(ctx)
		case "9":
			u.advancedMenu(ctx)
		case "10":
			u.updateMenu(ctx)
		case "0", "q", "quit", "exit":
			return nil
		default:
			u.warn("无效选项")
			u.pause()
		}
	}
}

func (u *UI) dashboard(status app.Status, err error) {
	fmt.Println(u.color(cyan+bold, "╔"+strings.Repeat("═", 58)+"╗"))
	fmt.Println(u.color(cyan+bold, "║") + centerVisible("AdGuard dnsproxy · DNS 分流解锁管理工具 v2", 58) + u.color(cyan+bold, "║"))
	fmt.Println(u.color(cyan+bold, "╠"+strings.Repeat("═", 58)+"╣"))
	if err != nil {
		u.dashboardLine("状态", u.color(red, "读取失败: "+err.Error()))
	} else {
		u.dashboardLine("dnsproxy", u.state(status.Installed, "已安装", "未安装"))
		u.dashboardLine("服务状态", u.state(status.Running, "运行中", "未运行"))
		u.dashboardLine("系统 DNS", u.state(status.DNSTakenOver, "已接管", "未接管"))
		u.dashboardLine("在线规则", fmt.Sprintf("%d 个分组 / %d 条规则", status.RuleSources, status.RuleCount))
		u.dashboardLine("自动更新", u.state(status.TimerEnabled, "已启用", "未启用"))
	}
	fmt.Println(u.color(cyan+bold, "╚"+strings.Repeat("═", 58)+"╝"))
}

func (u *UI) dashboardLine(label, value string) {
	content := "  " + padVisible(label, 14) + value
	fmt.Println(u.color(cyan+bold, "║") + padVisible(content, 58) + u.color(cyan+bold, "║"))
}

func (u *UI) quickSetup(ctx context.Context) {
	u.clear()
	u.title("快速开始 / 一键配置")
	fmt.Println("流程：安装 dnsproxy → 配置解锁上游 → 选择规则 → 健康检查 → 接管系统 DNS")
	if !u.confirm("确认开始", true) {
		return
	}
	status, _ := u.App.Status(ctx)
	if !status.Installed {
		u.info("正在下载并校验 AdGuard dnsproxy...")
		ver, err := u.App.InstallDNSProxy(ctx, false)
		if !u.result(err, "dnsproxy 已安装: "+ver) {
			u.pause()
			return
		}
	}
	cfg, err := u.App.Config()
	if err != nil {
		u.result(err, "")
		u.pause()
		return
	}
	upstreamID := ""
	if len(cfg.Upstreams) > 0 && u.confirm("使用已有的第一个解锁上游 "+cfg.Upstreams[0].Name, true) {
		upstreamID = cfg.Upstreams[0].ID
	} else {
		upstreamID = u.promptUpstreamPreset()
		if upstreamID == "" {
			return
		}
	}
	names := u.selectBuiltinRules()
	if len(names) == 0 {
		u.warn("没有选择规则分组")
		u.pause()
		return
	}
	if !u.result(u.App.AddBuiltinRules(names, upstreamID), "规则分组已保存") {
		u.pause()
		return
	}
	fmt.Println()
	fmt.Println("即将执行：更新规则、安装 systemd 服务、启动并测试 dnsproxy、接管系统 DNS。")
	if !u.confirm("确认一键应用", true) {
		return
	}
	result, err := u.App.Apply(ctx, true)
	if u.result(err, fmt.Sprintf("一键配置完成：%d 条规则，%d 条忽略，%d 个冲突", result.Rules, result.Ignored, result.Conflicts)) {
		u.ok("系统 DNS 已安全接管")
	}
	u.pause()
}

func (u *UI) serviceMenu(ctx context.Context) {
	for {
		if u.closed {
			return
		}
		u.clear()
		u.title("DNS 服务管理")
		fmt.Println("1) 安装 / 更新 dnsproxy")
		fmt.Println("2) 安装 / 刷新 systemd 服务")
		fmt.Println("3) 启动服务")
		fmt.Println("4) 停止服务")
		fmt.Println("5) 重启服务并健康检查")
		fmt.Println("6) 查看服务状态")
		fmt.Println("0) 返回")
		choice := u.ask("请选择")
		if u.closed {
			return
		}
		switch choice {
		case "1":
			ver, err := u.App.InstallDNSProxy(ctx, false)
			u.result(err, "dnsproxy 已更新: "+ver)
			u.pause()
		case "2":
			u.result(u.App.InstallService(ctx), "systemd 服务已刷新")
			u.pause()
		case "3", "4":
			action := map[string]string{"3": "start", "4": "stop"}[choice]
			u.result(u.App.StartService(ctx, action), "服务操作完成")
			u.pause()
		case "5":
			err := u.App.Service.Control(ctx, "restart")
			if err == nil {
				_, latency, healthErr := u.App.Health(ctx, "cloudflare.com")
				err = healthErr
				if err == nil {
					u.ok("重启成功，解析延迟 " + latency.String())
				}
			}
			u.result(err, "")
			u.pause()
		case "6":
			u.App.Runner.Run(ctx, "systemctl", "status", "dnsproxy.service", "--no-pager")
			u.pause()
		case "0":
			return
		}
	}
}

func (u *UI) upstreamMenu(ctx context.Context) {
	for {
		if u.closed {
			return
		}
		u.clear()
		u.title("解锁上游管理")
		u.printUpstreams()
		fmt.Println("1) 添加自定义上游")
		fmt.Println("2) 添加 AKile DNS 候选")
		fmt.Println("3) 添加 GaiDNS DoH 候选")
		fmt.Println("4) 测试全部上游")
		fmt.Println("5) 删除上游")
		fmt.Println("6) 配置普通默认 DNS / Bootstrap")
		fmt.Println("0) 返回")
		choice := u.ask("请选择")
		if u.closed {
			return
		}
		switch choice {
		case "1":
			name, address := u.ask("名称"), u.ask("上游地址")
			item, err := u.App.AddUpstream(name, address, "custom")
			u.result(err, "已保存上游: "+item.ID)
			u.pause()
		case "2":
			for idx, address := range []string{"66.66.66.66", "45.207.157.146", "108.160.138.51", "139.180.133.239", "45.76.83.113", "45.76.71.83", "45.63.99.176", "166.0.199.207"} {
				_, err := u.App.AddUpstream(fmt.Sprintf("AKile-%d", idx+1), address, "akile")
				if err != nil {
					u.err(err.Error())
				}
			}
			u.ok("AKile DNS 候选已添加")
			u.pause()
		case "3":
			for _, region := range []struct{ name, address string }{{"GaiDNS-HK", "https://hk.gaidns.top/doh"}, {"GaiDNS-SG", "https://sg.gaidns.top/doh"}, {"GaiDNS-US", "https://us.gaidns.top/doh"}} {
				_, err := u.App.AddUpstream(region.name, region.address, "gaidns")
				if err != nil {
					u.err(err.Error())
				}
			}
			u.ok("GaiDNS DoH 候选已添加")
			u.pause()
		case "4":
			u.testUpstreams(ctx)
			u.pause()
		case "5":
			u.result(u.App.RemoveUpstream(u.ask("上游 ID")), "上游已删除")
			u.pause()
		case "6":
			defaultInput := u.ask("普通默认 DNS（空格分隔；输入 auto 自动检测 IPv4/IPv6）")
			var defaults, bootstraps []string
			if strings.EqualFold(defaultInput, "auto") {
				defaults, bootstraps = u.App.DetectDefaultDNS(ctx)
			} else {
				defaults = strings.Fields(defaultInput)
				bootstraps = strings.Fields(u.ask("Bootstrap DNS（空格分隔，建议使用 IP）"))
			}
			u.result(u.App.ConfigureDefaultDNS(defaults, bootstraps), "普通默认 DNS 已更新")
			u.pause()
		case "0":
			return
		}
	}
}

func (u *UI) rulesMenu(ctx context.Context) {
	for {
		if u.closed {
			return
		}
		u.clear()
		u.title("在线规则管理")
		u.printRules()
		fmt.Println("1) 添加 / 更新内置分组")
		fmt.Println("2) 添加自定义规则源")
		fmt.Println("3) 删除规则源")
		fmt.Println("4) 立即更新规则")
		fmt.Println("5) 一键应用并接管系统 DNS")
		fmt.Println("6) 预览生成规则")
		fmt.Println("7) 查看忽略规则")
		fmt.Println("8) 查看规则冲突")
		fmt.Println("0) 返回")
		choice := u.ask("请选择")
		if u.closed {
			return
		}
		switch choice {
		case "1":
			names := u.selectBuiltinRules()
			u.result(u.App.AddBuiltinRules(names, u.ask("使用的上游 ID")), "内置分组已保存")
			u.pause()
		case "2":
			_, err := u.App.AddRuleSource(u.ask("分组名称"), u.ask("规则 URL（留空则按名称自动推导）"), u.ask("上游 ID"))
			u.result(err, "自定义规则源已保存")
			u.pause()
		case "3":
			u.result(u.App.RemoveRuleSource(u.ask("规则源 ID")), "规则源已删除")
			u.pause()
		case "4":
			result, err := u.App.UpdateRules(ctx, true)
			u.result(err, fmt.Sprintf("更新完成：%d 条规则，%d 个分组", result.Rules, len(result.Groups)))
			u.pause()
		case "5":
			result, err := u.App.Apply(ctx, true)
			u.result(err, fmt.Sprintf("应用完成：%d 条规则", result.Rules))
			u.pause()
		case "6":
			u.preview(u.App.Paths.RulesFile, 120)
		case "7":
			u.preview(u.App.Paths.IgnoredFile, 200)
		case "8":
			u.preview(u.App.Paths.ConflictFile, 200)
		case "0":
			return
		}
	}
}

func (u *UI) dnsMenu(ctx context.Context) {
	for {
		if u.closed {
			return
		}
		u.clear()
		u.title("系统 DNS 管理")
		if content, link, err := u.App.SystemDNS.Current(); err == nil {
			fmt.Printf("resolv.conf: %s\n", firstLines(content, 4))
			if link != "" {
				fmt.Println("符号链接:", link)
			}
		}
		fmt.Println("1) 应用系统 DNS 到 dnsproxy")
		fmt.Println("2) 恢复首次接管前的原始 DNS")
		fmt.Println("3) 创建当前 DNS 快照")
		fmt.Println("4) 写入临时公共 DNS")
		fmt.Println("5) 锁定 resolv.conf")
		fmt.Println("6) 解锁 resolv.conf")
		fmt.Println("7) 停止并禁用 systemd-resolved（记录状态）")
		fmt.Println("8) 启用 systemd-resolved")
		fmt.Println("0) 返回")
		choice := u.ask("请选择")
		if u.closed {
			return
		}
		switch choice {
		case "1":
			cfg, err := u.App.Config()
			if err == nil {
				err = u.App.SystemDNS.Takeover(ctx, cfg.ListenAddress, cfg.ListenPort, cfg.LockResolvConf)
			}
			u.result(err, "系统 DNS 已接管")
			u.pause()
		case "2":
			u.result(u.App.SystemDNS.RestoreOriginal(ctx), "原始系统 DNS 已恢复")
			u.pause()
		case "3":
			backup, err := u.App.SystemDNS.Backup(ctx, "manual", false)
			u.result(err, "已创建快照: "+backup.Name)
			u.pause()
		case "4":
			u.result(u.App.SystemDNS.WriteFallback(ctx), "已写入 Cloudflare + Google 临时 DNS")
			u.pause()
		case "5", "6":
			locked := choice == "5"
			u.result(u.App.SystemDNS.Lock(ctx, locked), "锁定状态已更新")
			u.pause()
		case "7":
			u.result(u.App.SystemDNS.DisableResolved(ctx), "systemd-resolved 已禁用并记录状态")
			u.pause()
		case "8":
			u.result(u.App.SystemDNS.EnableResolved(ctx), "systemd-resolved 已启用")
			u.pause()
		case "0":
			return
		}
	}
}

func (u *UI) timerMenu(ctx context.Context) {
	u.clear()
	u.title("自动更新与计划任务")
	fmt.Println("1) 启用 / 刷新规则自动更新")
	fmt.Println("2) 禁用规则自动更新")
	fmt.Println("3) 查看 timer 状态")
	fmt.Println("0) 返回")
	switch u.ask("请选择") {
	case "1":
		u.result(u.App.EnableTimer(ctx), "自动更新已启用")
	case "2":
		u.result(u.App.Service.DisableTimer(ctx), "自动更新已禁用")
	case "3":
		u.App.Runner.Run(ctx, "systemctl", "status", "dnsproxy-unlock-update.timer", "--no-pager")
	}
	u.pause()
}

func (u *UI) diagnosticsMenu(ctx context.Context) {
	u.clear()
	u.title("测试、诊断与日志")
	fmt.Println("1) 一键健康检查")
	fmt.Println("2) 测试指定域名")
	fmt.Println("3) 查看 dnsproxy 日志")
	fmt.Println("4) 查看规则更新日志")
	fmt.Println("0) 返回")
	switch u.ask("请选择") {
	case "1":
		for _, check := range u.App.Doctor(ctx) {
			icon := u.color(red, "✗")
			if check.OK {
				icon = u.color(green, "✓")
			}
			fmt.Printf("%s %-16s %s\n", icon, check.Name, check.Details)
		}
	case "2":
		ips, latency, err := u.App.Health(ctx, u.ask("域名"))
		u.result(err, fmt.Sprintf("解析成功：%s（%s）", strings.Join(ips, ", "), latency))
	case "3":
		u.App.Runner.Run(ctx, "journalctl", "-u", "dnsproxy.service", "-n", "100", "--no-pager")
	case "4":
		u.App.Runner.Run(ctx, "journalctl", "-u", "dnsproxy-unlock-update.service", "-n", "100", "--no-pager")
	}
	u.pause()
}

func (u *UI) backupMenu(ctx context.Context) {
	u.clear()
	u.title("备份与恢复")
	backups, err := u.App.SystemDNS.ListBackups()
	if err != nil {
		u.err(err.Error())
		u.pause()
		return
	}
	for idx, item := range backups {
		fmt.Printf("%d) %-28s %s  %s\n", idx+1, item.Name, item.Meta.CreatedAt.Local().Format("2006-01-02 15:04:05"), item.Meta.Reason)
	}
	fmt.Println("0) 返回")
	choice := u.ask("输入编号恢复；直接回车返回")
	idx, _ := strconv.Atoi(choice)
	if idx > 0 && idx <= len(backups) && u.confirm("确认覆盖当前系统 DNS", false) {
		u.result(u.App.SystemDNS.Restore(ctx, backups[idx-1]), "备份已恢复")
		u.pause()
	}
}

func (u *UI) advancedMenu(ctx context.Context) {
	u.clear()
	u.title("高级设置")
	cfg, err := u.App.Config()
	if err != nil {
		u.err(err.Error())
		u.pause()
		return
	}
	fmt.Println("配置文件：", u.App.Paths.ConfigFile)
	fmt.Println("状态目录：", u.App.Paths.StateDir)
	fmt.Printf("当前监听：%s:%d\n", cfg.ListenAddress, cfg.ListenPort)
	fmt.Println("1) 修改监听地址和端口")
	fmt.Println("2) 显示配置文件")
	fmt.Println("3) 运行旧版兼容菜单")
	fmt.Println("0) 返回")
	switch u.ask("请选择") {
	case "1":
		address := u.ask("监听 IP")
		port, err := strconv.Atoi(u.ask("监听端口"))
		if err == nil {
			cfg.ListenAddress, cfg.ListenPort = address, port
			err = u.App.SaveConfig(cfg)
		}
		u.result(err, "监听配置已保存，重启服务后生效")
	case "2":
		u.preview(u.App.Paths.ConfigFile, 300)
		return
	case "3":
		legacy := u.App.LegacyScript()
		if legacy == "" {
			u.warn("没有找到旧版脚本")
		} else {
			cmd := exec.CommandContext(ctx, legacy)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			u.result(cmd.Run(), "旧版菜单已退出")
		}
	}
	u.pause()
}

func (u *UI) updateMenu(ctx context.Context) {
	u.clear()
	u.title("程序更新与卸载")
	fmt.Println(version.String())
	fmt.Println()
	fmt.Println("1) 更新 dnsproxy")
	fmt.Println("2) 查看管理工具升级命令")
	fmt.Println("3) 卸载 dnsproxy 服务（保留配置和备份）")
	fmt.Println("0) 返回")
	switch u.ask("请选择") {
	case "1":
		ver, err := u.App.InstallDNSProxy(ctx, false)
		u.result(err, "dnsproxy 已更新: "+ver)
	case "2":
		fmt.Println("curl -fsSL https://raw.githubusercontent.com/pjy02/dnsproxy-unlock/main/install.sh | sudo bash")
	case "3":
		if u.confirm("确认卸载并恢复原始系统 DNS", false) {
			u.result(u.App.Uninstall(ctx, true), "dnsproxy 已卸载；配置和备份仍保留")
		}
	}
	u.pause()
}

func (u *UI) promptUpstreamPreset() string {
	fmt.Println("1) 手动输入")
	fmt.Println("2) AKile DNS 66.66.66.66")
	fmt.Println("3) GaiDNS 香港 DoH")
	var name, address, provider string
	switch u.ask("请选择") {
	case "1":
		name, address, provider = u.ask("名称"), u.ask("上游地址"), "custom"
	case "2":
		name, address, provider = "AKile", "66.66.66.66", "akile"
	case "3":
		name, address, provider = "GaiDNS-HK", "https://hk.gaidns.top/doh", "gaidns"
	default:
		return ""
	}
	item, err := u.App.AddUpstream(name, address, provider)
	if err != nil {
		u.err(err.Error())
		u.pause()
		return ""
	}
	return item.ID
}

func (u *UI) selectBuiltinRules() []string {
	for idx, name := range model.BuiltinRuleNames {
		fmt.Printf("%2d) %s\n", idx+1, name)
	}
	fmt.Println(" a) 全选")
	value := strings.TrimSpace(u.ask("支持多选，例如 1,2,6"))
	if strings.EqualFold(value, "a") {
		return append([]string(nil), model.BuiltinRuleNames...)
	}
	selected := []string{}
	seen := map[string]bool{}
	for _, token := range strings.Fields(strings.ReplaceAll(value, ",", " ")) {
		idx, err := strconv.Atoi(token)
		if err == nil && idx > 0 && idx <= len(model.BuiltinRuleNames) && !seen[model.BuiltinRuleNames[idx-1]] {
			name := model.BuiltinRuleNames[idx-1]
			seen[name] = true
			selected = append(selected, name)
		}
	}
	return selected
}

func (u *UI) printUpstreams() {
	cfg, err := u.App.Config()
	if err != nil {
		u.err(err.Error())
		return
	}
	if len(cfg.Upstreams) == 0 {
		fmt.Println("当前没有解锁上游。")
	}
	for _, item := range cfg.Upstreams {
		fmt.Printf("• %-18s %-20s %s\n", item.ID, item.Name, item.Address)
	}
	fmt.Println()
}

func (u *UI) printRules() {
	cfg, err := u.App.Config()
	if err != nil {
		u.err(err.Error())
		return
	}
	if len(cfg.RuleSources) == 0 {
		fmt.Println("当前没有规则源。")
	}
	for _, item := range cfg.RuleSources {
		state := "关闭"
		if item.Enabled {
			state = "启用"
		}
		fmt.Printf("• %-16s %-12s → %-16s [%s]\n", item.ID, item.Name, item.UpstreamID, state)
	}
	fmt.Println()
}

func (u *UI) testUpstreams(ctx context.Context) {
	cfg, err := u.App.Config()
	if err != nil {
		u.err(err.Error())
		return
	}
	for _, item := range cfg.Upstreams {
		testCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
		var latency time.Duration
		if strings.Contains(item.Address, "://") {
			result, testErr := upstream.Test(testCtx, item.Address)
			latency, err = result.Latency, testErr
		} else {
			host, portText, splitErr := net.SplitHostPort(item.Address)
			port, _ := strconv.Atoi(portText)
			if splitErr == nil {
				_, latency, err = resolver.Health(testCtx, host, port, "www.google.com")
			} else {
				err = fmt.Errorf("无法解析上游地址: %w", splitErr)
			}
		}
		cancel()
		if err != nil {
			fmt.Printf("%s %-18s %s\n", u.color(red, "✗"), item.Name, err)
		} else {
			fmt.Printf("%s %-18s %s\n", u.color(green, "✓"), item.Name, latency.Round(time.Millisecond))
		}
	}
}

func (u *UI) preview(path string, lines int) {
	data, err := os.ReadFile(path)
	if err != nil {
		u.err(err.Error())
		u.pause()
		return
	}
	parts := strings.Split(string(data), "\n")
	if len(parts) > lines {
		parts = parts[:lines]
	}
	fmt.Println(strings.Join(parts, "\n"))
	u.pause()
}

func (u *UI) box(title string, lines []string) {
	heading := "─ " + title + " "
	fmt.Println(u.color(blue, "┌"+heading+strings.Repeat("─", max(0, 58-visibleWidth(heading)))+"┐"))
	for _, line := range lines {
		fmt.Println(u.color(blue, "│") + padVisible(line, 58) + u.color(blue, "│"))
	}
	fmt.Println(u.color(blue, "└"+strings.Repeat("─", 58)+"┘"))
}

func (u *UI) title(value string) {
	fmt.Println(u.color(cyan+bold, "════════════════════════════════════════════════════════════"))
	fmt.Println(u.color(cyan+bold, "  "+value))
	fmt.Println(u.color(cyan+bold, "════════════════════════════════════════════════════════════"))
	fmt.Println()
}

func (u *UI) state(ok bool, yes, no string) string {
	if ok {
		return u.color(green, "● "+yes)
	}
	return u.color(yellow, "● "+no)
}

func (u *UI) ask(prompt string) string {
	fmt.Printf("%s: ", prompt)
	value, err := u.Reader.ReadString('\n')
	if err != nil && value == "" {
		u.closed = true
		if errors.Is(err, io.EOF) {
			fmt.Println()
		}
	}
	return strings.TrimSpace(value)
}

func (u *UI) confirm(prompt string, defaultYes bool) bool {
	suffix := "[y/N]"
	if defaultYes {
		suffix = "[Y/n]"
	}
	answer := strings.ToLower(u.ask(prompt + " " + suffix))
	if u.closed {
		return false
	}
	if answer == "" {
		return defaultYes
	}
	return answer == "y" || answer == "yes" || answer == "是"
}

func (u *UI) result(err error, success string) bool {
	if err != nil {
		u.err(err.Error())
		return false
	}
	if success != "" {
		u.ok(success)
	}
	return true
}

func (u *UI) info(value string) { fmt.Println(u.color(blue, "ℹ "+value)) }
func (u *UI) ok(value string)   { fmt.Println(u.color(green, "✓ "+value)) }
func (u *UI) warn(value string) { fmt.Println(u.color(yellow, "! "+value)) }
func (u *UI) err(value string)  { fmt.Println(u.color(red, "✗ "+value)) }

func (u *UI) pause() {
	fmt.Print("\n按回车继续...")
	_, err := u.Reader.ReadString('\n')
	if err != nil {
		u.closed = true
		if errors.Is(err, io.EOF) {
			fmt.Println()
		}
	}
}

func (u *UI) clear() {
	if os.Getenv("TERM") == "dumb" || os.Getenv("NO_CLEAR") != "" {
		return
	}
	if u.rendered {
		fmt.Print("\033[H\033[J")
	}
	u.rendered = true
}

func (u *UI) color(code, value string) string {
	if u.NoColor {
		return value
	}
	return code + value + reset
}

func firstLines(value string, count int) string {
	lines := strings.Split(strings.TrimSpace(value), "\n")
	if len(lines) > count {
		lines = lines[:count]
	}
	return strings.Join(lines, " | ")
}

func centerVisible(value string, width int) string {
	padding := max(0, width-visibleWidth(value))
	left := padding / 2
	return strings.Repeat(" ", left) + value + strings.Repeat(" ", padding-left)
}

func padVisible(value string, width int) string {
	return value + strings.Repeat(" ", max(0, width-visibleWidth(value)))
}

func visibleWidth(value string) int {
	width, escape := 0, false
	for _, r := range value {
		if escape {
			if r == 'm' {
				escape = false
			}
			continue
		}
		if r == '\x1b' {
			escape = true
			continue
		}
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hangul, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || r >= 0x1F300 {
			width += 2
		} else {
			width++
		}
	}
	return width
}
