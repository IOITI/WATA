package tools

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// asking is the backtests as the tools see them, made up: what waits, who asked for what, what was asked to stop or go.
type asking struct {
	Backtests
	Requester

	mine     []string // Claude's runs, by id
	waiting  int
	closed   []string
	made     string // who made the run asked about
	state    string
	measured string // when the turbos were measured

	asked     []*pyjson.Object
	by        []backtests.By
	stopped   []string
	removed   []string
	stressed  []string
	remeasure int
	during    func()
}

func (l *asking) IDs(backtests.Filter) []string { return l.mine }
func (l *asking) WaitingOf(string) int          { return l.waiting }
func (l *asking) Live(*float64) (settings.Settings, error) {
	return settings.Settings{ClosedDates: l.closed}, nil
}

func (l *asking) Ask(_ context.Context, body *pyjson.Object, by backtests.By) (*pyjson.Object, error) {
	l.asked, l.by = append(l.asked, body), append(l.by, by)
	if l.during != nil {
		l.during()
	}
	return pyjson.Obj("id", "20261019-20000"+strconv.Itoa(len(l.asked))+"-abcdef", "kind", "run"), nil
}

func (l *asking) Get(id string) (*pyjson.Object, error) {
	return pyjson.Obj("id", id, "kind", "run", "status", pyjson.Obj("state", "done"),
		"request", pyjson.Obj("from", "2026-10-13", "to", "2026-10-16")), nil
}

func (l *asking) Stress(id, kind string, _ backtests.By) (*pyjson.Object, error) {
	l.stressed = append(l.stressed, kind+" "+id)
	return pyjson.Obj("id", "20261019-210000-abcdef", "kind", "sweep"), nil
}

func (l *asking) RequestOf(string) (*pyjson.Object, error) { return pyjson.Obj("made_by", l.made), nil }
func (l *asking) StateOf(id string) (*pyjson.Object, error) {
	return pyjson.Obj("id", id, "state", l.state), nil
}

func (l *asking) Cancel(id string) (*pyjson.Object, error) {
	l.stopped = append(l.stopped, id)
	return pyjson.Obj("id", id), nil
}

func (l *asking) Delete(id string) error { l.removed = append(l.removed, id); return nil }
func (l *asking) TurboModel() *pyjson.Object {
	return pyjson.Obj("measure", pyjson.Obj("made_at", l.measured))
}

func (l *asking) MeasureTurbos(first, last pytime.Date) (*pyjson.Object, error) {
	l.remeasure++
	return pyjson.Obj("from", first.String(), "to", last.String()), nil
}

// writing is a bench whose journal and backtests can be written, and an open experiment of it.
func writing(t *testing.T) (*bench, *asking, string) {
	t.Helper()
	b := newBench(t)
	folder := t.TempDir()
	b.research.Journal = experiments.Open(filepath.Join(folder, "journal.jsonl"), filepath.Join(folder, "lockbox.json"), b.research.Now)
	l := &asking{made: claude, state: "done"}
	b.research.Backtests, b.research.Requests = l, l
	b.research.FreeDisk = func() (float64, bool) { return 50, true }
	b.research.Limits.WaitingRuns, b.research.Limits.RunsPerDay = 3, 30
	b.research.Limits.DaySimulations, b.research.Limits.FreeDisk = 5000, 5
	opened := b.answer("exp_new", pyjson.Obj("title", "Cross", "hypothesis", "H", "family", "ema cross"))
	return b, l, opened.Text("id")
}

func runOf(experiment string, request ...any) *pyjson.Object {
	body := pyjson.Obj("source", pyjson.Obj("kind", "journal"), "from", "2026-10-13", "to", "2026-10-16")
	for i := 0; i < len(request); i += 2 {
		body.Set(request[i].(string), request[i+1])
	}
	return pyjson.Obj("experiment_id", experiment, "request", body)
}

