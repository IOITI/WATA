// Package twins makes a finished run again with one rule of its own put on or taken off, and sets the two side by side: the
// same signals with and without it. The rules are those that only a backtest has: exits in two parts, entries with a limit.
package twins

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/IOITI/wata/internal/admin/assumed"
	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/backtest/edge"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules/entrylimit"
)

// asGood is how close two results in percent are to be the same, the cent on both sides.
const asGood = 0.01

// Side is one of the two runs, with what it left.
type Side struct {
	Run                   *pyjson.Object // as the list has it
	Version               string         // of WATA, as it was made
	Settings              *pyjson.Object
	Days, Trades, Signals []*pyjson.Object
	Moves                 []*pyjson.Object // the asset's after each entry signal
}

// Twins are a run and its twin: With has the rule on, or, of a harsher twin, pays its limits.
type Twins struct {
	Rule          backtests.OwnRule
	As            string // what the twin changed of its run
	With, Without *Side
	// Motivating are the days the idea of their experiment came from.
	Motivating []string
	Seed       int64
}

func real(value any) float64 {
	x, _ := pyjson.Real(value)
	return x
}

func rounded(x float64, digits int) float64 { return pynum.Round(x, digits) }

// limitedOut says of a signal that bought nothing that its limit was not reached.
func limitedOut(signal *pyjson.Object) bool { return signal.Get("rule") == entrylimit.NotReached }

// besides leaves the rows of some days out.
func besides(rows []*pyjson.Object, days []string) []*pyjson.Object {
	return slices.DeleteFunc(slices.Clone(rows), func(row *pyjson.Object) bool { return slices.Contains(days, row.Text("day")) })
}

func (s *Side) besides(days []string) *Side {
	return &Side{Run: s.Run, Settings: s.Settings, Days: besides(s.Days, days), Trades: besides(s.Trades, days),
		Signals: besides(s.Signals, days), Moves: besides(s.Moves, days)}
}

// tested are the days that a run tested, each with its result.
func (s *Side) tested() []any {
	found := []any{}
	for _, day := range s.Days {
		if day.Get("status") == dayresults.Tested {
			found = append(found, []any{day.Text("day"), real(day.Get("day_percent"))})
		}
	}
	return found
}

// Object is the two side by side, on all their days and, when some of them gave the idea, on the others alone.
func (t *Twins) Object() *pyjson.Object {
	signals := t.paired()
	side := func(of *Side) *pyjson.Object {
		headline := of.Run.In("headline")
		return pyjson.Obj("run", of.Run, "total_percent", headline.Get("total_percent"), "profit_loss", headline.Get("profit_loss"),
			"worst_drawdown", headline.Get("worst_drawdown"), "trades", headline.Get("trades"), "random_beaten", headline.Get("beaten"),
			"repetitions", headline.Get("repetitions"))
	}
	models := []assumed.Model{}
	if t.With.Settings.Has("limit_reference") || t.Without.Settings.Has("limit_reference") {
		models = append(models, assumed.LimitFill)
	}
	said := pyjson.Obj("rule", string(t.Rule), "as", t.As, "with", side(t.With), "without", side(t.Without),
		"other_rule", t.otherRule(), "assumed", assumed.Objects(models...), "notes", t.notes(signals))
	for key, value := range t.figures(signals).All() {
		said.Set(key, value)
	}
	said.Set("list", t.days(signals)).Set("rows", rows(signals))
	inside := slices.DeleteFunc(slices.Clone(t.Motivating), func(day string) bool {
		return !slices.ContainsFunc(t.With.tested(), func(one any) bool { return one.([]any)[0] == day })
	})
	var others any
	if len(inside) > 0 {
		without := *t
		without.With, without.Without = t.With.besides(inside), t.Without.besides(inside)
		others = without.figures(without.paired()).Set("left_out", inside)
	}
	return said.Set("without_motivating", others)
}

