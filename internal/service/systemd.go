package service

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/pjy02/dnsproxy-unlock/internal/atomicfile"
	"github.com/pjy02/dnsproxy-unlock/internal/command"
	"github.com/pjy02/dnsproxy-unlock/internal/model"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

type Manager struct {
	Paths  paths.Paths
	Runner command.Runner
}

func New(p paths.Paths) *Manager { return &Manager{Paths: p, Runner: command.New()} }

func (m *Manager) Install(ctx context.Context, cfg *model.Config) error {
	unit := fmt.Sprintf(`[Unit]
Description=AdGuard dnsproxy managed by dnsproxy-unlock
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s daemon
Restart=on-failure
RestartSec=3s
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=%s %s
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
`, m.Paths.ManagerBinary, m.Paths.StateDir, m.Paths.ConfigDir)
	if err := atomicfile.Write(m.Paths.ServiceFile, []byte(unit), 0o644); err != nil {
		return err
	}
	return m.Runner.Run(ctx, "systemctl", "daemon-reload")
}

func (m *Manager) EnableTimer(ctx context.Context, cfg *model.Config) error {
	service := fmt.Sprintf(`[Unit]
Description=Update dnsproxy-unlock online rules
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=%s rules update --non-interactive
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=%s %s
`, m.Paths.ManagerBinary, m.Paths.StateDir, m.Paths.ConfigDir)
	randomDelay := durationForSystemd(cfg.UpdateRandomDelay)
	timer := fmt.Sprintf(`[Unit]
Description=Daily dnsproxy-unlock rule update

[Timer]
OnCalendar=%s
Persistent=true
RandomizedDelaySec=%s

[Install]
WantedBy=timers.target
`, cfg.UpdateSchedule, randomDelay)
	if err := atomicfile.Write(m.Paths.UpdateServiceFile, []byte(service), 0o644); err != nil {
		return err
	}
	if err := atomicfile.Write(m.Paths.UpdateTimerFile, []byte(timer), 0o644); err != nil {
		return err
	}
	if err := m.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	return m.Runner.Run(ctx, "systemctl", "enable", "--now", "dnsproxy-unlock-update.timer")
}

func (m *Manager) DisableTimer(ctx context.Context) error {
	_ = m.Runner.Run(ctx, "systemctl", "disable", "--now", "dnsproxy-unlock-update.timer")
	_ = os.Remove(m.Paths.UpdateTimerFile)
	_ = os.Remove(m.Paths.UpdateServiceFile)
	return m.Runner.Run(ctx, "systemctl", "daemon-reload")
}

func (m *Manager) Control(ctx context.Context, action string) error {
	switch action {
	case "start":
		return m.Runner.Run(ctx, "systemctl", "enable", "--now", "dnsproxy.service")
	case "stop", "restart":
		return m.Runner.Run(ctx, "systemctl", action, "dnsproxy.service")
	default:
		return fmt.Errorf("不支持的服务操作: %s", action)
	}
}

func (m *Manager) Active(ctx context.Context, unit string) bool {
	return m.Runner.Run(ctx, "systemctl", "is-active", "--quiet", unit) == nil
}

func (m *Manager) Enabled(ctx context.Context, unit string) bool {
	return m.Runner.Run(ctx, "systemctl", "is-enabled", "--quiet", unit) == nil
}

func durationForSystemd(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "10m"
	}
	return value
}
