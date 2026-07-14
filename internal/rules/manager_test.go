package rules

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/pjy02/dnsproxy-unlock/internal/model"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

func TestUpdateUsesLastKnownGoodOnSourceFailure(t *testing.T) {
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail {
			http.Error(w, "failed", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte("DOMAIN-SUFFIX,example.com\nIP-CIDR,1.1.1.0/24\n"))
	}))
	defer server.Close()
	p := paths.WithRoot(t.TempDir())
	m := New(p)
	cfg := &model.Config{
		Upstreams:   []model.Upstream{{ID: "unlock", Address: "1.1.1.1:53", Enabled: true}},
		RuleSources: []model.RuleSource{{ID: "test", Name: "test", URL: server.URL, UpstreamID: "unlock", Enabled: true}},
	}
	first, err := m.Update(context.Background(), cfg)
	if err != nil || first.Rules != 1 {
		t.Fatalf("first update: result=%#v err=%v", first, err)
	}
	fail = true
	second, err := m.Update(context.Background(), cfg)
	if err != nil {
		t.Fatalf("fallback update: %v", err)
	}
	if len(second.Groups) != 1 || !second.Groups[0].UsedFallback {
		t.Fatalf("fallback not reported: %#v", second.Groups)
	}
	data, _ := os.ReadFile(p.RulesFile)
	if !strings.Contains(string(data), "[/example.com/]1.1.1.1:53") {
		t.Fatalf("last known good rule missing: %s", data)
	}
}

func TestUpdateRejectsEmptySourceWithoutOverwriting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("IP-CIDR,1.1.1.0/24\n"))
	}))
	defer server.Close()
	p := paths.WithRoot(t.TempDir())
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.RulesFile, []byte("old-rules\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := New(p)
	cfg := &model.Config{
		Upstreams:   []model.Upstream{{ID: "unlock", Address: "1.1.1.1:53", Enabled: true}},
		RuleSources: []model.RuleSource{{ID: "test", Name: "test", URL: server.URL, UpstreamID: "unlock", Enabled: true}},
	}
	if _, err := m.Update(context.Background(), cfg); err == nil {
		t.Fatal("empty source update unexpectedly succeeded")
	}
	data, _ := os.ReadFile(p.RulesFile)
	if string(data) != "old-rules\n" {
		t.Fatalf("old rules overwritten: %q", data)
	}
}
