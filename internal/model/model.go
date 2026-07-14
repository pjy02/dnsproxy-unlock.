package model

import (
	"net/url"
	"strings"
	"time"
)

const SchemaVersion = 2

type Config struct {
	SchemaVersion      int                `json:"schema_version"`
	ListenAddress      string             `json:"listen_address"`
	ListenPort         int                `json:"listen_port"`
	DefaultUpstreams   []string           `json:"default_upstreams"`
	BootstrapUpstreams []string           `json:"bootstrap_upstreams"`
	Upstreams          []Upstream         `json:"unlock_upstreams"`
	RuleSources        []RuleSource       `json:"rule_sources"`
	UpdateSchedule     string             `json:"update_schedule"`
	UpdateRandomDelay  string             `json:"update_random_delay"`
	LockResolvConf     bool               `json:"lock_resolv_conf"`
	UpdatedAt          time.Time          `json:"updated_at"`
	Legacy             LegacyImportStatus `json:"legacy_import"`
}

type Upstream struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Provider string `json:"provider,omitempty"`
	Enabled  bool   `json:"enabled"`
}

type RuleSource struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	UpstreamID string `json:"upstream_id"`
	Enabled    bool   `json:"enabled"`
	Builtin    bool   `json:"builtin"`
	Priority   int    `json:"priority"`
}

type LegacyImportStatus struct {
	Imported   bool      `json:"imported"`
	ImportedAt time.Time `json:"imported_at,omitempty"`
	Source     string    `json:"source,omitempty"`
}

type DNSBackupMeta struct {
	CreatedAt            time.Time `json:"created_at"`
	Reason               string    `json:"reason"`
	WasSymlink           bool      `json:"was_symlink"`
	LinkTarget           string    `json:"link_target,omitempty"`
	WriteTarget          string    `json:"write_target,omitempty"`
	SystemdResolvedAlive bool      `json:"systemd_resolved_active"`
}

func DefaultConfig() Config {
	return Config{
		SchemaVersion:      SchemaVersion,
		ListenAddress:      "127.0.0.1",
		ListenPort:         53,
		DefaultUpstreams:   []string{"1.1.1.1:53", "8.8.8.8:53"},
		BootstrapUpstreams: []string{"1.1.1.1:53", "8.8.8.8:53"},
		UpdateSchedule:     "*-*-* 04:30:00",
		UpdateRandomDelay:  "10m",
		UpdatedAt:          time.Now().UTC(),
	}
}

var BuiltinRuleNames = []string{
	"YouTube", "Netflix", "Disney", "TikTok", "Telegram",
	"OpenAI", "Claude", "Gemini", "Spotify", "Bahamut",
}

func BuiltinRule(name, upstreamID string, priority int) RuleSource {
	return RuleSource{
		ID:         Slug(name),
		Name:       name,
		URL:        RuleURL(name),
		UpstreamID: upstreamID,
		Enabled:    true,
		Builtin:    true,
		Priority:   priority,
	}
}

func RuleURL(name string) string {
	name = url.PathEscape(strings.TrimSpace(name))
	return "https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/refs/heads/master/rule/Clash/" + name + "/" + name + ".list"
}
