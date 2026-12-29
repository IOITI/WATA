package tools

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// madeSizes is the runs of other sizes, made up: what was asked, and by whom.
type madeSizes struct {
	asked   []string
	by      backtests.By
	alone   bool
	refused error
}

func (s *madeSizes) Ask(_ context.Context, id string, sizes []string, by backtests.By) ([]*pyjson.Object, error) {
	if s.refused != nil {
		return nil, s.refused
	}
	s.asked, s.by = append(s.asked, id+" "+strings.Join(sizes, " ")), by
	made := make([]*pyjson.Object, len(sizes))
	for i := range sizes {
		made[i] = pyjson.Obj("id", "20261019-22000"+strconv.Itoa(i)+"-abcdef", "kind", "run",
			"request", pyjson.Obj("source", pyjson.Obj("rule", pyjson.Obj("bars", pyjson.Obj("type", "range", "ticks", int64(30))))))
	}
	return made, nil
}

func (s *madeSizes) Family(_ context.Context, id string) (*pyjson.Object, error) {
	rows := []*pyjson.Object{pyjson.Obj("label", "R60", "base", true, "run", pyjson.Obj("id", id, "status", pyjson.Obj("state", "done"), "request", pyjson.Obj("long", "text")),
		"figures", pyjson.Obj("trades", int64(40)), "judged", pyjson.Obj("checks", []any{
			pyjson.Obj("label", "Enough trades", "state", "pass"), pyjson.Obj("label", "Beats random entries", "state", "fail"),
		}, "verdict", pyjson.Obj("sentence", "Not to be believed")))}
	if s.alone {
		return pyjson.Obj("base", id, "sizes", rows, "compared", nil), nil
	}
	return pyjson.Obj("base", id, "sizes", append(rows, rows[0]), "compared", pyjson.Obj("days", int64(20), "by_day", []any{pyjson.Obj("day", "2026-10-13")})), nil
}

func (s *madeSizes) Offer(context.Context, string, []string) (*pyjson.Object, error) {
	return pyjson.Obj("sizes", []any{pyjson.Obj("label", "R30")}), nil
}

func otherSizes(experiment string, sizes ...any) *pyjson.Object {
	return pyjson.Obj("run_id", "20261019-200000-abcdef", "kind", "bar_sizes", "experiment_id", experiment, "sizes", sizes)
}

// Each size is a run of the day's budget and a trial of the experiment, whose days are held to what a request may simulate
// one size at a time; all are asked or none is.
func TestEachSizeCountsAsARunAndATrial(t *testing.T) {
	b, l, id := writing(t)
	made := &madeSizes{}
	b.research.Sizes = made
	answer := b.answer("backtest_derive", otherSizes(id, "R30", "R45", "R90"))
	if len(answer.List("runs")) != 3 || answer.Get("trials_recorded") != int64(3) || answer.Get("family_trials") != int64(3) {
		t.Fatal(string(pyjson.MustMarshal(answer, pyjson.Style{})))
	}
	if !slices.Equal(made.asked, []string{"20261019-200000-abcdef R30 R45 R90"}) || made.by.Maker != claude || made.by.Experiment != id {
		t.Errorf("%v by %+v", made.asked, made.by)
	}
	b.refuses("Name the sizes", "backtest_derive", otherSizes(id))

	// 29 of the day's 30 are used: room for one, not for two.
	for i := range 29 {
		l.mine = append(l.mine, "20261019-1000"+strconv.Itoa(10+i)+"-abcdef")
	}
	b.refuses("ask for fewer", "backtest_derive", otherSizes(id, "R30", "R45"))
	if len(made.asked) != 1 {
		t.Error("some were asked all the same")
	}
	b.answer("backtest_derive", otherSizes(id, "R30"))

	// 4 days × (1 + 1,000) are within 5,000 for each, though not for the two together.
	l.mine = nil
	l.run = pyjson.Obj("kind", "run", "status", pyjson.Obj("state", "done"),
		"request", pyjson.Obj("from", "2026-10-13", "to", "2026-10-16", "baseline", pyjson.Obj("repetitions", int64(1000))))
	b.answer("backtest_derive", otherSizes(id, "R30", "R45"))
	l.run.In("request").In("baseline").Set("repetitions", int64(1250))
	b.refuses("5,000 a request may", "backtest_derive", otherSizes(id, "R30"))

	made.refused = refuse.NotPossiblef("R1: too many bars")
	l.run = nil
	trials, _ := b.research.Journal.FamilyTrials("ema cross")
	b.refuses("too many bars", "backtest_derive", otherSizes(id, "R1"))
	if after, _ := b.research.Journal.FamilyTrials("ema cross"); after != trials {
		t.Error("a size refused is counted as a trial")
	}
}

// rooms is a research task with so many backtests left.
type rooms struct {
	TaskWork
	left int
}

func (o *rooms) Room(_, _ string, backtests int) (*pyjson.Object, error) {
	if backtests > o.left {
		return nil, refuse.NotPossiblef("The task has %d left", o.left)
	}
	return pyjson.Obj(), nil
}

func (o *rooms) Ran(string, string, string, string) (*pyjson.Object, error) {
	o.left--
	return pyjson.Obj("backtests_left", int64(o.left)), nil
}

func TestEachSizeIsABacktestOfATask(t *testing.T) {
	b, _, id := writing(t)
	made, work := &madeSizes{}, &rooms{left: 3}
	b.research.Sizes, b.research.Tasks = made, work
	const task = "20261019-200000-abcdef"
	b.refuses("has 3 left", "backtest_derive", otherSizes(id, "R15", "R30", "R45", "R90").Set("task_id", task))
	if len(made.asked) != 0 {
		t.Fatal("asked past the task's budget")
	}
	answer := b.answer("backtest_derive", otherSizes(id, "R30", "R45").Set("task_id", task))
	if work.left != 1 || answer.In("task").Get("backtests_left") != int64(1) {
		t.Errorf("%d left: %s", work.left, pyjson.MustMarshal(answer, pyjson.Style{}))
	}
}

// The family is read from any of its runs, without what fills an answer and says nothing; a run alone says what it may be
// made again on.
func TestAFamilyIsReadAsAPart(t *testing.T) {
	b, _, _ := writing(t)
	made := &madeSizes{}
	b.research.Sizes = made
	asked := pyjson.Obj("run_id", "20261019-200000-abcdef", "part", "sizes")
	answer := b.answer("backtest_result", asked)
	row := answer.Objects("sizes")[0]
	if row.Get("run") != "20261019-200000-abcdef" || row.Get("verdict") != "Not to be believed" || len(row.List("unmet")) != 1 {
		t.Error(string(pyjson.MustMarshal(answer, pyjson.Style{})))
	}
	if answer.In("compared").Has("by_day") || answer.Has("offered") {
		t.Error("each day of each size is said")
	}
	made.alone = true
	if answer = b.answer("backtest_result", asked); len(answer.List("offered")) != 1 {
		t.Error(string(pyjson.MustMarshal(answer, pyjson.Style{})))
	}
}
