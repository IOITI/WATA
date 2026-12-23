package dayview

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/edge"
	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// Its best and worst on the way after an alert are read within these minutes.
	wayMinutes = 30
	// A day's swings: a move of this share of the open at least, the threshold raised until they are so many at most.
	swingPercent = 0.2
	swingsMost   = 20
	// A price older than this at a moment is no price there (as the edge and the regimes read one), in seconds.
	stale = 120
)

// What price did after an alert is read at these minutes (the edge measures 1 to 60).
var afterMinutes = []int{5, 15, 30, 60}

// Moved is what price did from an alert's bar close, in basis points: signed by the alert's direction when it is an
// entry (positive: the way it pointed), else price up positive.
type Moved struct {
	After       *pyjson.Object // by minutes
	Best, Worst any            // within half an hour
}

// MovedAt is what price did from a moment, in seconds; nil where the asset had no price then.
func MovedAt(series *recorded.Asset, moment float64, action string) *Moved {
	direction := turbo.Long
	if action == string(turbo.Short) {
		direction = turbo.Short
	}
	moves, priced := edge.After(series, moment, string(direction))
	if !priced {
		return nil
	}
	found := &Moved{After: &pyjson.Object{}}
	for i, minutes := range edge.Horizons {
		move := moves[i]
		if move == nil {
			continue
		}
		if slices.Contains(afterMinutes, minutes) {
			found.After.Set(strconv.Itoa(minutes), rounded(move.End, 1))
		}
		if minutes == wayMinutes {
			found.Best, found.Worst = rounded(move.Best, 1), rounded(move.Worst, 1)
		}
	}
	return found
}

// Raised is an alert of the hours shown.
type Raised struct {
	Title  string
	Action string // "" when its rule ignores it, or it is no signal
	Moves  *Moved
}

// ByTitle says of each alert's title how many were raised, what each becomes, and price after them: the mean move and
// the share that went its way (up, for one that is no entry) at each horizon, and the median best and worst.
func ByTitle(alerts []Raised) *pyjson.Object {
	var titles []string
	grouped := map[string][]Raised{}
	for _, alert := range alerts {
		if grouped[alert.Title] == nil {
			titles = append(titles, alert.Title)
		}
		grouped[alert.Title] = append(grouped[alert.Title], alert)
	}
	said := &pyjson.Object{}
	for _, title := range titles {
		group := grouped[title]
		action := group[0].Action
		signed := action == string(turbo.Long) || action == string(turbo.Short)
		share := "up"
		if signed {
			share = "its_way"
		}
		after := &pyjson.Object{}
		for _, minutes := range afterMinutes {
			key := strconv.Itoa(minutes)
			values := figures(group, func(m *Moved) any { return m.After.Get(key) })
			if len(values) == 0 {
				continue
			}
			up := 0
			for _, value := range values {
				if value > 0 {
					up++
				}
			}
			after.Set(key, pyjson.Obj("mean", rounded(pynum.FMean(values), 1), share, rounded(float64(up)/float64(len(values)), 2), "of", len(values)))
		}
		middle := func(of func(*Moved) any) any {
			if values := figures(group, of); len(values) > 0 {
				return rounded(pynum.Median(values), 1)
			}
			return nil
		}
		var becomes any
		if action != "" {
			becomes = action
		}
		said.Set(title, pyjson.Obj("count", len(group), "action", becomes, "signed", signed, "after_bp", after,
			"best_30m_median", middle(func(m *Moved) any { return m.Best }),
			"worst_30m_median", middle(func(m *Moved) any { return m.Worst })))
	}
	return said
}

func figures(group []Raised, of func(*Moved) any) []float64 {
	var values []float64
	for _, alert := range group {
		if alert.Moves != nil {
			if x, is := pyjson.Number(of(alert.Moves)); is {
				values = append(values, x)
			}
		}
	}
	return values
}

// from is the place of the first bar that begins at or after a moment, and past the first that begins after it.
func from(series *recorded.Asset, moment float64) int {
	return sort.Search(len(series.Times), func(i int) bool { return float64(series.Times[i]) >= moment })
}

func past(series *recorded.Asset, moment float64) int {
	return sort.Search(len(series.Times), func(i int) bool { return float64(series.Times[i]) > moment })
}

// inside are the closes of the bars over within a span, and when each began.
func inside(series *recorded.Asset, begin, end float64) (times []int64, closes []float64) {
	first, last := from(series, begin), past(series, end-recorded.Step)
	last = max(first, last)
	return series.Times[first:last], series.Closes[first:last]
}

// Prices are a window's open, high and low with their times, close, range and move, from the ten-second closes; nil
// when the asset had none in it.
func Prices(series *recorded.Asset, begin, end float64, zone *time.Location, decimals *int) *pyjson.Object {
	times, closes := inside(series, begin, end)
	if len(closes) == 0 {
		return nil
	}
	high, low := 0, 0
	for i, x := range closes {
		if x > closes[high] {
			high = i
		}
		if x < closes[low] {
			low = i
		}
	}
	at := func(place int) string { return Clock(float64((times[place]+recorded.Step)*1000), zone, false) }
	opened, closed := closes[0], closes[len(closes)-1]
	return pyjson.Obj(
		"open", Price(opened, decimals), "high", Price(closes[high], decimals), "high_at", at(high),
		"low", Price(closes[low], decimals), "low_at", at(low), "close", Price(closed, decimals),
		"range_percent", rounded((closes[high]-closes[low])/opened*100, 3), "move_percent", rounded((closed-opened)/opened*100, 3),
	)
}

