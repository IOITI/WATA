package trades

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// holdings are how long trades are said to be held: under so many seconds, the shortest first.
var holdings = []struct {
	under float64
	label string
}{
	{5 * 60, "Under 5 min"},
	{15 * 60, "5 to 15 min"},
	{60 * 60, "15 min to 1 h"},
	{4 * 60 * 60, "1 to 4 h"},
	{math.Inf(1), "Over 4 h"},
}

// HoldingTimes are what HoldingTime answers, the shortest first.
func HoldingTimes() []string {
	labels := make([]string, len(holdings))
	for i, one := range holdings {
		labels[i] = one.label
	}
	return labels
}

// HoldingTime says how long a trade was held; false when that is not known, or less than nothing.
func HoldingTime(seconds *float64) (label string, known bool) {
	if seconds == nil || *seconds < 0 {
		return "", false
	}
	for _, one := range holdings {
		if *seconds < one.under {
			return one.label, true
		}
	}
	return holdings[len(holdings)-1].label, true
}

// GivenBack is how much of the best level seen during the trades was lost by their close, over those whose best is known.
type GivenBack struct {
	Average               *float64 // in points, from the best to the close
	TurnedNegative        int      // in profit at some point, closed at a loss
	TurnedNegativePercent *float64
}

// GivenBackOf says it of these trades.
func GivenBackOf(trades []Closed) GivenBack {
	var given GivenBack
	lost := make([]float64, 0, len(trades))
	for i := range trades {
		trade := &trades[i]
		if trade.Best == nil {
			continue
		}
		lost = append(lost, *trade.Best-trade.Result)
		if *trade.Best > 0 && trade.Result < 0 {
			given.TurnedNegative++
		}
	}
	if len(lost) > 0 {
		given.Average = new(pynum.Round(pynum.Mean(lost), 2))
		given.TurnedNegativePercent = share(given.TurnedNegative, len(lost))
	}
	return given
}

func (g *GivenBack) addTo(o *pyjson.Object) *pyjson.Object {
	return o.Set("average_given_back", pyjson.OrNull(g.Average)).Set("turned_negative_count", g.TurnedNegative).
		Set("turned_negative_percent", pyjson.OrNull(g.TurnedNegativePercent))
}

// Object is how a page reads it.
func (g *GivenBack) Object() *pyjson.Object { return g.addTo(&pyjson.Object{}) }

// Exits say how trades ended.
type Exits struct {
	Stats     Stats
	GivenBack GivenBack
	ByReason  []Group[string] // the most common first
	ByHour    []Group[int]    // of the day they were bought
	ByHolding []Group[string] // each of HoldingTimes
}

// ExitsOf says how these trades ended.
func ExitsOf(trades []Closed) Exits {
	reasons, groups := grouped(trades, func(i int) (string, bool) { return ExitGroup(trades[i].Reason), true })
	byReason := figuresOf(reasons, groups)
	slices.SortStableFunc(byReason, func(a, b Group[string]) int { return cmp.Compare(b.Count, a.Count) })
	return Exits{
		Stats: StatsOf(trades), GivenBack: GivenBackOf(trades), ByReason: byReason,
		ByHour: By(trades, func(i int) (int, bool) {
			if trades[i].Opened == nil {
				return 0, false
			}
			return trades[i].Opened.Hour, true
		}),
		ByHolding: Among(trades, HoldingTimes(), func(i int) (string, bool) { return HoldingTime(trades[i].Held) }),
	}
}

// Object is how the Exits page reads them.
func (e *Exits) Object() *pyjson.Object {
	return pyjson.Obj(
		"summary", e.GivenBack.addTo(e.Stats.addTo(&pyjson.Object{})), "by_reason", Rows("reason", e.ByReason),
		"by_hour", Rows("hour", e.ByHour), "by_holding_time", Rows("bucket", e.ByHolding),
	)
}
