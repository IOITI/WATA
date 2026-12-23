// Package replay runs a script, or a signal rule, over recorded days as the TA engine runs it: one load of the Pine runner
// for each of the engine's days, from one restart to the next, on its bars from some days before. Nothing is sent. The
// backtests, the studies of a script and the replay command stand on it.
package replay

import (
	"context"
	"fmt"
	"strings"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pynum"
)

const secondsOfDay = 86_400

// Span is a stretch of time, in seconds since 1970.
type Span struct{ Start, End int64 }

// EngineDays are the days of the engine that cover a stretch of time, each from one restart to the next. The engine
// restarts at a minute of the day, in UTC.
func EngineDays(of Span, restart int) []Span {
	start := of.Start - pynum.ModInt(of.Start, secondsOfDay) + int64(restart)*60
	if start > of.Start {
		start -= secondsOfDay
	}
	var days []Span
	for ; start < of.End; start += secondsOfDay {
		days = append(days, Span{start, start + secondsOfDay})
	}
	return days
}

// Prices are where the ten-second bars of WATA's assets are read: a *history.Assets, or one that keeps what it read.
type Prices interface {
	Bars(ctx context.Context, provider, key string, start, end int64) (history.Recording, error)
}

// MostBars are those of a day that the runner is given at most. It held 590 MB at 49,107 bars of a script that reads the
// time of each (21 Oct 2026), in an admin of 1.5 GB shared with a backtest: bars of ten seconds with two days of history
// (25,920) pass, a range far below what the asset moves by does not.
const MostBars = 40_000

// rowsAtATime are the ten-second bars given to a builder before what it made is counted, so that a day of too many is
// refused before they are all made: R1 on prices in thousandths makes thousands of bars of each.
const rowsAtATime = 64

// TooLarge is a day of more bars than the runner is given.
type TooLarge struct{ Why string }

func (e *TooLarge) Error() string { return e.Why }

// tooLarge says what a range is on the asset, since its tick is the asset's own: R60 is 6 points of Capital.com's US100,
// and 0.06 of Dukascopy's.
func tooLarge(asset pine.Asset, chart pine.Bars, decimals int) error {
	label := chart.Label()
	if chart.Kind == pine.TimeBars {
		seconds, _ := pine.TimeframeSeconds(chart.Timeframe)
		label = fmt.Sprintf("%d s", seconds)
		if seconds%60 == 0 {
			label = fmt.Sprintf("%d min", seconds/60)
		}
	}
	why := fmt.Sprintf("This engine day has more than %s bars of %s on %s", pynum.GroupedInt(MostBars), label, asset)
	if chart.Kind == pine.TimeBars {
		return &TooLarge{why + ": longer bars, or fewer days of history"}
	}
	short := func(price float64) string {
		return strings.TrimSuffix(strings.TrimRight(pynum.Fixed(price, decimals), "0"), ".")
	}
	size, points := bars.Points(int64(chart.Ticks), decimals), "points"
	if size == 1 {
		points = "point"
	}
	return &TooLarge{fmt.Sprintf(
		"%s: a tick of this asset is %s, so %s is %s %s; one point is R%d here",
		why, short(bars.Tick(decimals)), label, short(size), points, pow10(decimals),
	)}
}

func pow10(n int) int64 {
	power := int64(1)
	for range n {
		power *= 10
	}
	return power
}

// Build makes the bars of a chart from what was recorded of its asset until end, or says that they are too many.
func Build(asset pine.Asset, side bars.Side, chart pine.Bars, recorded history.Recording, end int64) ([]bars.Candle, error) {
	decimals := recorded.Decimals()
	series, err := chart.Series(side, decimals)
	if err != nil {
		return nil, err
	}
	var made []bars.Candle
	for from := 0; from < recorded.Len(); from += rowsAtATime {
		made = series.Add(made, recorded.Slice(from, min(from+rowsAtATime, recorded.Len())), 0)
		if len(made) > MostBars {
			return nil, tooLarge(asset, chart, decimals)
		}
	}
	if made = series.Add(made, bars.Rows{}, end); len(made) > MostBars {
		return nil, tooLarge(asset, chart, decimals)
	}
	return made, nil
}
