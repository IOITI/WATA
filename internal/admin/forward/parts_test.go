package forward

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

const candidate, remade = "20261001-100000-000001", "20261002-100000-000002"

func checking(t *testing.T) (*Checks, func(path, content string)) {
	t.Helper()
	folder := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	checks := &Checks{Runs: backtests.New(backtests.Options{Folder: folder, Log: log}), Log: log}
	return checks, func(path, content string) {
		t.Helper()
		path = filepath.Join(folder, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestARemakeThatIsNotDoneIsNotFollowed(t *testing.T) {
	checks, write := checking(t)
	write("runs/"+candidate+"/remade.json", `{"by": "`+remade+`"}`)
	write("runs/"+remade+"/status.json", `{"state": "failed"}`)
	got, err := checks.follow(pyjson.Obj("id", "f00000001", "candidate", candidate))
	if err != nil || got != candidate {
		t.Errorf("follows %q, %v", got, err)
	}
}

func TestNothingToSettleIsNoneSettled(t *testing.T) {
	checks, _ := checking(t)
	if settled, err := checks.Settle(); err != nil || settled != 0 {
		t.Errorf("settled %d, %v", settled, err)
	}
}

func TestACheckWithoutAStartHasNoDaysToJudge(t *testing.T) {
	checks, _ := checking(t)
	day, err := pytime.ParseDate("2026-11-02")
	if err != nil {
		t.Fatal(err)
	}
	if first, last, is := checks.window(pyjson.Obj(), day); is {
		t.Errorf("a window from %v to %v", first, last)
	}
}

func TestOneReasonIsSaid(t *testing.T) {
	entry := pyjson.Obj("title", "T")
	judged := pyjson.Obj("verdict", "broken", "n", 12, "reasons", []any{"the test is past its threshold"})
	if got := SaidLine(entry, judged, ""); !strings.Contains(got, "the test is past its threshold") {
		t.Errorf("said %q", got)
	}
}

func TestOnlyALineIsToldAndOnlyWithABot(t *testing.T) {
	var said []string
	checks := &Checks{Notify: func(_ context.Context, text string) error {
		said = append(said, text)
		return nil
	}}
	checks.tell("")
	checks.tell("a line")
	checks.Wait()
	if len(said) != 1 || said[0] != "a line" {
		t.Errorf("said %q", said)
	}
	without := &Checks{}
	without.tell("a line")
	without.Wait()
}
