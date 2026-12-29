package tools

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
)

const twinned = "20261019-200000-abcdef"

// besides is the twins of a run, made up: two that are done, or none.
type besides struct{ alone bool }

func (b besides) Around(id string) (*pyjson.Object, error) {
	twins := []any{}
	if !b.alone {
		for _, as := range []string{"on", "harsher"} {
			twins = append(twins, pyjson.Obj("id", as, "switched", pyjson.Obj("rule", "limit", "as", as, "values", &pyjson.Object{}),
				"status", pyjson.Obj("state", "done"), "request", pyjson.Obj("long", "text")))
		}
	}
	return pyjson.Obj("run", id, "twins", twins), nil
}

func (b besides) Beside(id, twin string) (*pyjson.Object, error) {
	if b.alone {
		return nil, nil
	}
	if twin != "" {
		return nil, fmt.Errorf("the twin %s was named", twin)
	}
	rows := []*pyjson.Object{pyjson.Obj("group", "after", "without", pyjson.Obj("percent", -50.0)), pyjson.Obj("group", "both", "points", 0.0)}
	for i := range 30 {
		rows = append(rows, pyjson.Obj("group", "left_out", "without", pyjson.Obj("percent", float64(i)-20)))
	}
	side := func(id string) *pyjson.Object {
		return pyjson.Obj("run", pyjson.Obj("id", id, "name", "Crosses", "request", pyjson.Obj("long", "text")), "total_percent", 1.5)
	}
	return pyjson.Obj("rule", "limit", "with", side("on"), "without", side(id), "rows", append(rows, pyjson.Obj("group", "both", "points", -25.0)),
		"list", []any{pyjson.Obj("day", "2026-10-13", "with", 1.0, "without", -2.0, "parted_at", nil)}), nil
}

// A rule put on or taken off is a try like another; paid at its limit, a run chooses nothing.
func TestATwinIsATry(t *testing.T) {
	b, l, id := writing(t)
	asked := pyjson.Obj("run_id", twinned, "kind", "limit", "experiment_id", id, "changes", pyjson.Obj("limit_percent", 0.5))
	for as, tries := range map[string]int64{backtests.SwitchedOn: 1, backtests.SwitchedOff: 1, backtests.Harsher: 0} {
		l.as = as
		if answer := b.answer("backtest_derive", asked); answer.Get("trials_recorded") != tries {
			t.Errorf("%s: %s", as, pyjson.MustMarshal(answer, pyjson.Style{}))
		}
	}
	if l.switched[0] != twinned+` limit {"limit_percent": 0.5}` {
		t.Errorf("asked %v", l.switched)
	}
	before := len(l.switched)
	l.run = pyjson.Obj("kind", "run", "status", pyjson.Obj("state", "done"),
		"request", pyjson.Obj("from", "2026-10-13", "to", "2026-10-16", "baseline", pyjson.Obj("repetitions", int64(1250))))
	b.refuses("a request may", "backtest_derive", asked)
	if len(l.switched) != before {
		t.Error("a twin refused is made")
	}
}

// Two runs side by side are read without their requests, their days in short, and the trades that changed most first.
func TestATwinIsReadAsAPart(t *testing.T) {
	b, _, _ := writing(t)
	b.research.Twins = besides{}
	asked := pyjson.Obj("run_id", twinned, "part", "twin")
	answer := b.answer("backtest_result", asked)
	said := string(pyjson.MustMarshal(answer, pyjson.Style{}))
	if answer.In("without").Get("run") != twinned || answer.In("with").Get("name") != "Crosses" || len(answer.List("twins")) != 2 || answer.Has("rows") {
		t.Error(said)
	}
	most := answer.Objects("changed_most")
	if len(most) != 20 || answer.Get("changed") != int64(31) {
		t.Fatal(said)
	}
	if points, _ := pyjson.Real(most[0].Get("points")); points != -25 {
		t.Errorf("first: %s", pyjson.MustMarshal(most[0], pyjson.Style{}))
	}
	if second, _ := pyjson.Real(most[1].In("without").Get("percent")); second != -20 {
		t.Errorf("then: %s", pyjson.MustMarshal(most[1], pyjson.Style{}))
	}
	b.research.Twins = besides{alone: true}
	if answer = b.answer("backtest_result", asked); answer.Text("note") == "" || len(answer.List("twins")) != 0 {
		t.Error(string(pyjson.MustMarshal(answer, pyjson.Style{})))
	}
}

// A trade and a run say the rule they were made with, and nothing of one that was not there.
func TestARuleOfItsOwnIsSaid(t *testing.T) {
	plain := pyjson.Obj("id", int64(1), "entry", pyjson.Obj("price", 5.0))
	if line := tradeLine(plain, false); line.Has("parts") || line.Has("limit") {
		t.Error("a trade without a rule names one")
	}
	ruled := pyjson.Obj("id", int64(1), "entry", pyjson.Obj("price", 5.0, "limit", pyjson.Obj("price", 5.1)), "parts", []any{pyjson.Obj("units", int64(2))})
	if line := tradeLine(ruled, false); len(line.List("parts")) != 1 || line.In("limit").Get("price") != 5.1 {
		t.Error("a trade does not say its parts or its limit")
	}
	if line := runLine(pyjson.Obj("id", "a", "assumed", []any{})); line.Has("own_rules") || line.Has("assumed") {
		t.Error("a run without a rule names one")
	}
	if line := runLine(pyjson.Obj("id", "a", "own_rules", []any{"limit"})); len(line.List("own_rules")) != 1 {
		t.Error("a run does not say its rule")
	}
}