// paired are their trades by signal. Only the limit that was switched leaves an entry out by itself: one that both runs have
// misses in one alone because of what came before.
func (t *Twins) paired() *paired.Signals {
	return paired.BySignal(paired.Side{Signals: t.With.Signals, Trades: t.With.Trades},
		paired.Side{Signals: t.Without.Signals, Trades: t.Without.Trades},
		func(signal *pyjson.Object) bool {
			return t.Rule == backtests.Limit && t.As != backtests.Harsher && limitedOut(signal)
		})
}

// otherRule is the other rule when both runs have it on: it stays as it was, and the two together are not judged.
func (t *Twins) otherRule() any {
	for _, rule := range backtests.OwnRules {
		if name := rule.Settings()[0]; rule != t.Rule && t.With.Settings.Has(name) && t.Without.Settings.Has(name) {
			return string(rule)
		}
	}
	return nil
}

// figures are what the rule changed: trade by trade until the days part, day by day, and, for a limit, what the entries it
// left out were worth before any exit.
func (t *Twins) figures(signals *paired.Signals) *pyjson.Object {
	days := paired.Against(t.With.tested(), t.Without.tested(), t.Seed).Object("with", "without")
	days.Set("parted", len(signals.Parted))
	trades := pyjson.Obj("both", together(signals.Both))
	var moved any
	if t.Rule == backtests.TwoParts {
		sold := slices.DeleteFunc(slices.Clone(signals.Both), func(one paired.Bought) bool { return !one.One.Has("parts") })
		var helped, cost []paired.Bought
		for _, one := range sold {
			switch points, _ := one.Difference(); {
			case points > asGood:
				helped = append(helped, one)
			case points < -asGood:
				cost = append(cost, one)
			}
		}
		trades.Set("in_two_parts", together(sold)).Set("helped", together(helped)).Set("cost", together(cost))
	} else {
		var left []*pyjson.Object
		for _, one := range signals.Left {
			left = append(left, or(one.Other, one.One))
		}
		trades.Set("left_out", alone(left)).Set("price", t.prices(signals.Both))
		if t.As != backtests.Harsher {
			moved = t.edge()
		}
	}
	var after, others []*pyjson.Object
	for _, one := range signals.After {
		if one.One != nil {
			after = append(after, one.One)
		}
		if one.Other != nil {
			others = append(others, one.Other)
		}
	}
	trades.Set("after", pyjson.Obj("with", alone(after), "without", alone(others)))
	return pyjson.Obj("trades", trades, "edge", moved, "days", days)
}

func or(one, other *pyjson.Object) *pyjson.Object {
	if one != nil {
		return one
	}
	return other
}

// together are trades that both runs made: what the rule changed of them, in points of the turbo on average and in euros in
// all, each on its own account.
func together(both []paired.Bought) *pyjson.Object {
	points, euros := make([]float64, len(both)), 0.0
	for i, one := range both {
		by, in := one.Difference()
		points[i], euros = by, euros+in
	}
	var each any
	if len(points) > 0 {
		each = rounded(pynum.FMean(points), 2)
	}
	return pyjson.Obj("trades", len(both), "points", each, "euros", rounded(euros, 2))
}

// alone are trades that one of the runs made: what each made on average, and all of them.
func alone(trades []*pyjson.Object) *pyjson.Object {
	percents, euros, won, lost := make([]float64, len(trades)), 0.0, 0, 0
	for i, trade := range trades {
		percents[i] = real(trade.Get("performance_percent"))
		euros += real(trade.Get("profit_loss"))
		if percents[i] > 0 {
			won++
		} else if percents[i] < 0 {
			lost++
		}
	}
	var each any
	if len(percents) > 0 {
		each = rounded(pynum.FMean(percents), 2)
	}
	return pyjson.Obj("trades", len(trades), "percent", each, "euros", rounded(euros, 2), "won", won, "lost", lost)
}

// prices is how much less, in percent, the trades of both runs were bought at with the limit, on average.
func (t *Twins) prices(both []paired.Bought) any {
	var less []float64
	for _, one := range both {
		with, without := real(one.One.In("entry").Get("price")), real(one.Other.In("entry").Get("price"))
		if one.One.In("turbo").Get("instrument_id") == one.Other.In("turbo").Get("instrument_id") && without > 0 {
			less = append(less, (without-with)/without*100)
		}
	}
	if len(less) == 0 {
		return nil
	}
	return pyjson.Obj("trades", len(less), "less_percent", rounded(pynum.FMean(less), 3))
}

