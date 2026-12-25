package rulecheck

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pine/runner/runnertest"
)

func TestMain(m *testing.M) { runnertest.Main(m) }

// The console has one checker for all its pages: the page that had it started is answered and gone, and the next one is read
// by the same program.
func TestTheCheckerOutlivesThePageThatStartedIt(t *testing.T) {
	const hello, read = `[["say", "{\"id\": @id, \"ok\": true, \"rule_check\": 1}"]]`, `[["say", "{\"id\": @id, \"ok\": true, \"check\": {\"version\": 1}}"]]`
	const pages = 4
	part := filepath.Join(t.TempDir(), "part")
	if err := os.WriteFile(part, []byte("["+strings.Join(append([]string{hello, hello}, slices.Repeat([]string{read}, pages)...), ", ")+"]"), 0o666); err != nil {
		t.Fatal(err)
	}
	checker := &Checker{Node: runnertest.Node(t), Path: part, Log: slog.New(slog.DiscardHandler)}
	defer checker.Stop()
	first := 0
	for page := range pages {
		ctx, answered := context.WithCancel(t.Context())
		found, err := checker.RuleCheck(ctx, "//@version=6", nil, false)
		answered()
		if err != nil || found.Check.Get("version") != int64(1) {
			t.Fatalf("page %d: %v, %v", page+1, found, err)
		}
		time.Sleep(100 * time.Millisecond) // time enough to end a program that was the page's
		pid, running := checker.running.PID()
		if !running {
			t.Fatalf("the checker ended with page %d", page+1)
		}
		if page == 0 {
			first = pid
		} else if pid != first {
			t.Fatalf("page %d was read by another program", page+1)
		}
	}
}
