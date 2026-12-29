package barsizes

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/assumed"
	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/backtest/robustness"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// leastApart is how far apart, in seconds, two entries of two sizes may be and still be the same trade, unless two of their
// bars are longer.
const leastApart = 300

// Member is a run of a family, with what it left once it was done.
type Member struct {
	Run   *pyjson.Object // as the list has it
	Bars  pine.Bars
	Base  bool
	Count *pyjson.Object // what was counted of its bars as it was asked for, nil when nothing was
	// Of a run that is done.
	Done                  bool
	Days, Trades, Signals []*pyjson.Object
	Judged                *verdict.Judgement
}

// percents are what each day that it tested made.
func (m *Member) percents() map[string]float64 {
	found := map[string]float64{}
	for _, day := range m.Days {
		if day.Get("status") == dayresults.Tested {
			found[day.Text("day")] = number(day.Get("day_percent"))
		}
	}
	return found
}

func number(value any) float64 {
	x, _ := pyjson.Real(value)
	return x
}

func on(percents map[string]float64, days []string) []float64 {
	found := make([]float64, len(days))
	for i, day := range days {
		found[i] = percents[day]
	}
	return found
}

// row is a size beside the others: its run, its bars, the edge of its entries, its trades and what they cost it.
func (m *Member) row() *pyjson.Object {
	models := []assumed.Model{}
	if pyjson.Truthy(m.Count.Get("under_data")) {
		models = append(models, assumed.BarsUnderData)
	}
	var count any
	if m.Count != nil {
		count = m.Count
	}
	row := pyjson.Obj("label", m.Bars.Label(), "bars", m.Bars.Object(), "base", m.Base, "run", m.Run, "counted", count,
		"assumed", assumed.Objects(models...))
	if !m.Done {
		return row.Set("figures", nil)
	}
	tested, made, signals := 0, 0.0, 0
	for _, day := range m.Days {
		if day.Get("status") == dayresults.Tested {
			tested++
			made += number(day.Get("strategy_bars"))
		}
	}
	for _, signal := range m.Signals {
		if simulated.Enters(signal.Text("action")) && signal.Get("fate") != simulated.NotASignal {
			signals++
		}
	}
	aDay := func(count float64) any {
		if tested == 0 {
			return nil
		}
		return pynum.Round(count/float64(tested), 1)
	}
	headline := m.Run.In("headline")
	edge := verdict.HeadlineEdge(headline.In("edge"))
	var judged any
	if m.Judged != nil {
		judged = m.Judged.Object()
	}
	var each any
	if len(m.Trades) > 0 {
		each = pynum.Round(pynum.FMean(results(m.Trades)), 2)
	}
	return row.Set("figures", pyjson.Obj(
		"edge", pyjson.Obj("tone", edge.Tone, "minutes", edge.Minutes, "t", edge.T, "beaten", edge.Beaten),
		"days", tested, "bars_a_day", aDay(made), "signals_a_day", aDay(float64(signals)), "trades", len(m.Trades),
		"total_percent", headline.Get("total_percent"), "per_trade_percent", each, "worst_drawdown", headline.Get("worst_drawdown"),
		"random_beaten", headline.Get("beaten"), "costs", costs(m.Trades),
	)).Set("judged", judged)
}

func results(trades []*pyjson.Object) []float64 {
	found := make([]float64, len(trades))
	for i, trade := range trades {
		found[i] = number(trade.Get("performance_percent"))
	}
	return found
}

// costs are what the trades of a run paid for being made, in percent of what they bought: the spread as each was bought, what
// was paid over the ask its turbo was chosen on, the turbo's own moves meanwhile included, and the commissions.
func costs(trades []*pyjson.Object) any {
	spread, over, commission, bought := 0.0, 0.0, 0.0, 0.0
	for _, trade := range trades {
		entry, units := trade.In("entry"), number(trade.Get("units"))
		spread += (number(entry.Get("ask")) - number(entry.Get("bid"))) * units
		over += (number(entry.Get("price")) - number(entry.Get("selected_ask"))) * units
		commission += number(trade.Get("commission"))
		bought += number(entry.Get("price")) * units
	}
	if bought <= 0 {
		return nil
	}
	share := func(euros float64) float64 { return pynum.Round(euros*100/bought, 2) }
	return pyjson.Obj("spread_percent", share(spread), "over_ask_percent", share(over), "commission_percent", share(commission),
		"commission", pynum.Round(commission, 2))
}

