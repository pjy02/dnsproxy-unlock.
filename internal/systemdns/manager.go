package systemdns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pjy02/dnsproxy-unlock/internal/atomicfile"
	"github.com/pjy02/dnsproxy-unlock/internal/command"
	"github.com/pjy02/dnsproxy-unlock/internal/model"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

type Manager struct {
	Paths  paths.Paths
	Runner command.Runner
}

type Backup struct {
	Name     string
	DataPath string
	MetaPath string
	Meta     model.DNSBackupMeta
}

func New(p paths.Paths) *Manager { return &Manager{Paths: p, Runner: command.New()} }

func (m *Manager) Current() (string, string, error) {
	target, link, err := m.writeTarget()
	if err != nil {
		return "", "", err
	}
	data, err := os.ReadFile(target)
	return string(data), link, err
}

func (m *Manager) Backup(ctx context.Context, reason string, originalOnly bool) (Backup, error) {
	if err := m.Paths.Ensure(); err != nil {
		return Backup{}, err
	}
	if originalOnly {
		if _, err := os.Stat(m.Paths.OriginalBackupFile); err == nil {
			return m.readBackup(m.Paths.OriginalBackupFile)
		}
	}
	target, link, err := m.writeTarget()
	if err != nil {
		return Backup{}, err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return Backup{}, err
	}
	name := "resolv-" + time.Now().UTC().Format("20060102-150405.000000000")
	dataPath := filepath.Join(m.Paths.BackupDir, name+".conf")
	if originalOnly {
		name = "original"
		dataPath = m.Paths.OriginalBackupFile
	}
	meta := model.DNSBackupMeta{
		CreatedAt:            time.Now().UTC(),
		Reason:               reason,
		WasSymlink:           link != "",
		LinkTarget:           link,
		WriteTarget:          target,
		SystemdResolvedAlive: m.serviceActive(ctx, "systemd-resolved.service"),
	}
	metaData, _ := json.MarshalIndent(meta, "", "  ")
	if err := atomicfile.Write(dataPath, data, 0o600); err != nil {
		return Backup{}, err
	}
	metaPath := strings.TrimSuffix(dataPath, ".conf") + ".meta.json"
	if err := atomicfile.Write(metaPath, append(metaData, '\n'), 0o600); err != nil {
		return Backup{}, err
	}
	return Backup{Name: name, DataPath: dataPath, MetaPath: metaPath, Meta: meta}, nil
}

func (m *Manager) ListBackups() ([]Backup, error) {
	entries, err := filepath.Glob(filepath.Join(m.Paths.BackupDir, "*.conf"))
	if err != nil {
		return nil, err
	}
	var result []Backup
	for _, path := range entries {
		backup, err := m.readBackup(path)
		if err == nil {
			result = append(result, backup)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Meta.CreatedAt.After(result[j].Meta.CreatedAt) })
	return result, nil
}

func (m *Manager) Takeover(ctx context.Context, address string, port int, lock bool) error {
	if port != 53 {
		return errors.New("resolv.conf 不能指定端口，只有监听 53 端口时才能接管系统 DNS")
	}
	ip := net.ParseIP(address)
	if ip == nil || ip.IsUnspecified() {
		return fmt.Errorf("系统 DNS 接管需要可访问的具体 IP，不能使用 %q", address)
	}
	if _, err := m.Backup(ctx, "original-before-first-takeover", true); err != nil {
		return err
	}
	snapshot, err := m.Backup(ctx, "snapshot-before-takeover", false)
	if err != nil {
		return err
	}
	target, _, err := m.writeTarget()
	if err != nil {
		return err
	}
	_ = m.setImmutable(ctx, target, false)
	content := fmt.Sprintf("# managed by dnsproxy-unlock\nnameserver %s\noptions edns0\n", address)
	if err := atomicfile.Write(target, []byte(content), 0o644); err != nil {
		return errors.Join(err, m.restore(ctx, snapshot))
	}
	if lock {
		if err := m.setImmutable(ctx, target, true); err != nil {
			return errors.Join(err, m.restore(ctx, snapshot))
		}
	}
	return nil
}

func (m *Manager) RestoreOriginal(ctx context.Context) error {
	backup, err := m.readBackup(m.Paths.OriginalBackupFile)
	if err != nil {
		return fmt.Errorf("原始系统 DNS 备份不可用: %w", err)
	}
	if err := m.restore(ctx, backup); err != nil {
		return err
	}
	if backup.Meta.SystemdResolvedAlive {
		_ = m.Runner.Run(ctx, "systemctl", "enable", "--now", "systemd-resolved.service")
	}
	_ = os.Remove(m.Paths.ResolvedStateFile)
	return nil
}

func (m *Manager) Restore(ctx context.Context, backup Backup) error {
	return m.restore(ctx, backup)
}

