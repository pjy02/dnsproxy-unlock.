package paths

import (
	"os"
	"path/filepath"
	"strings"
)

type Paths struct {
	Root               string
	ConfigDir          string
	ConfigFile         string
	StateDir           string
	CacheDir           string
	GroupCacheDir      string
	BackupDir          string
	RulesFile          string
	IgnoredFile        string
	ConflictFile       string
	DNSProxyBinary     string
	DNSProxyPrevious   string
	ManagerBinary      string
	ServiceFile        string
	UpdateServiceFile  string
	UpdateTimerFile    string
	ResolvConf         string
	LegacyDir          string
	LegacyConfig       string
	LegacySources      string
	LegacyRules        string
	LegacyMenu         string
	ResolvedStateFile  string
	OriginalBackupFile string
}

func Default() Paths {
	return WithRoot(os.Getenv("DNSPROXY_UNLOCK_ROOT"))
}

func WithRoot(root string) Paths {
	j := func(path string) string {
		if root == "" {
			return filepath.FromSlash(path)
		}
		clean := strings.TrimPrefix(filepath.ToSlash(path), "/")
		return filepath.Join(root, filepath.FromSlash(clean))
	}
	state := j("/var/lib/dnsproxy-unlock")
	config := j("/etc/dnsproxy-unlock")
	return Paths{
		Root:               root,
		ConfigDir:          config,
		ConfigFile:         filepath.Join(config, "config.json"),
		StateDir:           state,
		CacheDir:           j("/var/cache/dnsproxy-unlock"),
		GroupCacheDir:      filepath.Join(state, "rules", "groups"),
		BackupDir:          filepath.Join(state, "backups", "resolv.conf"),
		RulesFile:          filepath.Join(state, "upstream.txt"),
		IgnoredFile:        filepath.Join(state, "ignored-rules.log"),
		ConflictFile:       filepath.Join(state, "rule-conflicts.log"),
		DNSProxyBinary:     j("/usr/local/libexec/dnsproxy/dnsproxy"),
		DNSProxyPrevious:   j("/usr/local/libexec/dnsproxy/dnsproxy.previous"),
		ManagerBinary:      j("/usr/local/bin/dnsproxy-unlock"),
		ServiceFile:        j("/etc/systemd/system/dnsproxy.service"),
		UpdateServiceFile:  j("/etc/systemd/system/dnsproxy-unlock-update.service"),
		UpdateTimerFile:    j("/etc/systemd/system/dnsproxy-unlock-update.timer"),
		ResolvConf:         j("/etc/resolv.conf"),
		LegacyDir:          j("/opt/dnsproxy"),
		LegacyConfig:       j("/opt/dnsproxy/config.env"),
		LegacySources:      j("/opt/dnsproxy/rule-sources.conf"),
		LegacyRules:        j("/opt/dnsproxy/upstream.txt"),
		LegacyMenu:         j("/usr/local/libexec/dnsproxy-unlock/legacy.sh"),
		ResolvedStateFile:  filepath.Join(state, "systemd-resolved.disabled-by-app"),
		OriginalBackupFile: filepath.Join(state, "backups", "resolv.conf", "original.conf"),
	}
}

func (p Paths) Ensure() error {
	for _, dir := range []string{p.ConfigDir, p.StateDir, p.CacheDir, p.GroupCacheDir, p.BackupDir, filepath.Dir(p.DNSProxyBinary)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}
