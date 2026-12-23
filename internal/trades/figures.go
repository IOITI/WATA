package trades

import (
	"cmp"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Closed is what the figures read of a closed trade. What was not recorded is 0, or nil where 0 would say something.
type Closed struct {
	Reason string   // as the position monitor or the trader wrote it
	Result float64  // in percent of the price paid
	Best   *float64 // the best result it was seen at
	Profit float64  // in euros
	Held   *float64 // in seconds
	Opened *Hour    // in the trading timezone
}

// Hour is an hour of the week, Monday being the first day.
type Hour struct{ Weekday, Hour int }

// Stats are the figures of some trades.
type Stats struct {
	Count, Won, Lost int
	WinRate          *float64 // in percent
	Profit           pynum.Number
	Average          *pynum.Number // of their results
	AverageBest      *float64      // of those whose best is known
}

// StatsOf gives the figures of these trades.
func StatsOf(trades []Closed) Stats {
	stats := Stats{Count: len(trades)}
	results, bests := make([]float64, len(trades)), make([]float64, 0, len(trades))
	var profit pynum.Accumulator
	moved, earned := false, false
	for i := range trades {
		trade := &trades[i]
		results[i] = trade.Result
		switch {
		case trade.Result > 0:
			stats.Won++
		case trade.Result < 0:
			stats.Lost++
		}
		moved = moved || trade.Result != 0
		profit.Add(trade.Profit)
		earned = earned || trade.Profit != 0
		if trade.Best != nil {
			bests = append(bests, *trade.Best)
		}
	}
	stats.Profit = figure(profit.Sum(), earned)
	if len(trades) > 0 {
		stats.WinRate = share(stats.Won, len(trades))
		stats.Average = new(figure(pynum.Mean(results), moved))
	}
	if len(bests) > 0 {
		stats.AverageBest = new(pynum.Round(pynum.Mean(bests), 2))
	}
	return stats
}

// figure is an amount or a result as the pages are given it. Python reads a result of nothing, or none, as the whole
// number 0: what is made of those alone is written 0, and anything else that comes to nothing 0.0.
func figure(x float64, made bool) pynum.Number {
	if !made {
		return pynum.Whole(0)
	}
	return pynum.Real(pynum.Round(x, 2))
}

// share is what some are of all of them, in percent.
func share(some, all int) *float64 { return new(pynum.Round(100*float64(some)/float64(all), 2)) }

// addTo writes the figures after what an object says already.
func (s *Stats) addTo(o *pyjson.Object) *pyjson.Object {
	return o.Set("trade_count", s.Count).Set("win_count", s.Won).Set("loss_count", s.Lost).
		Set("win_rate", pyjson.OrNull(s.WinRate)).Set("profit_loss", s.Profit).
		Set("average_percent", pyjson.OrNull(s.Average)).Set("average_best_percent", pyjson.OrNull(s.AverageBest))
}

// Group are the figures of the trades that have something in common.
type Group[K any] struct {
	Of K
	Stats
}

// By gives the figures of each group there is, in the groups' own order. key says which one the trade at a place is of,
// false for none.
func By[K cmp.Ordered](trades []Closed, key func(place int) (K, bool)) []Group[K] {
	found, groups := grouped(trades, key)
	slices.Sort(found)
	return figuresOf(found, groups)
}

// Among gives those of the groups asked for, in that order, the ones without a trade too.
func Among[K comparable](trades []Closed, order []K, key func(place int) (K, bool)) []Group[K] {
	_, groups := grouped(trades, key)
	return figuresOf(order, groups)
}

// grouped gives the groups in the order their first trades come, and the trades of each.
func grouped[K comparable](trades []Closed, key func(place int) (K, bool)) (found []K, groups map[K][]Closed) {
	groups = make(map[K][]Closed)
	for i, trade := range trades {
		group, is := key(i)
		if !is {
			continue
		}
		if _, known := groups[group]; !known {
			found = append(found, group)
		}
		groups[group] = append(groups[group], trade)
	}
	return found, groups
}

func figuresOf[K comparable](order []K, groups map[K][]Closed) []Group[K] {
	figures := make([]Group[K], len(order))
	for i, group := range order {
		figures[i] = Group[K]{group, StatsOf(groups[group])}
	}
	return figures
}

// Rows are groups as a page reads them, what each is of under name.
func Rows[K string | int](name string, groups []Group[K]) []*pyjson.Object {
	rows := make([]*pyjson.Object, len(groups))
	for i := range groups {
		rows[i] = groups[i].addTo(pyjson.Obj(name, groups[i].Of))
	}
	return rows
}

// ByHour gives the figures of the trades bought in each hour of the week that had some.
func ByHour(trades []Closed) []Group[Hour] {
	hours, groups := grouped(trades, func(i int) (Hour, bool) {
		if trades[i].Opened == nil {
			return Hour{}, false
		}
		return *trades[i].Opened, true
	})
	slices.SortFunc(hours, func(a, b Hour) int {
		return cmp.Or(cmp.Compare(a.Weekday, b.Weekday), cmp.Compare(a.Hour, b.Hour))
	})
	return figuresOf(hours, groups)
}

// HourRows are the hours of a week as a page reads them, for its heatmap.
func HourRows(groups []Group[Hour]) []*pyjson.Object {
	rows := make([]*pyjson.Object, len(groups))
	for i := range groups {
		rows[i] = groups[i].addTo(pyjson.Obj("weekday", groups[i].Of.Weekday, "hour", groups[i].Of.Hour))
	}
	return rows
}
