// Package regimes says what kind of day each day was, read from the asset a run's chart is of, in the rules' trading
// hours: the gap from the day before, the range, the realised volatility, how straight it went, how the half hour after
// the US open moved, its weekday and the US macro news it had. Then where a moment stands against the US open.
//
// A day is put in groups so that trades and signals can be split by the kind of day they were made on: an edge that lives
// on large days only, or only after the open, is a different strategy.
//
// A day's shape, its size and its gap are not worked out here. They are its session's type as the admin's Market days
// page gives it, handed to the run when it starts. Until v0.110.0 a run typed its days by rules of its own, which said
// another thing than the page of the same day. A run made without them has no shape and no size, and says so.
package regimes

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// The prices of every five minutes make the realised volatility: the root of the sum of their squared log returns.
	volatilityStep = 300 // seconds
	// Fewer bars than these in the trading hours, five minutes of them, give the day no figure.
	leastBars = 30
	// A move of the half hour after the US open is a rise, or a fall, beyond this.
	openMove = 0.2 // percent
)

// KindsFile is where the admin writes the session types of a run's days when it starts.
const KindsFile = "day_kinds.json"

// NoNews is the group of a day without any of the releases a day is known by.
const NoNews = "No news"

var (
	// KindLabels are the groups a day gets from its session's type.
	KindLabels = []string{"shape", "size", "gap"}
	// OpenLabels are those it gets from the half hour after the US open.
	OpenLabels = []string{"Open fell", "Open flat", "Open rose"}
	// MacroLabels are those it gets from its news. A day is known by the releases the calendar has held since 2024: the
	// others, from late 2026 only, would split the days of a run in two.
	MacroLabels = append(slices.Clone(market.DefaultKinds), NoNews)
)

// Hours are the rules' trading hours of a day, as moments.
type Hours struct{ Start, End int64 }

// HoursOf are those of a day, between two hours of a zone's clocks: 24, or more, is the day's end.
func HoursOf(day pytime.Date, zone *time.Location, start, end int) Hours {
	return Hours{day.Localize(start, 0, 0, zone).Unix(), day.Localize(min(end, 24), 0, 0, zone).Unix()}
}

// closes are the asset's in those hours; none when nothing of it was recorded.
func (h Hours) closes(asset *recorded.Asset) []float64 {
	if asset == nil {
		return nil
	}
	first := sort.Search(len(asset.Times), func(i int) bool { return asset.Times[i] >= h.Start })
	last := sort.Search(len(asset.Times), func(i int) bool { return asset.Times[i] > h.End-recorded.Step })
	return asset.Closes[first:max(first, last)]
}

// Close is the asset's last price in those hours; false when it had none.
func (h Hours) Close(asset *recorded.Asset) (float64, bool) {
	closes := h.closes(asset)
	if len(closes) == 0 {
		return 0, false
	}
	return closes[len(closes)-1], true
}

// Day is what a day was like. A figure there was too little to work out from is nil.
type Day struct {
	Weekday time.Weekday
	News    []string // the releases a day is known by, in the order of market.DefaultKinds
	Bars    int      // of the asset, in the trading hours

	Gap        *float64 // from the last price of the days before, in percent
	Range      *float64 // in percent of the first price
	Volatility *float64 // in percent
	Efficiency *float64 // the share of its range the move from open to close took: near 1 it went one way, near 0 back and forth
	OpenMove   *float64 // over the half hour after the US open, in percent

	// Kind is its session's type as the admin handed it to the run, nil when it did not.
	Kind *pyjson.Object
}

// Of is what a day was like in its trading hours, before being the last price of the days before, 0 when none is known.
// Without enough bars, there is only its weekday and its news to say.
func Of(asset *recorded.Asset, before float64, day pytime.Date, hours Hours, releases []market.Release) *Day {
	closes := hours.closes(asset)
	found := &Day{Weekday: day.Weekday(), Bars: len(closes)}
	for _, kind := range market.DefaultKinds {
		if slices.ContainsFunc(releases, func(release market.Release) bool { return release.Kind == kind }) {
			found.News = append(found.News, kind)
		}
	}
	if len(closes) < leastBars {
		return found
	}
	opened, closed, high, low := closes[0], closes[len(closes)-1], slices.Max(closes), slices.Min(closes)
	if before != 0 {
		found.Gap = rounded((opened-before)/before*100, 3)
	}
	found.Range = rounded((high-low)/opened*100, 3)
	found.Volatility = volatility(asset, hours)
	straight := 0.0
	if high > low {
		straight = math.Abs(closed-opened) / (high - low)
	}
	found.Efficiency = rounded(straight, 2)
	open := USOpen(day)
	if atOpen, after := price(asset, open), price(asset, open+1800); atOpen != 0 && after != 0 {
		found.OpenMove = rounded((after-atOpen)/atOpen*100, 3)
	}
	return found
}

func volatility(asset *recorded.Asset, hours Hours) *float64 {
	var squares pynum.Accumulator
	returns, before := 0, 0.0
	for at := hours.Start + volatilityStep; at <= hours.End; at += volatilityStep {
		now := price(asset, at)
		if before != 0 && now != 0 {
			change := pynum.Log(now / before)
			squares.Add(float64(change * change))
			returns++
		}
		before = now
	}
	if returns == 0 {
		return nil
	}
	return rounded(math.Sqrt(squares.Sum())*100, 3)
}

// price is the asset's at a moment, 0 when it was not quoted.
func price(asset *recorded.Asset, moment int64) float64 {
	place, quoted := asset.Recent(float64(moment))
	if !quoted {
		return 0
	}
	return asset.Closes[place]
}

func rounded(x float64, digits int) *float64 { return new(pynum.Round(x, digits)) }

// Labels are the groups the day is in, by what they are groups of; one there is none for is not there.
func (d *Day) Labels() map[string]string {
	labels := map[string]string{"news": NoNews}
	if len(d.News) > 0 {
		labels["news"] = d.News[0]
	}
	for _, name := range KindLabels {
		if label, is := d.Kind.Get(name).(string); is {
			labels[name] = label
		}
	}
	if d.OpenMove != nil {
		went := 1
		switch move := *d.OpenMove; {
		case move < -openMove:
			went = 0
		case move > openMove:
			went = 2
		}
		labels["us_open"] = OpenLabels[went]
	}
	return labels
}

// Figures are the day's, without its session's type nor its groups.
func (d *Day) Figures() *pyjson.Object {
	return pyjson.Obj(
		"weekday", d.Weekday.String(), "news", d.News, "bars", d.Bars, "gap_percent", pyjson.OrNull(d.Gap),
		"range_percent", pyjson.OrNull(d.Range), "volatility_percent", pyjson.OrNull(d.Volatility),
		"efficiency", pyjson.OrNull(d.Efficiency), "us_open_move_percent", pyjson.OrNull(d.OpenMove),
	)
}

// Object is the day as days.json has it.
func (d *Day) Object() *pyjson.Object {
	groups, labels := d.Labels(), &pyjson.Object{}
	for _, name := range append(slices.Clone(KindLabels), "us_open", "news") {
		labels.Set(name, nil)
		if label, there := groups[name]; there {
			labels.Set(name, label)
		}
	}
	return d.Figures().Set("kind", d.Kind).Set("labels", labels)
}
