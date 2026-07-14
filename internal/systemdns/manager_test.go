package systemdns

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

func TestSymlinkTakeoverAndRestore(t *testing.T) {
	p := paths.WithRoot(t.TempDir())
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(p.Root, "run", "systemd", "resolve", "resolv.conf")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "nameserver 192.0.2.1\n"
	if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.ResolvConf), 0o755); err != nil {
		t.Fatal(err)
	}
	linkTarget := filepath.ToSlash(filepath.Join("..", "run", "systemd", "resolve", "resolv.conf"))
	if err := os.Symlink(linkTarget, p.ResolvConf); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	m := New(p)
	ctx := context.Background()
	if err := m.Takeover(ctx, "127.0.0.1", 53, false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(target)
	if !strings.Contains(string(data), "nameserver 127.0.0.1") {
		t.Fatalf("takeover failed: %s", data)
	}
	if err := m.RestoreOriginal(ctx); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(target)
	if string(data) != original {
		t.Fatalf("restore failed: %q", data)
	}
	if got, err := os.Readlink(p.ResolvConf); err != nil || filepath.Clean(got) != filepath.Clean(linkTarget) {
		t.Fatalf("symlink not restored: got=%q err=%v", got, err)
	}
}

func TestWriteFallbackCreatesMissingResolvConf(t *testing.T) {
	p := paths.WithRoot(t.TempDir())
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
	m := New(p)
	if err := m.WriteFallback(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p.ResolvConf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "nameserver ") {
		t.Fatalf("fallback DNS is empty: %q", data)
	}
}