// Levels are where price stood: the high and low from the engine day's start to the window's (the night, for the day's
// trading hours), the price at the US open and the high and low of its first hour.
func Levels(series *recorded.Asset, dayBegin, viewBegin, usOpen float64, zone *time.Location, decimals *int) *pyjson.Object {
	said := &pyjson.Object{}
	if _, before := inside(series, dayBegin, viewBegin); len(before) > 0 {
		said.Set("before_high", Price(slices.Max(before), decimals)).Set("before_low", Price(slices.Min(before), decimals))
	}
	// The bar holding the open, or the last before it when recent.
	if place := past(series, usOpen) - 1; place >= 0 && usOpen-float64(series.Times[place]) <= stale {
		said.Set("us_open", Price(series.Closes[place], decimals)).Set("us_open_at", Clock(usOpen*1000, zone, false))
	}
	if _, hour := inside(series, usOpen, usOpen+3600); len(hour) > 0 {
		said.Set("first_hour_high", Price(slices.Max(hour), decimals)).Set("first_hour_low", Price(slices.Min(hour), decimals))
	}
	return said
}

// Swings are the day's turns: each high and low that price left by a fifth of a percent of the window's open at least
// (more, until they are twenty at most), with its time and the move from the turn before, in percent.
func Swings(series *recorded.Asset, begin, end float64, zone *time.Location, decimals *int) []any {
	times, closes := inside(series, begin, end)
	said := []any{}
	if len(closes) < 2 {
		return said
	}
	share := swingPercent / 100
	var turns []turn
	for {
		turns = zigzag(closes, closes[0]*share)
		if len(turns) <= swingsMost || share > 0.5 {
			break
		}
		share *= 1.5
	}
	before := closes[0]
	for _, one := range turns {
		value := closes[one.place]
		said = append(said, pyjson.Obj("at", Clock(float64((times[one.place]+recorded.Step)*1000), zone, false), "kind", one.kind,
			"price", Price(value, decimals), "move_percent", rounded((value-before)/before*100, 3)))
		before = value
	}
	return said
}

type turn struct {
	place int
	kind  string
}

// zigzag are the turns of closes that price left by threshold at least.
func zigzag(closes []float64, threshold float64) []turn {
	var turns []turn
	trend, extreme := "", 0
	// Until price first leaves its range by the threshold, the lowest and highest since the start: the first turn.
	lowest, highest := 0, 0
	for place := 1; place < len(closes); place++ {
		value := closes[place]
		switch trend {
		case "":
			if value < closes[lowest] {
				lowest = place
			}
			if value > closes[highest] {
				highest = place
			}
			if value-closes[lowest] >= threshold {
				turns, trend, extreme = append(turns, turn{lowest, "low"}), "up", place
			} else if closes[highest]-value >= threshold {
				turns, trend, extreme = append(turns, turn{highest, "high"}), "down", place
			}
		case "up":
			if value >= closes[extreme] {
				extreme = place
			} else if closes[extreme]-value >= threshold {
				turns, trend, extreme = append(turns, turn{extreme, "high"}), "down", place
			}
		default:
			if value <= closes[extreme] {
				extreme = place
			} else if value-closes[extreme] >= threshold {
				turns, trend, extreme = append(turns, turn{extreme, "low"}), "up", place
			}
		}
	}
	switch trend {
	case "up":
		turns = append(turns, turn{extreme, "high"})
	case "down":
		turns = append(turns, turn{extreme, "low"})
	}
	return turns
}

// Trades are a run's trades of the day as the table marks them in its rows (#3 long in, #3 out -0.84%), and each in a
// line: its times, direction, the asset's price in and out, its result, best and worst, and why it ended.
func Trades(trades []*pyjson.Object, rows []Row) (byRow map[int][]string, lines []any) {
	byRow, lines = map[int][]string{}, []any{}
	for _, trade := range trades {
		entry, exit := trade.In("entry"), trade.In("exit")
		if entry == nil {
			entry = &pyjson.Object{}
		}
		if exit == nil {
			exit = &pyjson.Object{}
		}
		number, direction := trade.Get("id"), trade.Get("direction")
		result := trade.Get("performance_percent")
		out := "#" + pytext.Str(number) + " out"
		if x, is := Finite(result); is {
			out += " " + pynum.Signed(x, 2) + "%"
		}
		for _, mark := range []struct {
			moment any
			said   string
		}{{entry.Get("filled_at"), "#" + pytext.Str(number) + " " + pytext.Str(direction) + " in"}, {exit.Get("filled_at"), out}} {
			if at, is := Epoch(mark.moment); is {
				if place, in := rowOf(rows, at*1000); in {
					byRow[place] = append(byRow[place], mark.said)
				}
			}
		}
		lines = append(lines, pyjson.Obj(
			"id", number, "direction", direction, "in", entry.Get("filled_at"), "out", exit.Get("filled_at"),
			"asset_in", entry.Get("asset_price"), "asset_out", exit.Get("asset_price"), "result_percent", result,
			"best_percent", trade.Get("max_performance_percent"), "worst_percent", trade.Get("min_performance_percent"),
			"exit_reason", exit.Get("reason"), "signal_id", trade.Get("signal_id")))
	}
	return byRow, lines
}

// Epoch is the seconds of a moment written as text, one without a zone being of UTC.
func Epoch(value any) (float64, bool) {
	text, is := value.(string)
	if !is {
		return 0, false
	}
	moment, _, err := pytime.Parse(strings.ReplaceAll(text, "Z", "+00:00"))
	if err != nil {
		return 0, false
	}
	return pytime.Timestamp(moment), true
}