// edge is how the asset moved after the entries that the limit left out, beside those it kept: what they were worth, whatever
// the exits made of them.
func (t *Twins) edge() any {
	fates := map[any]string{}
	for _, signal := range t.With.Signals {
		switch {
		case limitedOut(signal):
			fates[signal.Get("id")] = "left_out"
		case signal.Get("fate") == simulated.Executed && simulated.Enters(signal.Text("action")):
			fates[signal.Get("id")] = "kept"
		}
	}
	if len(t.With.Moves) == 0 {
		return nil
	}
	horizons := make([]*pyjson.Object, len(edge.Horizons))
	for i, minutes := range edge.Horizons {
		moves := map[string][]float64{}
		for _, one := range t.With.Moves {
			if moved, known := pyjson.Real(one.In("move_bp").Get(strconv.Itoa(minutes))); known {
				fate := fates[one.Get("id")]
				moves[fate] = append(moves[fate], moved)
			}
		}
		horizons[i] = pyjson.Obj("minutes", minutes, "kept", moved(moves["kept"]), "left_out", moved(moves["left_out"]))
	}
	return pyjson.Obj("horizons", horizons, "least", dayresults.Minimum)
}

func moved(moves []float64) *pyjson.Object {
	if len(moves) == 0 {
		return pyjson.Obj("signals", 0, "mean_bp", nil, "hit_rate", nil)
	}
	right := 0
	for _, one := range moves {
		if one > 0 {
			right++
		}
	}
	return pyjson.Obj("signals", len(moves), "mean_bp", rounded(pynum.FMean(moves), 2),
		"hit_rate", rounded(float64(right)/float64(len(moves))*100, 1))
}

// days are those of both runs, each with its result in the two and where it parted.
func (t *Twins) days(signals *paired.Signals) []*pyjson.Object {
	others := map[any]float64{}
	for _, one := range t.Without.tested() {
		day := one.([]any)
		others[day[0]] = day[1].(float64)
	}
	found := []*pyjson.Object{}
	for _, one := range t.With.tested() {
		day := one.([]any)
		without, both := others[day[0]]
		if !both {
			continue
		}
		with := day[1].(float64)
		found = append(found, pyjson.Obj("day", day[0], "with", with, "without", without, "difference", rounded(with-without, 2),
			"parted_at", pyjson.TextOrNull(signals.Parted[day[0].(string)])))
	}
	return found
}

// rows are the trades one beside the other, in the order of their signals.
func rows(signals *paired.Signals) []*pyjson.Object {
	found := []*pyjson.Object{}
	add := func(group string, all []paired.Bought) {
		for _, one := range all {
			row := pyjson.Obj("group", group, "day", one.Signal.Get("day"), "at", one.Signal.Get("arrived_at"), "action", one.Signal.Get("action"),
				"with", traded(one.One), "without", traded(one.Other), "points", nil, "euros", nil)
			if one.One != nil && one.Other != nil {
				points, euros := one.Difference()
				row.Set("points", rounded(points, 2)).Set("euros", rounded(euros, 2))
			}
			found = append(found, row)
		}
	}
	add("both", signals.Both)
	add("left_out", signals.Left)
	add("after", signals.After)
	slices.SortStableFunc(found, func(a, b *pyjson.Object) int { return cmp.Compare(a.Text("at"), b.Text("at")) })
	return found
}

func traded(trade *pyjson.Object) any {
	if trade == nil {
		return nil
	}
	return pyjson.Obj("trade", trade.Get("id"), "price", trade.In("entry").Get("price"), "units", trade.Get("units"),
		"percent", trade.Get("performance_percent"), "euros", trade.Get("profit_loss"), "exit", trade.In("exit").Get("group"),
		"in_two_parts", trade.Has("parts"))
}
