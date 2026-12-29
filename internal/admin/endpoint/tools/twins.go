package tools

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
)

// Twins sets a run beside the same one with and without a rule of its own.
type Twins interface {
	Beside(id, twin string) (*pyjson.Object, error)
	Around(id string) (*pyjson.Object, error)
}

// The rows of two runs side by side that Claude is given, those the rule changed most.
const changedRows = 20

// twinned makes a run again with a rule put on or taken off: a trial, but for its limits paid at their price, which chooses
// nothing.
func (r *Research) twinned(a *pyjson.Object, rule backtests.OwnRule, runs Backtests, by backtests.By, cost int64,
	counted func(string) (*pyjson.Object, error),
) (any, error) {
	if err := r.checkRoom(cost); err != nil {
		return nil, err
	}
	made, err := runs.Switched(a.Text("run_id"), rule, a.In("changes"), by)
	if err != nil {
		return nil, err
	}
	return r.started(made, by.Experiment, backtests.SwitchedTries(made), by.LockBox, counted, backtests.SwitchedNote(made))
}

// twinOf is a twin beside the run it was made from, or a run beside its newest twin that is done, with the others named.
func (r *Research) twinOf(id string) (any, error) {
	if r.Twins == nil {
		return nil, errNoBacktests
	}
	around, err := r.Twins.Around(id)
	if err != nil {
		return nil, err
	}
	twins := []any{}
	for _, one := range around.Objects("twins") {
		switched := one.In("switched")
		twins = append(twins, pyjson.Obj("id", one.Get("id"), "rule", switched.Get("rule"), "as", switched.Get("as"),
			"values", switched.Get("values"), "state", one.In("status").Get("state")))
	}
	beside, err := r.Twins.Beside(id, "")
	if err != nil {
		return nil, err
	}
	if beside == nil {
		return compacted(pyjson.Obj("twins", twins,
			"note", "No finished twin yet: backtest_derive kind two_parts or limit makes the run again with the rule, or without it")), nil
	}
	return compacted(besideSaid(beside).Set("twins", twins)), nil
}

// besideSaid is what Claude reads of two runs side by side: the figures of the page, the days in short, and the trades that
// the rule changed most.
func besideSaid(beside *pyjson.Object) *pyjson.Object {
	said := beside.Clone()
	for _, side := range []string{"with", "without"} {
		one := beside.In(side).Clone()
		said.Set(side, one.Set("run", one.In("run").Get("id")).Set("name", beside.In(side).In("run").Get("name")))
	}
	days := []any{}
	for _, day := range beside.Objects("list") {
		days = append(days, []any{day.Get("day"), day.Get("with"), day.Get("without"), day.Get("parted_at")})
	}
	said.Delete("list")
	said.Set("day_columns", []any{"day", "with", "without", "parted_at"}).Set("by_day", days)
	changed := slices.DeleteFunc(beside.Objects("rows"), func(row *pyjson.Object) bool {
		return row.Get("group") == "after" || row.Get("group") == "both" && size(row) == 0
	})
	slices.SortStableFunc(changed, func(a, b *pyjson.Object) int { return cmp.Compare(size(b), size(a)) })
	said.Delete("rows")
	return said.Set("changed_most", changed[:min(changedRows, len(changed))]).Set("changed", len(changed))
}

// size is how much a rule changed a signal's trade: of one that it left out, what the trade made.
func size(row *pyjson.Object) float64 {
	points, is := pyjson.Real(row.Get("points"))
	if !is {
		made := row.In("without")
		if made == nil {
			made = row.In("with")
		}
		points, _ = pyjson.Real(made.Get("percent"))
	}
	return math.Abs(points)
}
