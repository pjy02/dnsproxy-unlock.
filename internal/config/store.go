package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pjy02/dnsproxy-unlock/internal/atomicfile"
	"github.com/pjy02/dnsproxy-unlock/internal/model"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
	"github.com/pjy02/dnsproxy-unlock/internal/upstream"
)

type Store struct{ Paths paths.Paths }

func New(p paths.Paths) *Store { return &Store{Paths: p} }

func (s *Store) Load() (*model.Config, error) {
	if err := s.Paths.Ensure(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.Paths.ConfigFile)
	if errors.Is(err, os.ErrNotExist) {
		cfg := model.DefaultConfig()
		if imported, importErr := s.importLegacy(&cfg); importErr != nil {
			return nil, importErr
		} else if imported {
			cfg.Legacy = model.LegacyImportStatus{Imported: true, ImportedAt: time.Now().UTC(), Source: s.Paths.LegacyDir}
		}
		if err := s.Save(&cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg model.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("解析配置 %s: %w", s.Paths.ConfigFile, err)
	}
	if err := migrate(&cfg); err != nil {
		return nil, err
	}
	if err := Validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *Store) Save(cfg *model.Config) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	cfg.SchemaVersion = model.SchemaVersion
	cfg.UpdatedAt = time.Now().UTC()
	sort.SliceStable(cfg.RuleSources, func(i, j int) bool { return cfg.RuleSources[i].Priority < cfg.RuleSources[j].Priority })
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.Write(s.Paths.ConfigFile, data, 0o600)
}

func Validate(cfg *model.Config) error {
	if cfg.ListenAddress == "" {
		return errors.New("监听地址不能为空")
	}
	if cfg.ListenPort < 1 || cfg.ListenPort > 65535 {
		return fmt.Errorf("监听端口无效: %d", cfg.ListenPort)
	}
	if len(cfg.DefaultUpstreams) == 0 {
		return errors.New("至少需要一个普通默认 DNS 上游")
	}
	for _, address := range append(append([]string(nil), cfg.DefaultUpstreams...), cfg.BootstrapUpstreams...) {
		if err := upstream.Validate(address); err != nil {
			return fmt.Errorf("默认或 Bootstrap DNS 无效 %q: %w", address, err)
		}
	}
	upstreamIDs := map[string]bool{}
	for i := range cfg.Upstreams {
		u := &cfg.Upstreams[i]
		if u.ID == "" {
			u.ID = model.Slug(u.Name)
		}
		if u.ID == "" || upstreamIDs[u.ID] {
			return fmt.Errorf("解锁上游 ID 为空或重复: %q", u.ID)
		}
		if err := upstream.Validate(u.Address); err != nil {
			return fmt.Errorf("解锁上游 %s 无效: %w", u.Name, err)
		}
		upstreamIDs[u.ID] = true
	}
	sourceIDs := map[string]bool{}
	for i := range cfg.RuleSources {
		r := &cfg.RuleSources[i]
		if r.ID == "" {
			r.ID = model.Slug(r.Name)
		}
		if r.ID == "" || sourceIDs[r.ID] {
			return fmt.Errorf("规则源 ID 为空或重复: %q", r.ID)
		}
		sourceIDs[r.ID] = true
		if r.Enabled && !upstreamIDs[r.UpstreamID] {
			return fmt.Errorf("规则源 %s 引用了不存在的上游 %s", r.Name, r.UpstreamID)
		}
	}
	return nil
}

func migrate(cfg *model.Config) error {
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = 1
	}
	if cfg.SchemaVersion > model.SchemaVersion {
		return fmt.Errorf("配置版本 %d 高于程序支持的版本 %d", cfg.SchemaVersion, model.SchemaVersion)
	}
	if cfg.UpdateSchedule == "" {
		cfg.UpdateSchedule = "*-*-* 04:30:00"
	}
	if cfg.UpdateRandomDelay == "" {
		cfg.UpdateRandomDelay = "10m"
	}
	cfg.SchemaVersion = model.SchemaVersion
	return nil
}

func (s *Store) importLegacy(cfg *model.Config) (bool, error) {
	imported := false
	if f, err := os.Open(s.Paths.LegacyConfig); err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				continue
			}
			value := shellLiteral(parts[1])
			switch parts[0] {
			case "LISTEN_ADDR":
				cfg.ListenAddress = value
			case "LISTEN_PORT":
				if port, err := strconv.Atoi(value); err == nil {
					cfg.ListenPort = port
				}
			case "DEFAULT_UPSTREAMS":
				cfg.DefaultUpstreams = strings.Fields(value)
			case "BOOTSTRAP_UPSTREAMS":
				cfg.BootstrapUpstreams = strings.Fields(value)
			}
		}
		if err := scanner.Err(); err != nil {
			return false, err
		}
		imported = true
	}
	if f, err := os.Open(s.Paths.LegacySources); err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		priority := 10
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "|", 3)
			if len(parts) != 3 {
				continue
			}
			name, address := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[2])
			uid := model.Slug("legacy-" + name)
			cfg.Upstreams = append(cfg.Upstreams, model.Upstream{ID: uid, Name: name + " 旧版上游", Address: address, Provider: "legacy", Enabled: true})
			cfg.RuleSources = append(cfg.RuleSources, model.RuleSource{ID: model.Slug(name), Name: name, URL: strings.TrimSpace(parts[1]), UpstreamID: uid, Enabled: true, Priority: priority})
			priority += 10
		}
		if err := scanner.Err(); err != nil {
			return false, err
		}
		imported = true
	}
	return imported, nil
}

func shellLiteral(value string) string {
	value = strings.TrimSpace(value)
	if unquoted, err := strconv.Unquote(value); err == nil {
		return unquoted
	}
	return strings.Trim(value, "'\"")
}
