package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

func TestLoadImportsLegacyConfig(t *testing.T) {
	p := paths.WithRoot(t.TempDir())
	if err := os.MkdirAll(p.LegacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyConfig := "LISTEN_ADDR=127.0.0.1\nLISTEN_PORT=5353\nDEFAULT_UPSTREAMS='9.9.9.9:53'\nBOOTSTRAP_UPSTREAMS='1.1.1.1:53'\n"
	if err := os.WriteFile(p.LegacyConfig, []byte(legacyConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	sources := "Netflix|https://example.test/netflix.list|https://dns.example/doh\n"
	if err := os.WriteFile(p.LegacySources, []byte(sources), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := New(p).Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenPort != 5353 || !cfg.Legacy.Imported || len(cfg.RuleSources) != 1 || len(cfg.Upstreams) != 1 {
		t.Fatalf("unexpected imported config: %#v", cfg)
	}
	if info, err := os.Stat(p.ConfigFile); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("config permissions: info=%v err=%v", info, err)
	}
	if filepath.Ext(p.ConfigFile) != ".json" {
		t.Fatalf("unexpected config path: %s", p.ConfigFile)
	}
}
