package backtests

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

// Risk is what a day of trades risked on its way, beyond the result it ended at: in points of the turbo, compounded as the
// trader's rules of the day compound them.
type Risk struct {
	Trades       int
	Lowest       float64  // how low its result went as its trades closed, 0 when it never fell under
	LowestWithin float64  // the same with the worst point of each trade while it was held
	Drawdown     float64  // its deepest fall from its own highest as they closed: losses after gains, which Lowest hides
	LosingStreak int      // the most trades lost one after the other
	Best         float64  // its best trade
	WithoutBest  float64  // what it would have ended at without that one
	OneTrade     bool     // it is above 0 thanks to that one alone
	ToCap        *float64 // how far above the day's loss cap Lowest stood, nil when the cap is not known
}

// RiskOf reads what a day risked in its trades, as a run keeps them; nil for a day without a trade that closed. most is the
// day's loss cap, nil when it is not known.
func RiskOf(ofDay []*pyjson.Object, most *float64) *Risk {
	var closed []*pyjson.Object
	for _, trade := range ofDay {
		if trade.Get("performance_percent") != nil {
			closed = append(closed, trade)
		}
	}
	if len(closed) == 0 {
		return nil
	}
	slices.SortStableFunc(closed, func(a, b *pyjson.Object) int { return cmp.Compare(closedAt(a), closedAt(b)) })
	results := make([]float64, len(closed))
	value, lowest, within, best := 1.0, 0.0, 0.0, 0
	for i, trade := range closed {
		results[i], _ = pyjson.Real(trade.Get("performance_percent"))
		if worst, is := pyjson.Real(trade.Get("min_performance_percent")); is {
			within = min(within, float64((float64(value*(1+worst/100))-1)*100))
		}
		value *= 1 + results[i]/100
		lowest = min(lowest, float64((value-1)*100))
		if results[i] > results[best] {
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

func closedAt(trade *pyjson.Object) string {
	return pytext.Str(orElse(trade.In("exit").Get("filled_at"), ""))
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

// DayCap is the day's loss cap that settings hold a day to, the default when they name none; nil when it cannot be read.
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

// RiskByDay is what each day of some trades risked, in the order their first trades come. A day is that of its purchases.
func RiskByDay(trades []*pyjson.Object, most *float64) iter.Seq2[string, *Risk] {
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
			if risk := RiskOf(byDay[day], most); risk != nil && !yield(day, risk) {
				return
			}
		}
	}
}

// Risks are what the days of a finished run risked, under the loss cap it traded with.
func (r *Runs) Risks(id string) (iter.Seq2[string, *Risk], error) {
	trades, err := r.Trades(id)
	if err != nil {
		return nil, err
	}
	made, err := r.SettingsOf(id)
	if err != nil {
		return nil, err
	}
	return RiskByDay(trades, DayCap(made)), nil
}