// Compared sets the sizes of a family beside one another on the days that all of those done have tested. kinds are the types
// of those days, as the Market days have them. against is the size the trades of the others are set beside.
func Compared(members []*Member, against int, kinds *pyjson.Object) *pyjson.Object {
	var done []*Member
	for _, member := range members {
		if member.Done {
			done = append(done, member)
		}
	}
	if len(done) < 2 {
		return nil
	}
	percents := make([]map[string]float64, len(done))
	for i, member := range done {
		percents[i] = member.percents()
	}
	var days []string
	for day := range percents[0] {
		if !slices.ContainsFunc(percents[1:], func(of map[string]float64) bool { _, there := of[day]; return !there }) {
			days = append(days, day)
		}
	}
	slices.Sort(days)
	from, held := sweep.HeldOutFrom(days, sweep.HeldOut)
	cut := len(days)
	if held {
		cut, _ = slices.BinarySearch(days, from)
	}
	sizes := make([]*pyjson.Object, len(done))
	for i, member := range done {
		its := on(percents[i], days)
		var later any
		if held {
			later = rules.Compounded(its[cut:])
		}
		sizes[i] = pyjson.Obj("label", member.Bars.Label(), "total_percent", rules.Compounded(its),
			"earlier_percent", rules.Compounded(its[:cut]), "later_percent", later,
			"deflated_sharpe", robustness.DeflatedSharpe(its, len(done), nil).Object(), "same_trades", nil)
		if base := members[against]; base.Done && member != base {
			sizes[i].Set("same_trades", sameTrades(base, member))
		}
	}
	answer := pyjson.Obj("days", len(days), "first", nil, "last", nil, "held_out_from", nil, "held_out_days", len(days)-cut,
		"trials", len(done), "against", members[against].Bars.Label(), "sizes", sizes)
	if len(days) > 0 {
		answer.Set("first", days[0]).Set("last", days[len(days)-1])
	}
	if held {
		answer.Set("held_out_from", from)
	}
	answer.Set("choices", choices(done, sizes, held))
	return byKind(answer, done, percents, days, kinds)
}

// choices are, for the bars of each kind, the size that did best on the earlier days, whether it stands on high ground, and
// what it made on the later ones, which chose nothing. Ranges and lengths of time are never set beside one another: neither
// is a step from the other.
func choices(done []*Member, sizes []*pyjson.Object, held bool) []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, kind := range []string{pine.RangeBars, pine.TimeBars} {
		var values, cells []any
		var labels []string
		var later []float64
		for i, member := range done {
			if member.Bars.Kind != kind {
				continue
			}
			value := any(member.Bars.Ticks)
			if kind == pine.TimeBars {
				value, _ = pine.TimeframeSeconds(member.Bars.Timeframe)
			}
			values, labels = append(values, value), append(labels, member.Bars.Label())
			cell := pyjson.Obj("values", []any{value}, "tuning", pyjson.Obj("total_percent", sizes[i].Get("earlier_percent")))
			if held {
				cell.Set("held_out", pyjson.Obj("total_percent", sizes[i].Get("later_percent")))
			}
			cells, later = append(cells, cell), append(later, number(sizes[i].Get("later_percent")))
		}
		if len(values) < 2 {
			continue
		}
		plateau := verdict.PlateauOfGrid(pyjson.Obj("axes", []any{pyjson.Obj("kind", "bars", "name", kind, "values", values)}, "cells", cells))
		if plateau == nil {
			continue
		}
		said := pyjson.Obj("bars", kind, "of", len(values), "best", labels[plateau.Best], "best_earlier", plateau.BestTotal,
			"best_later", pyjson.OrNull(plateau.BestHeldOut), "later_place", nil, "neighbours_median", pyjson.OrNull(plateau.BestNeighboursMedian),
			"knife_edge", plateau.KnifeEdge, "robust", labels[plateau.Robust])
		if held {
			ahead := 0
			for _, one := range later {
				if one > later[plateau.Best] {
					ahead++
				}
			}
			said.Set("later_place", ahead+1)
		}
		found = append(found, said)
	}
	return found
}