func (m *Manager) WriteFallback(ctx context.Context) error {
	target, _, err := m.writeTarget()
	if err != nil {
		info, lstatErr := os.Lstat(m.Paths.ResolvConf)
		switch {
		case errors.Is(lstatErr, os.ErrNotExist):
			target = m.Paths.ResolvConf
		case lstatErr == nil && info.Mode()&os.ModeSymlink != 0:
			link, readlinkErr := os.Readlink(m.Paths.ResolvConf)
			if readlinkErr != nil {
				return readlinkErr
			}
			target = resolveLinkTarget(m.Paths.ResolvConf, link)
		default:
			return err
		}
		if mkdirErr := os.MkdirAll(filepath.Dir(target), 0o755); mkdirErr != nil {
			return mkdirErr
		}
	}
	_ = m.setImmutable(ctx, target, false)
	nameservers := []string{}
	hasIPv4, hasIPv6 := true, false
	if m.Runner.Exists("ip") {
		_, ipv4Err := m.Runner.Output(ctx, "ip", "-4", "route", "get", "1.1.1.1")
		_, ipv6Err := m.Runner.Output(ctx, "ip", "-6", "route", "get", "2606:4700:4700::1111")
		hasIPv4, hasIPv6 = ipv4Err == nil, ipv6Err == nil
	}
	if hasIPv4 {
		nameservers = append(nameservers, "1.1.1.1", "8.8.8.8")
	}
	if hasIPv6 {
		nameservers = append(nameservers, "2606:4700:4700::1111", "2001:4860:4860::8888")
	}
	if len(nameservers) == 0 {
		nameservers = append(nameservers, "1.1.1.1", "8.8.8.8")
	}
	var content strings.Builder
	for _, nameserver := range nameservers {
		fmt.Fprintf(&content, "nameserver %s\n", nameserver)
	}
	return atomicfile.Write(target, []byte(content.String()), 0o644)
}

func (m *Manager) Lock(ctx context.Context, locked bool) error {
	target, _, err := m.writeTarget()
	if err != nil {
		return err
	}
	return m.setImmutable(ctx, target, locked)
}

func (m *Manager) DisableResolved(ctx context.Context) error {
	if !m.serviceActive(ctx, "systemd-resolved.service") {
		return errors.New("systemd-resolved 当前未运行")
	}
	if err := atomicfile.Write(m.Paths.ResolvedStateFile, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return err
	}
	return m.Runner.Run(ctx, "systemctl", "disable", "--now", "systemd-resolved.service")
}

func (m *Manager) EnableResolved(ctx context.Context) error {
	if err := m.Runner.Run(ctx, "systemctl", "enable", "--now", "systemd-resolved.service"); err != nil {
		return err
	}
	_ = os.Remove(m.Paths.ResolvedStateFile)
	return nil
}

func (m *Manager) IsTakenOver(address string, port int) bool {
	if port != 53 {
		return false
	}
	data, _, err := m.Current()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "nameserver" {
			return fields[1] == address
		}
	}
	return false
}

func (m *Manager) restore(ctx context.Context, backup Backup) error {
	data, err := os.ReadFile(backup.DataPath)
	if err != nil {
		return err
	}
	currentTarget, _, currentErr := m.writeTarget()
	if currentErr == nil {
		_ = m.setImmutable(ctx, currentTarget, false)
	}
	if backup.Meta.WasSymlink && backup.Meta.LinkTarget != "" {
		target := resolveLinkTarget(m.Paths.ResolvConf, backup.Meta.LinkTarget)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		_ = m.setImmutable(ctx, target, false)
		if err := atomicfile.Write(target, data, 0o644); err != nil {
			return err
		}
		_ = os.Remove(m.Paths.ResolvConf)
		return os.Symlink(backup.Meta.LinkTarget, m.Paths.ResolvConf)
	}
	_ = os.Remove(m.Paths.ResolvConf)
	return atomicfile.Write(m.Paths.ResolvConf, data, 0o644)
}

func (m *Manager) readBackup(dataPath string) (Backup, error) {
	data, err := os.ReadFile(dataPath)
	if err != nil || len(data) == 0 {
		return Backup{}, errors.New("备份内容不存在或为空")
	}
	metaPath := strings.TrimSuffix(dataPath, ".conf") + ".meta.json"
	metaData, err := os.ReadFile(metaPath)
	if err != nil {
		return Backup{}, err
	}
	var meta model.DNSBackupMeta
	if err := json.Unmarshal(metaData, &meta); err != nil {
		return Backup{}, err
	}
	return Backup{Name: strings.TrimSuffix(filepath.Base(dataPath), ".conf"), DataPath: dataPath, MetaPath: metaPath, Meta: meta}, nil
}

func (m *Manager) writeTarget() (target, link string, err error) {
	info, err := os.Lstat(m.Paths.ResolvConf)
	if err != nil {
		return "", "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return m.Paths.ResolvConf, "", nil
	}
	link, err = os.Readlink(m.Paths.ResolvConf)
	if err != nil {
		return "", "", err
	}
	target = resolveLinkTarget(m.Paths.ResolvConf, link)
	if _, err := os.Stat(target); err != nil {
		return "", link, fmt.Errorf("resolv.conf 符号链接目标不可用: %s: %w", target, err)
	}
	return target, link, nil
}

func resolveLinkTarget(linkPath, target string) string {
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	return filepath.Clean(filepath.Join(filepath.Dir(linkPath), target))
}

func (m *Manager) setImmutable(ctx context.Context, target string, locked bool) error {
	if !m.Runner.Exists("chattr") {
		if locked {
			return errors.New("系统没有 chattr，无法锁定 resolv.conf")
		}
		return nil
	}
	flag := "-i"
	if locked {
		flag = "+i"
	}
	return m.Runner.Run(ctx, "chattr", flag, target)
}

func (m *Manager) serviceActive(ctx context.Context, unit string) bool {
	return m.Runner.Run(ctx, "systemctl", "is-active", "--quiet", unit) == nil
}
