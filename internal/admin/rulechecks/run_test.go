package rulechecks

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

// studies keep what they were asked, and answer a run test.
type studies struct {
	mu    sync.Mutex
	busy  bool
	asked []*pyjson.Object
}

func (s *studies) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy
}

func (s *studies) Study(_ context.Context, _ string, request *pyjson.Object) (*pyjson.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, request)
	return pyjson.Obj("ok", true, "tested", pyjson.Obj("findings", []any{}, "days", []any{}, "compared", int64(3))), nil
}

func (s *studies) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asked)
}

// Run tests are asked once each, twenty at most, wait while a study runs, end six an hour, and leave out the lock box.
func TestTheRunTestsWaitTheirTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder, scripts, rules, rule := aRule(t)
		study := &studies{busy: true}
		from, err := pytime.ParseDate("2026-10-20")
		if err != nil {
			t.Fatal(err)
		}
		read := &rulecheck.Read{Check: pyjson.Obj("version", int64(1), "findings", []any{}), TradingView: []any{}}
		checks := New(Settings{Folder: folder, Scripts: scripts, Rules: rules, Studies: study, Checker: &said{read: read},
			Memory:  func() (process.Usage, bool) { return process.Usage{}, false },
			LockBox: func() *experiments.LockBox { return &experiments.LockBox{From: from} },
			Log:     slog.New(slog.DiscardHandler)})

		asked := func(days int) error {
			_, err := checks.Ask(pyjson.Obj("rule", rule.ID), pyjson.Obj("history_days", int64(days)), "")
			return err
		}
		for days := range mostQueued {
			if err := asked(days); err != nil {
				t.Fatal(err)
			}
		}
		if err := asked(0); err != nil || checks.tests.len() != mostQueued {
			t.Errorf("the same test asked again: %v, %d wait", err, checks.tests.len())
		}
		if err := asked(mostQueued); !refuse.Is(err, refuse.NotPossible) {
			t.Errorf("one more than may wait: %v", err)
		}

		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() { defer close(ended); checks.Run(ctx) }()
		time.Sleep(time.Hour)
		if study.count() != 0 {
			t.Errorf("%d tests ran while a study did", study.count())
		}
		study.mu.Lock()
		study.busy = false
		study.mu.Unlock()
		time.Sleep(50 * time.Minute)
		if study.count() != runsAnHour {
			t.Errorf("%d tests in the first hour, %d may", study.count(), runsAnHour)
		}
		time.Sleep(15 * time.Minute)
		if study.count() != 2*runsAnHour {
			t.Errorf("%d tests after the hour passed", study.count())
		}
		stop()
		<-ended
		synctest.Wait()

		if said := string(pyjson.MustMarshal(study.asked[0].Get("avoid"), pyjson.Style{})); said != `[["2026-10-20", null]]` {
			t.Errorf("the days left out: %s", said)
		}
		entry, err := checks.OfRule(t.Context(), &rule)
		if err != nil {
			t.Fatal(err)
		}
		// Twelve ran with settings of their own: the newest five are kept.
		kept := checks.Store.Get(entry.Text("digest")).Objects("tests")
		if len(kept) != testsKept || !pyjson.Equal(kept[0].In("settings").Get("history_days"), int64(2*runsAnHour-1)) {
			t.Errorf("kept %d tests, the newest %v", len(kept), kept[0].In("settings").Get("history_days"))
		}
		checks.Close()
	})
}

// A run test is refused where no study runs; one counts for a rule only when made as the rule runs.
func TestARunTestCountsOnlyAsTheRuleRuns(t *testing.T) {
	folder, scripts, rules, rule := aRule(t)
	checks := New(Settings{Folder: folder, Scripts: scripts, Rules: rules, Checker: &said{}, Log: slog.New(slog.DiscardHandler)})
	if _, err := checks.Ask(pyjson.Obj("rule", rule.ID), &pyjson.Object{}, ""); !refuse.Is(err, refuse.NotPossible) {
		t.Errorf("without studies: %v", err)
	}
	as := func(change func(*pyjson.Object)) bool {
		settings := pyjson.Obj("rule", rule.ID, "asset", "capital/US100", "side", rule.Kept.Get("side"), "bars", rule.Kept.Get("bars"),
			"inputs", &pyjson.Object{}, "history_days", int64(1))
		change(settings)
		return matching(pyjson.Obj("tests", []any{pyjson.Obj("settings", settings)}), &rule) != nil
	}
	if !as(func(*pyjson.Object) {}) {
		t.Fatal("a test made as the rule runs does not count")
	}
	for key, other := range map[string]any{
		"rule": "other", "asset": "capital/DE40", "side": "ask", "inputs": pyjson.Obj("in_0", int64(2)),
		"bars": pyjson.Obj("type", "time", "timeframe", "5"),
	} {
		if as(func(settings *pyjson.Object) { settings.Set(key, other) }) {
			t.Errorf("a test with another %s counts", key)
		}
	}
}
