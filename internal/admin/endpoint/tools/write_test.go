package tools

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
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

	run     *pyjson.Object // the run Get answers, when a case needs more of it
	judged  *verdict.Judgement
	added   *pyjson.Object
	swept   *pyjson.Object
	checked any
	twins   []string
	checks  []string
	// What was asked of a rule put on or taken off, and as what it was made.
	switched []string
	as       string

	experiment string // the experiment the run was asked for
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
	if l.run != nil {
		return l.run.Clone().Set("id", id), nil
	}
	return pyjson.Obj("id", id, "kind", "run", "status", pyjson.Obj("state", "done"),
		"request", pyjson.Obj("from", "2026-10-13", "to", "2026-10-16")), nil
}

func (l *asking) Stress(id, kind string, _ backtests.By) (*pyjson.Object, error) {
	l.stressed = append(l.stressed, kind+" "+id)
	return pyjson.Obj("id", "20261019-210000-abcdef", "kind", "sweep"), nil
}

func (l *asking) RequestOf(string) (*pyjson.Object, error) {
	return pyjson.Obj("made_by", l.made, "experiment", l.experiment), nil
}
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

func (l *asking) Judged(string) (*verdict.Judgement, error) { return l.judged, nil }
func (l *asking) Research(string) (*pyjson.Object, error)   { return l.added, nil }
func (l *asking) ChosenIn(string) (*pyjson.Object, error)   { return nil, nil }
func (l *asking) Sweep(string) (*pyjson.Object, error)      { return l.swept, nil }
func (l *asking) Checked(string) (any, error)               { return l.checked, nil }
func (l *asking) Decomposition(string) (*pyjson.Object, error) {
	return nil, nil
}

func (l *asking) WithoutCaps(id string, _ backtests.By) (*pyjson.Object, error) {
	l.twins = append(l.twins, id)
	return pyjson.Obj("id", "20261019-220000-abcdef", "kind", "run"), nil
}

func (l *asking) Switched(id string, rule backtests.OwnRule, asked *pyjson.Object, _ backtests.By) (*pyjson.Object, error) {
	l.switched = append(l.switched, id+" "+string(rule)+" "+string(pyjson.MustMarshal(asked, pyjson.Style{})))
	return pyjson.Obj("id", "20261019-240000-abcdef", "kind", "run", "request", pyjson.Obj("switched", pyjson.Obj("rule", string(rule), "as", l.as))), nil
}

func (l *asking) ModelCheck(id string, _ backtests.By) (*pyjson.Object, error) {
	l.checks = append(l.checks, id)
	return pyjson.Obj("id", "20261019-230000-abcdef", "kind", "run", "model_check_of", id), nil
}

// forwards is the forward checks, made up: what was started, and what starting one is refused with.
type forwards struct {
	started []string
	refused error
}

func (f *forwards) Start(_ context.Context, experiment, candidate string, _ any) (*pyjson.Object, error) {
	if f.refused != nil {
		return nil, f.refused
	}
	f.started = append(f.started, experiment+" "+candidate)
	return pyjson.Obj("id", "f1234abcd", "start", "2026-10-19"), nil
}

func (f *forwards) OfExperiments() *pyjson.Object {
	found := &pyjson.Object{}
	for _, one := range f.started {
		experiment, _, _ := strings.Cut(one, " ")
		found.Set(experiment, pyjson.Obj("state", "active", "verdict", "too_early", "trades", int64(3)))
	}
	return found
}

