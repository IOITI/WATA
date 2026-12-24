// Package dayresults is what the backtests' trades made of each session of the index, window by window, and how those
// results are set side by side: ranked on a day, tabled by the kind of day, and judged on days they were not chosen on.
package dayresults

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// Tested is the status of a day a run traded.
const Tested = "tested"

// capWindow is the window the day's loss cap is measured in.
const capWindow = "day"

// MomentOf is a moment a run wrote, in seconds; one without a zone is in UTC. False when it cannot be read.
func MomentOf(value any) (float64, bool) {
	moment, _, err := pytime.Parse(strings.ReplaceAll(pytext.Str(value), "Z", "+00:00"))
	if err != nil {
		return 0, false
	}
	return pytime.Timestamp(moment.In(time.UTC)), true
}

// Span is a window of a session, from when to when.
type Span struct {
	Name       string
	Start, End float64
}

// Session is a session of the index whose results are looked for, in the day of a run that holds it.
type Session struct {
	Day     string
	RunDay  string
	Windows []Span
}

func filledAt(trade *pyjson.Object) (float64, bool) {
	return MomentOf(trade.In("entry").Get("filled_at"))
}

func result(trade *pyjson.Object) float64 {
	x, _ := pyjson.Real(trade.Get("performance_percent"))
	return x
}

func resultsOf(trades []*pyjson.Object) []float64 {
	found := make([]float64, len(trades))
	for i, trade := range trades {
		found[i] = result(trade)
	}
	return found
}

func wins(results []float64) int {
	n := 0
	for _, x := range results {
		if x > 0 {
			n++
		}
	}
	return n
}

// later is what the trades made that were bought minutes into the window or after.
func later(ordered []*pyjson.Object, start float64, minutes int) *pyjson.Object {
	var late []*pyjson.Object
	for _, trade := range ordered {
		if filled, _ := filledAt(trade); filled >= start+float64(minutes*60) {
			late = append(late, trade)
		}
	}
	results := resultsOf(late)
	return pyjson.Obj("percent", rules.Compounded(results), "trades", len(late), "wins", wins(results))
}

func round2(value any) any {
	if x, is := value.(float64); is {
		return pynum.Round(x, 2)
	}
	return value
}

// window is what the trades bought in one window made, in the order they were closed.
func window(bought []*pyjson.Object, span Span, after []int, most *float64) *pyjson.Object {
	ordered := slices.Clone(bought)
	closedAt := func(trade *pyjson.Object) string {
		if at := trade.In("exit").Get("filled_at"); pyjson.Truthy(at) {
			return pytext.Str(at)
		}
		return ""
	}
	slices.SortStableFunc(ordered, func(a, b *pyjson.Object) int { return cmp.Compare(closedAt(a), closedAt(b)) })
	results := resultsOf(ordered)
	held := make([]any, len(ordered))
	var lowest any
	gains := make([]float64, len(ordered))
	carried := false
	ids := make([]any, len(ordered))
	for i, trade := range ordered {
		held[i] = trade.Get("min_performance_percent")
		if x, is := pyjson.Real(held[i]); is {
			if least, _ := pyjson.Real(lowest); lowest == nil || x < least {
				lowest = held[i]
			}
		}
		gains[i], _ = pyjson.Real(trade.Get("profit_loss"))
		carried = carried || slices.Contains(trade.List("flags"), any("carried"))
		ids[i] = trade.Get("id")
	}
	var profit any = int64(0)
	if len(gains) > 0 {
		profit = pynum.Round(pynum.Sum(gains), 2)
	}
	found := pyjson.Obj("percent", rules.Compounded(results), "profit_loss", profit, "trades", len(ordered),
		"wins", wins(results), "drawdown", 0.0, "worst_within", round2(lowest), "carried", carried, "trade_ids", ids)
	if span.Name != capWindow {
		most = nil
	}
	addRisk(found, results, held, most)
	if len(after) > 0 {
		said := &pyjson.Object{}
		for _, minutes := range after {
			said.Set(pynum.General(float64(minutes), 6), later(ordered, span.Start, minutes))
		}
		found.Set("after", said)
	}
	return found
}

