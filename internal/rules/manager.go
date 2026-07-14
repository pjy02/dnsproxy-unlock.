package rules

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pjy02/dnsproxy-unlock/internal/atomicfile"
	"github.com/pjy02/dnsproxy-unlock/internal/model"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
	"github.com/pjy02/dnsproxy-unlock/internal/upstream"
)

const maxRuleSourceSize = 20 << 20

type Manager struct {
	Paths  paths.Paths
	Client *http.Client
}

type GroupResult struct {
	Name         string
	Rules        int
	Ignored      int
	UsedFallback bool
	Error        string
}

type UpdateResult struct {
	Groups    []GroupResult
	Rules     int
	Ignored   int
	Conflicts int
	Changed   bool
}

func New(p paths.Paths) *Manager {
	return &Manager{Paths: p, Client: &http.Client{Timeout: 30 * time.Second}}
}

func (m *Manager) Update(ctx context.Context, cfg *model.Config) (UpdateResult, error) {
	if err := m.Paths.Ensure(); err != nil {
		return UpdateResult{}, err
	}
	upstreams := map[string]model.Upstream{}
	for _, item := range cfg.Upstreams {
		if item.Enabled {
			upstreams[item.ID] = item
		}
	}
	sources := append([]model.RuleSource(nil), cfg.RuleSources...)
	sort.SliceStable(sources, func(i, j int) bool { return sources[i].Priority < sources[j].Priority })
	var result UpdateResult
	allGroups := map[string][]string{}
	allIgnored := map[string][]string{}
	for _, source := range sources {
		if !source.Enabled {
			continue
		}
		u, ok := upstreams[source.UpstreamID]
		if !ok {
			return result, fmt.Errorf("规则源 %s 引用的上游 %s 不存在或未启用", source.Name, source.UpstreamID)
		}
		if err := upstream.Validate(u.Address); err != nil {
			return result, fmt.Errorf("规则源 %s 的上游无效: %w", source.Name, err)
		}
		rules, ignored, err := m.downloadAndConvert(ctx, source, u.Address)
		group := GroupResult{Name: source.Name, Rules: len(rules), Ignored: len(ignored)}
		if err != nil {
			group.Error = err.Error()
			cached, cacheIgnored, cacheErr := m.readGroupCache(source.ID)
			if cacheErr != nil || len(cached) == 0 {
				result.Groups = append(result.Groups, group)
				return result, fmt.Errorf("更新 %s 失败且没有可用旧缓存: %w", source.Name, err)
			}
			rules, ignored = cached, cacheIgnored
			group.Rules, group.Ignored, group.UsedFallback = len(rules), len(ignored), true
		} else if err := m.writeGroupCache(source.ID, rules, ignored); err != nil {
			return result, err
		}
		allGroups[source.ID] = rules
		allIgnored[source.ID] = ignored
		result.Groups = append(result.Groups, group)
	}
	if len(allGroups) == 0 {
		return result, errors.New("没有启用任何规则源")
	}
	generated, ignoredLog, conflicts, count := combine(sources, allGroups, allIgnored)
	if count == 0 {
		return result, errors.New("候选规则文件没有任何有效规则，拒绝覆盖当前规则")
	}
	old, _ := os.ReadFile(m.Paths.RulesFile)
	result.Changed = !bytes.Equal(old, generated)
	if err := atomicfile.Write(m.Paths.RulesFile, generated, 0o600); err != nil {
		return result, err
	}
	if err := atomicfile.Write(m.Paths.IgnoredFile, ignoredLog, 0o600); err != nil {
		return result, err
	}
	if err := atomicfile.Write(m.Paths.ConflictFile, conflicts, 0o600); err != nil {
		return result, err
	}
	result.Rules = count
	result.Ignored = countLines(ignoredLog)
	result.Conflicts = countLines(conflicts)
	return result, nil
}

func (m *Manager) downloadAndConvert(ctx context.Context, source model.RuleSource, address string) ([]string, []string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.URL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "dnsproxy-unlock/2")
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	reader := io.LimitReader(resp.Body, maxRuleSourceSize+1)
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	var converted, ignored []string
	for scanner.Scan() {
		item := ConvertLine(scanner.Text(), address, source.Name)
		if item.Rule != "" {
			converted = append(converted, item.Rule)
		}
		if item.Ignored != "" {
			ignored = append(ignored, item.Ignored)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}
	if len(converted) == 0 {
		return nil, ignored, errors.New("下载成功但没有可转换的 DOMAIN/DOMAIN-SUFFIX 规则")
	}
	return dedupe(converted), ignored, nil
}

func (m *Manager) cachePaths(id string) (string, string) {
	id = model.Slug(id)
	return filepath.Join(m.Paths.GroupCacheDir, id+".rules"), filepath.Join(m.Paths.GroupCacheDir, id+".ignored")
}

func (m *Manager) writeGroupCache(id string, rules, ignored []string) error {
	rulePath, ignoredPath := m.cachePaths(id)
	if err := atomicfile.Write(rulePath, []byte(strings.Join(rules, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	return atomicfile.Write(ignoredPath, []byte(strings.Join(ignored, "\n")+"\n"), 0o600)
}

func (m *Manager) readGroupCache(id string) ([]string, []string, error) {
	rulePath, ignoredPath := m.cachePaths(id)
	ruleData, err := os.ReadFile(rulePath)
	if err != nil {
		return nil, nil, err
	}
	ignoredData, _ := os.ReadFile(ignoredPath)
	return nonemptyLines(ruleData), nonemptyLines(ignoredData), nil
}

func combine(sources []model.RuleSource, groups, ignoredGroups map[string][]string) ([]byte, []byte, []byte, int) {
	var out, ignored, conflicts strings.Builder
	fmt.Fprintf(&out, "# dnsproxy upstream rules\n# generated: %s\n", time.Now().UTC().Format(time.RFC3339))
	out.WriteString("# DOMAIN and DOMAIN-SUFFIX both match the domain and its subdomains.\n\n")
	seenRules := map[string]bool{}
	domainOwner := map[string]string{}
	count := 0
	for _, source := range sources {
		rules, ok := groups[source.ID]
		if !source.Enabled || !ok {
			continue
		}
		fmt.Fprintf(&out, "# ---------- %s ----------\n", source.Name)
		for _, rule := range rules {
			domain := domainFromRule(rule)
			if previous, exists := domainOwner[domain]; exists && previous != rule {
				fmt.Fprintf(&conflicts, "%s | kept=%s | ignored=%s\n", domain, previous, rule)
				continue
			}
			domainOwner[domain] = rule
			if !seenRules[rule] {
				seenRules[rule] = true
				out.WriteString(rule + "\n")
				count++
			}
		}
		out.WriteByte('\n')
		for _, line := range ignoredGroups[source.ID] {
			ignored.WriteString(line + "\n")
		}
	}
	return []byte(out.String()), []byte(ignored.String()), []byte(conflicts.String()), count
}

func domainFromRule(rule string) string {
	if end := strings.Index(rule, "/]"); strings.HasPrefix(rule, "[/") && end > 2 {
		return rule[2:end]
	}
	return rule
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func nonemptyLines(data []byte) []string {
	var values []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			values = append(values, line)
		}
	}
	return values
}

func countLines(data []byte) int { return len(nonemptyLines(data)) }