// apart is how far apart, in seconds, two entries of two sizes may be: two of the longer bars, five minutes at least.
func apart(one, other pine.Bars) int {
	most := int64(leastApart)
	for _, size := range []pine.Bars{one, other} {
		if size.Kind == pine.TimeBars {
			seconds, _ := pine.TimeframeSeconds(size.Timeframe)
			most = max(most, 2*seconds)
		}
	}
	return int(most)
}

func entries(trades []*pyjson.Object) []paired.Entry {
	found := make([]paired.Entry, len(trades))
	for i, trade := range trades {
		at, _, _ := pytime.Parse(strings.ReplaceAll(trade.In("entry").Text("filled_at"), "Z", "+00:00"))
		found[i] = paired.Entry{At: at.In(time.UTC), Direction: trade.Text("direction")}
	}
	return found
}

// sameTrades says how far another size buys at the same moments as the base, and what the trades they share made beside those
// that only one of them has.
func sameTrades(base, other *Member) *pyjson.Object {
	seconds := apart(base.Bars, other.Bars)
	pairs, alone, others := paired.Entries(entries(base.Trades), entries(other.Trades), seconds)
	mean := func(of *Member, places []int) any {
		if len(places) == 0 {
			return nil
		}
		made := make([]float64, len(places))
		for i, place := range places {
			made[i] = number(of.Trades[place].Get("performance_percent"))
		}
		return pynum.Round(pynum.FMean(made), 2)
	}
	ones, theirs := make([]int, len(pairs)), make([]int, len(pairs))
	for i, pair := range pairs {
		ones[i], theirs[i] = pair.One, pair.Other
	}
	of := min(len(base.Trades), len(other.Trades))
	var share any
	if of > 0 {
		share = pynum.Round(float64(len(pairs))*100/float64(of), 0)
	}
	return pyjson.Obj("paired", len(pairs), "of", of, "share_percent", share, "within_seconds", seconds,
		"paired_mean", pyjson.Obj("against", mean(base, ones), "own", mean(other, theirs)),
		"alone", pyjson.Obj("against", len(alone), "against_mean", mean(base, alone), "own", len(others), "own_mean", mean(other, others)))
}

// byKind adds what each size made of each day, and by the shape and the size of the session: every cell with its count, and
// marked only when it stands apart by more than so many looks would by chance.
func byKind(answer *pyjson.Object, done []*Member, percents []map[string]float64, days []string, kinds *pyjson.Object) *pyjson.Object {
	typed := kinds.In("days")
	daily := make([]*pyjson.Object, len(days))
	labels := map[string]map[string]string{"shape": {}, "size": {}}
	for i, day := range days {
		values := make([]any, len(done))
		for k := range done {
			values[k] = percents[k][day]
		}
		kind := typed.In(day)
		daily[i] = pyjson.Obj("day", day, "shape", kind.Get("shape"), "size", kind.Get("size"), "values", values)
		for by, of := range labels {
			if label := kind.Text(by); label != "" {
				of[day] = label
			}
		}
	}
	rows := make([]dayresults.Row, len(done))
	for i, member := range done {
		label := member.Bars.Label()
		rows[i] = dayresults.Row{Configuration: label, Name: label}
		for _, day := range days {
			rows[i].Results = append(rows[i].Results, dayresults.DayValue{Day: day, Value: percents[i][day]})
		}
	}
	seed := cmp.Or(pytext.Str(done[0].Run.Get("id")), "sizes")
	return answer.Set("by_day", daily).
		Set("by_shape", dayresults.Matrix(rows, labels["shape"], daykind.Shapes, dayresults.Minimum, seed+":shape")).
		Set("by_size", dayresults.Matrix(rows, labels["size"], daykind.Sizes, dayresults.Minimum, seed+":size"))
}
