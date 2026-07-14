package ui

import (
	"bufio"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pjy02/dnsproxy-unlock/internal/app"
	"github.com/pjy02/dnsproxy-unlock/internal/paths"
)

func TestRunExitsWhenInputIsClosed(t *testing.T) {
	t.Setenv("TERM", "dumb")
	u := New(app.New(paths.WithRoot(t.TempDir())))
	u.Reader = bufio.NewReader(strings.NewReader(""))
	done := make(chan error, 1)
	go func() { done <- u.Run(context.Background()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("UI did not exit after stdin EOF; this would cause continuous redraw/flicker")
	}
}

func TestConfirmDoesNotAcceptDefaultYesOnEOF(t *testing.T) {
	u := &UI{Reader: bufio.NewReader(strings.NewReader("")), NoColor: true}
	if u.confirm("continue", true) {
		t.Fatal("EOF must not accept a destructive default-yes confirmation")
	}
}
