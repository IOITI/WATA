// Package dayrisk says what a day of trades risked on its way, beyond the result it ended at: in points of the turbo,
// compounded as the trader's rules of the day compound them. The days of a run have it, and so do its results on a session
// of the Market days.
package dayrisk

import (
	"cmp"
	"iter"
	"slices"

	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rules"
)

// Risk is what some trades risked together, one after the other.
type Risk struct {
	Trades       int
	Lowest       float64  // how low their result went as they closed, 0 when it never fell under
	LowestWithin float64  // the same with the worst point of each trade while it was held
	Drawdown     float64  // its deepest fall from its own highest as they closed: losses after gains, which Lowest hides
	LosingStreak int      // the most trades lost one after the other
	Best         float64  // the best of them
	WithoutBest  float64  // what they would have ended at without that one
	OneTrade     bool     // they are above 0 thanks to that one alone
	ToCap        *float64 // how far above the day's loss cap Lowest stood, nil when the cap is not known
}

// Of is what trades risked: their results in the order they closed, and the worst each reached while it was held, a number
// or nothing. It is nil without a trade. most is the day's loss cap, nil when it is not known.
func Of(results []float64, held []any, most *float64) *Risk {
	if len(results) == 0 {
		return nil
	}
	value, lowest, within, best := 1.0, 0.0, 0.0, 0
	for i, result := range results {
		if worst, is := pyjson.Real(held[i]); is {
			if reached := (float64(value*(1+worst/100)) - 1) * 100; reached < within {
				within = reached
			}
		}
		value = float64(value * (1 + result/100)) // rounded there, as Python rounds it
		if closed := (value - 1) * 100; closed < lowest {
			lowest = closed
		}
		if result > results[best] {
			best = i
		}
	}
	without := rules.Compounded(slices.Delete(slices.Clone(results), best, best+1))
	risk := &Risk{
		Trades: len(results), Lowest: pynum.Round(lowest, 2), LowestWithin: pynum.Round(min(within, lowest), 2),
		Drawdown: figures.WorstDrawdown(results), LosingStreak: figures.LongestLosingStreak(results),
		Best: pynum.Round(results[best], 2), WithoutBest: without,
		OneTrade: len(results) >= 2 && rules.Compounded(results) > 0 && without < 0,
	}
	if most != nil {
		risk.ToCap = new(pynum.Round(lowest-*most, 2))
	}
	return risk
}

// OfTrades is what the trades of a day risked, as a run keeps them; nil when none of them closed.
func OfTrades(trades []*pyjson.Object, most *float64) *Risk {
	var closed []*pyjson.Object
	for _, trade := range trades {
		if trade.Get("performance_percent") != nil {
			closed = append(closed, trade)
		}
	}
	slices.SortStableFunc(closed, func(a, b *pyjson.Object) int { return cmp.Compare(closedAt(a), closedAt(b)) })
	results, held := make([]float64, len(closed)), make([]any, len(closed))
	for i, trade := range closed {
		results[i], _ = pyjson.Real(trade.Get("performance_percent"))
		held[i] = trade.Get("min_performance_percent")
	}
	return Of(results, held, most)
}

func closedAt(trade *pyjson.Object) string {
	if at := trade.In("exit").Get("filled_at"); pyjson.Truthy(at) {
		return pytext.Str(at)
	}
	return ""
}

// ByDay is what each day of some trades risked, in the order their first trades come. A day is that of its purchases.
func ByDay(trades []*pyjson.Object, most *float64) iter.Seq2[string, *Risk] {
	var days []string
	byDay := map[string][]*pyjson.Object{}
	for _, trade := range trades {
		if !pyjson.Truthy(trade.Get("day")) {
			continue
		}
		day := pytext.Str(trade.Get("day"))
		if byDay[day] == nil {
			days = append(days, day)
		}
		byDay[day] = append(byDay[day], trade)
	}
	return func(yield func(string, *Risk) bool) {
		for _, day := range days {
			if risk := OfTrades(byDay[day], most); risk != nil && !yield(day, risk) {
				return
			}
		}
	}
}

// Object is all of it.
func (r *Risk) Object() *pyjson.Object {
	said := pyjson.Obj(
		"lowest", r.Lowest, "lowest_within", r.LowestWithin, "drawdown", r.Drawdown, "losing_streak", r.LosingStreak,
		"best_trade", r.Best, "without_best", r.WithoutBest, "one_trade", r.OneTrade,
	)
	if r.ToCap != nil {
		said.Set("to_cap", *r.ToCap)
	}
	return said
}

// Short is what it has to say, for an answer held small: what a trade reached while it was held, and the fall, only when
// they are below Lowest; a streak only of losses; the best trade only beside another; and what one trade made only when it
// did.
func (r *Risk) Short() *pyjson.Object {
	said := pyjson.Obj("lowest", r.Lowest)
	if r.LowestWithin < r.Lowest {
		said.Set("lowest_within", r.LowestWithin)
	}
	if r.Drawdown < r.Lowest {
		said.Set("drawdown", r.Drawdown)
	}
	if r.LosingStreak > 0 {
		said.Set("losing_streak", r.LosingStreak)
	}
	if r.Trades >= 2 {
		said.Set("best_trade", r.Best).Set("without_best", r.WithoutBest)
	}
	if r.OneTrade {
		said.Set("one_trade", true)
	}
	if r.ToCap != nil {
		said.Set("to_cap", *r.ToCap)
	}
	return said
}

// Cap is the day's loss cap that settings hold a day to, the default when they name none; nil when it cannot be read.
func Cap(made *pyjson.Object) *float64 {
	if !made.Has("max_day_loss") {
		usual := settings.Default()
		return new(usual.MaxDayLoss.Float())
	}
	if most, is := pyjson.Real(made.Get("max_day_loss")); is {
		return &most
	}
	return nil
}