// A run is asked as Claude's, for an open experiment, within Claude's share of the line, the day, the days it simulates
// and the disk. Nothing refused is asked of the backtests.
func TestARunIsAskedForWithinClaudesShare(t *testing.T) {
	today := make([]string, 30)
	for i := range today {
		today[i] = "20261019-1000" + strconv.Itoa(10+i) + "-abcdef"
	}
	for said, set := range map[string]func(*asking, *bench){
		"wait already (at most 3)": func(l *asking, _ *bench) { l.waiting = 3 },
		"the day's budget":         func(l *asking, _ *bench) { l.mine = today },
		"5,000 a request may":      func(_ *asking, b *bench) { b.research.Limits.DaySimulations = 5000 },
		"GB free, under the 5 GB": func(_ *asking, b *bench) {
			b.research.FreeDisk = func() (float64, bool) { return 4.9, true }
		},
	} {
		b, l, id := writing(t)
		set(l, b)
		given := runOf(id)
		if said == "5,000 a request may" {
			given = runOf(id, "baseline", pyjson.Obj("repetitions", int64(1250)))
		}
		b.refuses(said, "backtest_start", given)
		if len(l.asked) != 0 {
			t.Error(said, "and yet asked")
		}
	}
	// Yesterday's runs are not of today's budget, and 4 trading days × (1 + 1,249) are just within.
	b, l, id := writing(t)
	l.mine = []string{"20261018-100000-abcdef"}
	b.research.Limits.RunsPerDay = 1
	answer := b.answer("backtest_start", runOf(id, "baseline", pyjson.Obj("repetitions", int64(1249))))
	if answer.Get("trials_recorded") != int64(1) || answer.Get("family_trials") != int64(1) || len(l.asked) != 1 {
		t.Error(string(pyjson.MustMarshal(answer, pyjson.Style{})))
	}
	if by := l.by[0]; by.Maker != claude || by.Through != "claude-mac" || by.Experiment != id || by.LockBox != nil {
		t.Errorf("asked by %+v", by)
	}
	// A closed date is no day of it: 3 days × 1,251.
	l.closed = []string{"14/10/2026"}
	b.research.Limits.RunsPerDay = 30
	b.answer("backtest_start", runOf(id, "baseline", pyjson.Obj("repetitions", int64(1250))))
}

func TestASweepCountsItsCombinationsAndIsToldTheFamilysTrials(t *testing.T) {
	b, l, id := writing(t)
	b.answer("exp_trials", pyjson.Obj("experiment_id", id, "trials", int64(7), "note", "by eye"))
	sweep := pyjson.Obj("axes", []any{pyjson.Obj("name", "a", "values", []any{int64(1), int64(2), int64(3)}),
		pyjson.Obj("name", "b", "values", []any{int64(1), int64(2)})}, "trials_before", int64(0))
	answer := b.answer("backtest_start", runOf(id, "sweep", sweep))
	if answer.Get("trials_recorded") != int64(6) || answer.Get("family_trials") != int64(13) || l.asked[0].In("sweep").Get("trials_before") != int64(7) {
		t.Error(string(pyjson.MustMarshal(answer, pyjson.Style{})), l.asked[0].In("sweep").Get("trials_before"))
	}
}

func TestTheSameRequestSentAgainWithItsKeyIsNotQueuedTwice(t *testing.T) {
	b, l, id := writing(t)
	given := runOf(id).Set("idempotency_key", "once")
	first := b.answer("backtest_start", given)
	if again := b.answer("backtest_start", given); again.Get("id") != first.Get("id") || len(l.asked) != 1 {
		t.Error("queued twice", len(l.asked))
	}
}

func TestARunNeedsAnOpenExperimentAndASourceClaudeMayReplay(t *testing.T) {
	b, l, id := writing(t)
	b.refuses("No experiment", "backtest_start", runOf("nothere"))
	b.refuses("Claude's runs replay", "backtest_start", runOf(id, "source", pyjson.Obj("kind", "ta_signals")))
	b.refuses("Paper runs", "backtest_start", runOf(id, "paper", pyjson.Obj("rule", "live")))
	b.answer("exp_conclude", pyjson.Obj("experiment_id", id, "verdict", "rejected", "notes", "no edge"))
	b.refuses("concluded", "backtest_start", runOf(id))
	b.refuses("concluded", "backtest_derive", pyjson.Obj("run_id", "20261019-200000-abcdef", "kind", "stress", "experiment_id", id))
	if len(l.asked) != 0 || len(l.stressed) != 0 {
		t.Error("asked")
	}
}

// The lock box only grows at Claude's hand; its days are run only as a candidate's final check, which the journal notes.
func TestTheLockBoxIsRunOnlyAsAFinalCheck(t *testing.T) {
	b, l, id := writing(t)
	b.answer("lockbox_set", pyjson.Obj("start_day", "2026-10-16"))
	b.refuses("may only grow", "lockbox_set", pyjson.Obj("start_day", "2026-10-20", "end_day", "2026-10-23"))
	b.refuses("lockbox_final", "backtest_start", runOf(id))
	b.refuses("lockbox_final", "backtest_derive", pyjson.Obj("run_id", "20261019-200000-abcdef", "kind", "stress", "experiment_id", id))
	if len(l.asked) != 0 || len(l.stressed) != 0 {
		t.Fatal("asked")
	}
	b.answer("backtest_start", runOf(id).Set("lockbox_final", true))
	if len(l.by) != 1 || l.by[0].LockBox.Get("final") != true {
		t.Error("not said to be the final check")
	}
	experiment, err := b.research.Journal.Get(id)
	if err != nil || !strings.Contains(string(pyjson.MustMarshal(experiment.Object(), pyjson.Style{})), `"lockbox": true`) {
		t.Error("the journal does not note it", err)
	}
}

