package dnsproxy

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/pjy02/dnsproxy-unlock/internal/config"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

func RunDaemon(ctx context.Context, p paths.Paths, store *config.Store) error {
	cfg, err := store.Load()
	if err != nil {
		return err
	}
	if _, err := os.Stat(p.DNSProxyBinary); err != nil {
		return fmt.Errorf("dnsproxy 未安装: %s", p.DNSProxyBinary)
	}
	args := []string{"-l", cfg.ListenAddress, "-p", strconv.Itoa(cfg.ListenPort)}
	for _, item := range cfg.DefaultUpstreams {
		args = append(args, "-u", item)
	}
	if info, err := os.Stat(p.RulesFile); err == nil && info.Size() > 0 {
		args = append(args, "-u", p.RulesFile)
	}
	for _, item := range cfg.BootstrapUpstreams {
		args = append(args, "-b", item)
	}
	cmd := exec.CommandContext(ctx, p.DNSProxyBinary, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case received := <-sig:
		_ = cmd.Process.Signal(received)
		return <-done
	}
}