func (f *forwards) Board() []any {
	return []any{pyjson.Obj("check", "f1234abcd", "days", int64(6), "verdict", "ahead", "family", "x")}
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

func TestAnExperimentIsOpenedListedAndConcluded(t *testing.T) {
	b, _, id := writing(t)
	one := b.answer("exp_get", pyjson.Obj("experiment_id", id))
	if one.Get("made_by") != claude || one.Get("family_trials") != int64(0) {
		t.Error(string(pyjson.MustMarshal(one, pyjson.Style{})))
	}
	if said := b.answer("exp_conclude", pyjson.Obj("experiment_id", id, "verdict", "rejected", "notes", "As random")); said.Get("verdict") != "rejected" {
		t.Error(said.Get("verdict"))
	}
	listed := b.answer("exp_get", &pyjson.Object{})
	if lines := objectsOf(listOf(listed.Get("experiments"))); len(lines) != 1 || lines[0].Get("id") != id || listed.Get("lockbox") != nil {
		t.Error(string(pyjson.MustMarshal(listed, pyjson.Style{})))
	}
	b.refuses("verdict", "exp_conclude", pyjson.Obj("experiment_id", id, "verdict", "great", "notes", ""))
	b.refuses("No experiment", "exp_get", pyjson.Obj("experiment_id", "nothere"))
	elsewhere := pyjson.Obj("experiment_id", "nothere", "trials", int64(3), "note", "x")
	b.refuses("No experiment", "exp_trials", elsewhere)
}

func TestAnExperimentNamesItsDaysAndCriteriaAndAFamilySpeltAlikeIsRefused(t *testing.T) {
	b, _, _ := writing(t)
	open := func(family string) *pyjson.Object {
		return pyjson.Obj("title", "Open block", "hypothesis", "H", "family", family)
	}
	opened := b.answer("exp_new", open("kernel").Set("motivated_by", []any{"2026-10-14"}).
		Set("criteria", []any{pyjson.Obj("figure", "edge_t", "bound", "at_least", "value", 2.6)}))
	found := b.answer("exp_get", pyjson.Obj("experiment_id", opened.Get("id")))
	if len(listOf(found.Get("motivated_by"))) != 1 || len(listOf(found.Get("criteria"))) != 1 || objectOf(opened.Get("family_record")).Get("experiments") != int64(1) {
		t.Error(string(pyjson.MustMarshal(found, pyjson.Style{})))
	}
	b.refuses("not a figure criteria take", "exp_new", open("kernel").Set("criteria", []any{pyjson.Obj("figure", "luck", "bound", "at_least", "value", int64(1))}))
	b.refuses("still to come", "exp_new", open("kernel").Set("motivated_by", []any{"2030-01-02"}))
	b.refuses("looks like the family 'ema cross'", "exp_new", open("Ema cross"))
	if said := b.answer("exp_new", open("Ema cross").Set("new_family", true)); said.Get("family") != "Ema cross" {
		t.Error(said.Get("family"))
	}
}

func TestAKeptConclusionNamesItsCandidateKeepsItsChecksAndStartsItsForwardCheck(t *testing.T) {
	b, l, id := writing(t)
	ahead := &forwards{}
	b.research.Forward = ahead
	l.judged = &verdict.Judgement{Checks: []verdict.Check{{ID: "sample", State: "fail"}, {ID: "data", State: "pass"}, {ID: "edge", State: "open"}},
		Verdict: verdict.Verdict{Tone: "fail"}}
	l.run, l.experiment = pyjson.Obj("kind", "run"), id
	l.added = pyjson.Obj("family", pyjson.Obj("trials", int64(1)))
	kept := pyjson.Obj("experiment_id", id, "verdict", "kept", "notes", "n")
	b.refuses("names its candidate", "exp_conclude", kept)
	candidate := "20261019-200000-abcdef"
	said := b.answer("exp_conclude", kept.Clone().Set("candidate", candidate))
	checks := objectOf(said.Get("checks"))
	if said.Get("candidate") != candidate || said.Get("bar") != "fail" || objectOf(said.Get("forward")).Get("started") != "f1234abcd" ||
		objectOf(said.Get("forward")).Get("from") != "2026-10-19" || len(ahead.started) != 1 || ahead.started[0] != id+" "+candidate ||
		len(listOf(checks.Get("failed"))) != 1 || objectOf(checks.Get("family")).Get("trials") != int64(1) {
		t.Error(string(pyjson.MustMarshal(said, pyjson.Style{})), ahead.started)
	}
	one := b.answer("exp_get", pyjson.Obj("experiment_id", id))
	if objectOf(one.Get("checks")).Get("bar") != "fail" || objectOf(one.Get("forward")).Get("verdict") != "too_early" {
		t.Error(string(pyjson.MustMarshal(one, pyjson.Style{})))
	}
	if _, err := b.research.Journal.(*experiments.Journal).RecordReview(id, "20261120-180000-aaaaaa", new("negative"), new("Two days.")); err != nil {
		t.Fatal(err)
	}
	listed := b.answer("exp_get", &pyjson.Object{})
	line := objectsOf(listOf(listed.Get("experiments")))[0]
	total := objectOf(objectOf(listed.Get("track_record")).Get("total"))
	challenger := objectsOf(listOf(listed.Get("challengers")))[0]
	if objectOf(line.Get("forward")).Get("state") != "active" || objectOf(line.Get("review")).Get("tone") != "negative" ||
		total.Get("kept") != int64(1) || total.Get("kept_against_bar") != int64(1) ||
		challenger.Get("verdict") != "ahead" || challenger.Has("family") {
		t.Error(string(pyjson.MustMarshal(listed, pyjson.Style{})))
	}
}

func TestACandidateIsOneOfTheExperimentsRunsAndARefusedForwardCheckLeavesItKept(t *testing.T) {
	b, l, id := writing(t)
	ahead := &forwards{refused: refuse.NotPossiblef("10 forward checks run already")}
	b.research.Forward = ahead
	l.run = pyjson.Obj("kind", "run")
	kept := pyjson.Obj("experiment_id", id, "verdict", "kept", "notes", "n", "candidate", "20261019-200000-abcdef")
	b.refuses("is not one of experiment", "exp_conclude", kept)
	b.answer("backtest_start", runOf(id)) // its run now, by the journal
	said := b.answer("exp_conclude", kept.Set("candidate", "20261019-200001-abcdef"))
	if refused := objectOf(said.Get("forward")).Text("refused"); said.Get("verdict") != "kept" || !strings.HasPrefix(refused, "10 forward checks") {
		t.Error(string(pyjson.MustMarshal(said, pyjson.Style{})))
	}
}

func TestARunsResultSaysItsVerdictItsResearchAndItsParts(t *testing.T) {
	b, l, id := writing(t)
	l.run = pyjson.Obj("kind", "run", "experiment", id, "request", &pyjson.Object{})
	l.judged = &verdict.Judgement{Checks: []verdict.Check{{ID: "sample", State: "fail"}}, Verdict: verdict.Verdict{Tone: "fail"}}
	l.added = pyjson.Obj("motivated", pyjson.Obj("in_run", int64(1)))
	run := "20261019-200000-abcdef"
	part := func(name string) *pyjson.Object {
		return b.answer("backtest_result", pyjson.Obj("run_id", run, "part", name))
	}
	summary := part("summary")
	judged := objectOf(summary.Get("verdict"))
	if judged.Get("tone") != "fail" || objectsOf(listOf(judged.Get("checks")))[0].Get("id") != "sample" || objectOf(summary.Get("research")).Get("motivated") == nil {
		t.Error(string(pyjson.MustMarshal(summary, pyjson.Style{})))
	}
	if said := part("decomposition").Text("note"); !strings.Contains(said, "No twin") {
		t.Error(said)
	}
	if said := part("model_check").Text("note"); !strings.Contains(said, "Only a model check") {
		t.Error(said)
	}
	l.checked = pyjson.Obj("paired", int64(2))
	if said := part("model_check"); said.Get("paired") != int64(2) {
		t.Error(string(pyjson.MustMarshal(said, pyjson.Style{})))
	}
	cell := func(value, total float64) *pyjson.Object {
		figures := func(days int64) *pyjson.Object { return pyjson.Obj("total_percent", total, "days", days) }
		return pyjson.Obj("values", []any{value}, "tuning", figures(15), "held_out", figures(7), "whole", figures(22))
	}
	l.swept = pyjson.Obj("axes", []any{pyjson.Obj("kind", "input", "name", "in_23", "values", []any{15.0, 18.0, 20.0, 22.0})},
		"cells", []any{cell(15, 5), cell(18, 4), cell(20, 112.4), cell(22, -20)})
	plateau := objectOf(part("sweep").Get("plateau"))
	if best, _ := pyjson.Whole(plateau.Get("best")); best != 2 || plateau.Get("knife_edge") != true {
		t.Error(string(pyjson.MustMarshal(plateau, pyjson.Style{})))
	}
}

// What is made from a finished run is counted as the lab counts it: a stress or a model check is no trial, a twin
// without the day's caps is one, neighbours are one fewer than their values.
func TestRunsMadeFromAFinishedRunAreCountedAsTheLabCounts(t *testing.T) {
	b, l, id := writing(t)
	run := "20261019-200000-abcdef"
	derive := func(kind string) *pyjson.Object {
		return pyjson.Obj("run_id", run, "kind", kind, "experiment_id", id)
	}
	checked := b.answer("backtest_derive", derive("model_check"))
	twin := b.answer("backtest_derive", derive("caps_off"))
	if checked.Get("trials_recorded") != int64(0) || checked.Get("model_check_of") != run || twin.Get("trials_recorded") != int64(1) ||
		len(l.checks) != 1 || len(l.twins) != 1 {
		t.Error(l.checks, l.twins, string(pyjson.MustMarshal(twin, pyjson.Style{})))
	}
	rule := pyjson.Obj("script", pyjson.Obj("id", "s1", "version", int64(1)), "inputs", []any{pyjson.Obj("id", "in_0", "value", int64(10))})
	l.run = pyjson.Obj("kind", "run", "status", pyjson.Obj("state", "done"),
		"settings", pyjson.Obj("settings", pyjson.Obj("stoploss_percent", int64(-15))),
		"request", pyjson.Obj("from", "2026-10-13", "to", "2026-10-16", "source", pyjson.Obj("kind", "pine", "rule", rule)))
	near := b.answer("backtest_derive", derive("neighbours").Set("parameter", "stoploss_percent"))
	inputs := b.answer("backtest_derive", derive("neighbours").Set("parameter", "in_0").Set("values", []any{int64(10), int64(12), int64(14)}))
	axis := objectsOf(l.asked[0].In("sweep").List("axes"))[0]
	if near.Get("trials_recorded") != int64(4) || inputs.Get("trials_recorded") != int64(2) || axis.Get("kind") != "setting" ||
		string(pyjson.MustMarshal(axis.Get("values"), pyjson.Style{})) != "[-19, -17, -15, -13, -11]" ||
		objectsOf(l.asked[1].In("sweep").List("axes"))[0].Get("kind") != "input" || l.by[0].Maker != claude || l.by[0].Experiment != id {
		t.Error(string(pyjson.MustMarshal(l.asked[0], pyjson.Style{})))
	}
	b.refuses("not an input", "backtest_derive", derive("neighbours").Set("parameter", "in_7"))
	// Never the journal in the place of a rule's signals.
	l.run.In("request").Set("source", pyjson.Obj("kind", "ta_signals", "rule", pyjson.Obj("id", "a00000000001"))).Set("chart", &pyjson.Object{})
	b.refuses("Claude's runs replay a Pine script", "backtest_derive", derive("neighbours").Set("parameter", "stoploss_percent"))
	if len(l.asked) != 2 {
		t.Error("asked")
	}
}

func TestAWaitSaysWhatIsUnfinished(t *testing.T) {
	b, l, _ := writing(t)
	for state, unfinished := range map[string]int64{"queued": 1, "running": 1, "done": 0, "failed": 0} {
		l.state = state
		answer := b.answer("backtest_wait", pyjson.Obj("run_ids", []any{"20261019-200000-abcdef"}, "seconds", int64(0)))
		if got, _ := pyjson.Whole(answer.Get("unfinished")); got != unfinished {
			t.Error(state, got)
		}
	}
	b.refuses("Wait for 1 to", "backtest_wait", pyjson.Obj("run_ids", []any{}))
}