func TestAStressIsNoTrialAndNeighboursNameAParameter(t *testing.T) {
	b, l, id := writing(t)
	run := "20261019-200000-abcdef"
	stress := b.answer("backtest_derive", pyjson.Obj("run_id", run, "kind", "stress", "experiment_id", id))
	noise := b.answer("backtest_derive", pyjson.Obj("run_id", run, "kind", "noise_stress", "experiment_id", id))
	if stress.Get("trials_recorded") != int64(0) || noise.Get("trials_recorded") != int64(0) || len(l.stressed) != 2 || l.stressed[0] == l.stressed[1] {
		t.Error(l.stressed)
	}
	b.refuses("kind is one of", "backtest_derive", pyjson.Obj("run_id", run, "kind", "repeat", "experiment_id", id))
	b.refuses("Name the parameter", "backtest_derive", pyjson.Obj("run_id", run, "kind", "neighbours", "experiment_id", id))
}

func TestClaudeStopsOrRemovesItsOwnRunsOnly(t *testing.T) {
	b, l, _ := writing(t)
	run := pyjson.Obj("run_id", "20261019-200000-abcdef")
	l.made = "operator"
	b.refuses("only its own", "backtest_remove", run)
	l.made = ""
	b.refuses("only its own", "backtest_remove", run)
	if len(l.stopped)+len(l.removed) != 0 {
		t.Fatal("touched", l.stopped, l.removed)
	}
	l.made = claude
	for _, state := range []string{"queued", "running"} {
		l.state = state
		if answer := b.answer("backtest_remove", run); answer.Get("stopped") == nil {
			t.Error(state, "not stopped")
		}
	}
	l.state = "done"
	if b.answer("backtest_remove", run).Get("removed") == nil || len(l.stopped) != 2 || len(l.removed) != 1 {
		t.Error(l.stopped, l.removed)
	}
}

func TestTheTurboModelIsMeasuredAgainOnlyWhenItIsOld(t *testing.T) {
	b, l, _ := writing(t)
	given := pyjson.Obj("start_day", "2026-10-13", "end_day", "2026-10-16")
	at := func(age time.Duration) string { return b.research.Now().Add(-age).UTC().Format("2006-01-02T15:04:05Z") }
	l.measured = at(7*24*time.Hour - time.Minute)
	b.refuses("within a week", "turbo_model_measure", given)
	l.measured = at(7*24*time.Hour + time.Minute)
	b.answer("turbo_model_measure", given)
	l.measured = ""
	b.answer("turbo_model_measure", given)
	if l.remeasure != 2 {
		t.Error(l.remeasure)
	}
}

// A run from a rule is made from one of Claude's alone, on the rule's own history unless the request says another.
func TestARunFromARuleIsMadeFromClaudesAlone(t *testing.T) {
	b, l, id := writing(t)
	mine := b.answer("rule_shadow_save", b.newRule("history_days", int64(2))).Text("id")
	loaded, err := b.research.Rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := b.research.Rules.Create(picked(b.rule(mine).Kept, storedFields).Set("name", "Theirs"), loaded.Revision, pine.Shadow, "")
	if err != nil {
		t.Fatal(err)
	}
	from := func(rule string) *pyjson.Object {
		return runOf(id, "source", pyjson.Obj("kind", "pine", "from_rule", pyjson.Obj("id", rule)))
	}
	b.refuses("Claude's own rules", "backtest_start", from(theirs.Rule.ID))
	if len(l.asked) != 0 {
		t.Fatal("asked")
	}
	b.answer("backtest_start", from(mine))
	asked := from(mine)
	asked.In("request").Set("changes", pyjson.Obj("history_days", int64(5)))
	b.answer("backtest_start", asked)
	for i, want := range []int64{2, 5} {
		if got, _ := pyjson.Whole(l.asked[i].In("changes").Get("history_days")); got != want {
			t.Error(i, "replayed on", got, "days, not", want)
		}
	}
}