// Results are what a run's trades made of each session: {"sessions": {day: …}, "outside": trades bought in none}. days
// are the run's days, trades its trades; after are the minutes into a window from which its later trades are also
// counted alone; most is the day's loss cap, nil when not known.
func Results(days, trades []*pyjson.Object, sessions []Session, after []int, most *float64) *pyjson.Object {
	byDay := map[string]*pyjson.Object{}
	for _, day := range days {
		byDay[pytext.Str(day.Get("day"))] = day
	}
	type place struct {
		session string
		span    Span
		bought  []*pyjson.Object
	}
	found := &pyjson.Object{}
	var places []*place
	for _, session := range sessions {
		day, there := byDay[session.RunDay]
		if !there {
			continue
		}
		found.Set(session.Day, pyjson.Obj("status", day.Get("status"), "partial", pyjson.Truthy(day.Get("partial")),
			"windows", &pyjson.Object{}))
		for _, span := range session.Windows {
			places = append(places, &place{session: session.Day, span: span})
		}
	}
	outside := 0
	for _, trade := range trades {
		filled, is := filledAt(trade)
		if !is || trade.Get("performance_percent") == nil {
			continue
		}
		held := false
		for _, p := range places {
			if p.span.Start <= filled && filled < p.span.End {
				p.bought, held = append(p.bought, trade), true
			}
		}
		if !held {
			outside++
		}
	}
	for _, p := range places {
		entry := found.In(p.session)
		if entry.Get("status") == Tested {
			entry.In("windows").Set(p.span.Name, window(p.bought, p.span, after, most))
		}
	}
	return pyjson.Obj("sessions", found, "outside", outside)
}

// DayCap is the day's loss cap that a run's settings hold a day to, the default when they name none; nil when it cannot
// be read.
func DayCap(made *pyjson.Object) *float64 {
	if !made.Has("max_day_loss") {
		usual := settings.Default()
		return new(usual.MaxDayLoss.Float())
	}
	if most, is := pyjson.Real(made.Get("max_day_loss")); is {
		return &most
	}
	return nil
}

// addRisk adds what the trades of a window risked on their way, nothing for none: results in the order they closed,
// held the worst each reached while it was held.
func addRisk(found *pyjson.Object, results []float64, held []any, most *float64) {
	if len(results) == 0 {
		return
	}
	value, lowest, within, best := 1.0, 0.0, 0.0, 0
	for i, x := range results {
		if worst, is := pyjson.Real(held[i]); is {
			within = lesser(within, float64((float64(value*(1+worst/100))-1)*100))
		}
		value *= 1 + x/100
		lowest = lesser(lowest, float64((value-1)*100))
		if x > results[best] {
			best = i
		}
	}
	without := rules.Compounded(slices.Delete(slices.Clone(results), best, best+1))
	found.Set("lowest", pynum.Round(lowest, 2)).Set("lowest_within", pynum.Round(lesser(within, lowest), 2)).
		Set("drawdown", figures.WorstDrawdown(results)).Set("losing_streak", figures.LongestLosingStreak(results)).
		Set("best_trade", pynum.Round(results[best], 2)).Set("without_best", without).
		Set("one_trade", len(results) >= 2 && rules.Compounded(results) > 0 && without < 0)
	if most != nil {
		found.Set("to_cap", pynum.Round(lowest-*most, 2))
	}
}

// Finite is a number that is one, false for true and false.
func Finite(value any) (float64, bool) {
	x, is := pyjson.Number(value)
	return x, is && !math.IsNaN(x) && !math.IsInf(x, 0)
}

// lesser and greater are Python's min and max: of two that are equal, 0.0 and -0.0 say, the first.
func lesser(a, b float64) float64 {
	if b < a {
		return b
	}
	return a
}

func greater(a, b float64) float64 {
	if b > a {
		return b
	}
	return a
}

func smallest(values []float64) float64 { return fold(values, lesser) }

func largest(values []float64) float64 { return fold(values, greater) }

func fold(values []float64, two func(a, b float64) float64) float64 {
	found := values[0]
	for _, x := range values[1:] {
		found = two(found, x)
	}
	return found
}
