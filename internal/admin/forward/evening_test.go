package forward

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// evening is the first play's folder with one check started on it, its run not asked yet.
type evening struct {
	*playing
	id, template string
}

func anEvening(t *testing.T) *evening {
	t.Helper()
	var e *evening
	var pool map[string]map[string]string
	reference.Each(t, "pool", func(c struct{ Runs map[string]map[string]string }) error {
		pool = c.Runs
		return nil
	})
	reference.Each(t, "plays", func(c struct {
		Config, Journal, Paper string
		Kinds, Files           map[string]string
		Starts                 [][]string
		Filler                 int
		Steps                  []plan
		Answers                []string
	}) error {
		if e != nil {
			return nil
		}
		folder := t.TempDir()
		p := &playing{t: t, folder: folder, root: filepath.Join(folder, "backtests"),
			now: time.Date(2026, 11, 4, 21, 0, 0, 0, time.UTC), names: &named{known: map[string]bool{}, names: map[string]string{}}}
		p.write(filepath.Join(folder, "config.json"), c.Config)
		for name, content := range c.Files {
			p.write(filepath.Join(p.root, name), content)
		}
		for run, kind := range c.Kinds {
			for name, content := range pool[kind] {
				p.write(filepath.Join(p.root, "runs", run, name), content)
			}
		}
		p.write(filepath.Join(p.root, "_research/experiments.jsonl"), c.Journal)
		p.write(filepath.Join(p.root, "paper/index.json"), c.Paper)
		p.made()
		for _, start := range c.Starts {
			if entry, err := p.checks.Start(t.Context(), start[0], start[1], nil); err == nil {
				e = &evening{playing: p, id: entry.Text("id"), template: start[1]}
				break
			}
		}
		return nil
	})
	if e == nil {
		t.Fatal("no check could be started")
	}
	return e
}

func (e *evening) entry() *pyjson.Object { return e.kept().In(e.id) }

// catchUp is an evening as a console just started lives it, its line empty. It gives the check's last run.
func (e *evening) catchUp() (bool, string) {
	e.t.Helper()
	e.made()
	asked, err := e.checks.CatchUp(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	run, _ := e.entry().In("last").Get("run").(string)
	return asked, run
}

func TestAForwardRunWaitsForAnEmptyLineAndIsAskedAgainWhenCut(t *testing.T) {
	e := anEvening(t)
	if _, err := e.runs.Extend(e.template, &backtests.Again{
		First: day(t, "2026-09-01"), Last: day(t, "2026-09-02"), Name: "The operator's",
		Nightly: pyjson.Obj("configuration", "x"), Signals: []*pyjson.Object{pyjson.Obj("action", "long")},
		Positions: []*pyjson.Object{}}); err != nil {
		t.Fatal(err)
	}
	if asked, err := e.checks.CatchUp(context.Background()); asked || err != nil {
		t.Fatal("asked while a run waits:", asked, err)
	}
	asked, first := e.catchUp()
	if !asked || first == "" {
		t.Fatal("not asked with the line empty")
	}
	e.finish(first, []any{"interrupted"})
	e.made()
	if _, err := e.checks.Settle(); err != nil || e.entry().In("last").Get("run") != nil || e.entry().In("last").Get("to") != nil {
		t.Fatal("a cut run stays the check's last:", err, e.entry().In("last"))
	}
	if asked, again := e.catchUp(); !asked || again == first || again == "" {
		t.Error("a run cut by a restart is not asked again:", asked, again)
	}
}

func TestAForwardChecksRunCannotBeACandidate(t *testing.T) {
	e := anEvening(t)
	_, run := e.catchUp()
	e.finish(run, []any{"done", 1.0, 100.0, 2.0})
	if why := e.checks.CandidateRefusal(run); !strings.HasPrefix(why, "A forward check judges a finished run of one combination") {
		t.Errorf("refused %q", why)
	}
}

func TestAVerdictIsSaidOnce(t *testing.T) {
	e := anEvening(t)
	e.now = e.now.AddDate(0, 0, 30)
	_, run := e.catchUp()
	e.finish(run, []any{"done", 1.0, -900.0, 3.0})
	var said []string
	e.made()
	e.checks.Log = slog.New(slog.DiscardHandler)
	e.checks.Notify = func(_ context.Context, line string) error { said = append(said, line); return nil }
	settle := func() (ends []bool) { // of each line said, whether it is the end's
		said = nil
		if _, err := e.checks.Settle(); err != nil {
			t.Fatal(err)
		}
		e.checks.Wait()
		for _, line := range said {
			ends = append(ends, strings.Contains(line, "' ended ("))
		}
		return ends
	}
	if got := settle(); !slices.Equal(got, []bool{false, true}) || e.entry().Get("why") != "broken" {
		t.Fatalf("the verdict, then the end: %q, %v", said, e.entry().Get("why"))
	}
	if _, err := e.checks.change(e.id, func(entry *pyjson.Object) {
		entry.Set("state", Active).In("last").Set("settled", false)
	}); err != nil {
		t.Fatal(err)
	}
	if got := settle(); !slices.Equal(got, []bool{true}) {
		t.Errorf("the same verdict judged again, said %q, want the end alone", said)
	}
}

func TestAForwardCheckEndsAfterItsDays(t *testing.T) {
	e := anEvening(t)
	e.now = e.now.AddDate(0, 0, 100)
	_, run := e.catchUp()
	e.finish(run, []any{"done", 1.0, 150.0, 1.0})
	e.made()
	if _, err := e.checks.Settle(); err != nil {
		t.Fatal(err)
	}
	if entry := e.entry(); entry.Get("why") != "days" || len(entry.List("days")) < mostTestedDays {
		t.Error("after", len(entry.List("days")), "days:", entry.Get("state"), entry.Get("why"))
	}
}
