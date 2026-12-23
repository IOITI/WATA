package bars

import (
	"errors"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pynum"
)

// RangeColumns are the names of what a chart is given of a range bar: its place on the axis, its prices, when it really
// began and ended, whether it reached its range, whether it is the first after a pause, the index at its end (under a
// turbo) and its volume.
var RangeColumns = []string{
	"t", "open", "high", "low", "close", "began", "ended", "complete", "after_pause", "index", "volume",
}

// The most that one request of the admin is answered.
const (
	// MostBars is what one chart is given: a full day at ten seconds is 8,640.
	MostBars = 12_000
	// MostDays is the longest period of bars of time.
	MostDays = 366
	// MostGapDays is the longest period whose gaps are worked out, from a row per ten seconds.
	MostGapDays = 31
	// MostRangeDays is the longest period of range bars, and MostRangeRows the ten-second bars read to make them: a
	// month recorded around the clock is 270,000.
	MostRangeDays = 31
	MostRangeRows = 300_000
	// MostAvailabilityDays is the longest period whose availability is worked out, from every bar of it, and MostRuns the
	// runs read: an instrument quoted without a break is one a day.
	MostAvailabilityDays = 7
	MostRuns             = 50_000
)

// ErrTooManyBars says that a period makes more range bars than were asked for at most.
var ErrTooManyBars = errors.New("the period makes more range bars than one chart is given")

// ChartBar is a range bar with its place on a chart: when it began, made later where needed so that no two share a
// moment, since several can begin in the same ten seconds. It is a place on an axis, not a moment to show.
type ChartBar struct {
	Time int64
	RangeBar
}

// Prices are a range bar's in the instrument's own unit.
func (b RangeBar) Prices(decimals int) OHLC {
	scale := scaleOf(decimals)
	in := func(ticks int64) float64 { return pynum.Round(float64(ticks)/scale, decimals) }
	return OHLC{in(b.Open), in(b.High), in(b.Low), in(b.Close)}
}

// place is where a chart puts a range bar, given where it put the one before, if there is one.
func (b RangeBar) place(before int64, any bool) int64 {
	if !any {
		return b.Began
	}
	return max(b.Began, before+1)
}

// inTicks are the prices of a ten-second bar as whole numbers of ticks.
func (p OHLC) inTicks(scale float64) (open, high, low, last int64) {
	return pynum.RoundInt(p.Open * scale), pynum.RoundInt(p.High * scale), pynum.RoundInt(p.Low * scale),
		pynum.RoundInt(p.Close * scale)
}

// Ranges are the range bars that ten-second bars make, given their starts and the prices of one side, all of them there.
// The last is the one still growing. More than limit are refused.
func Ranges(starts []int64, prices Prices, ticks int64, decimals, limit int) ([]ChartBar, error) {
	builder, err := NewRangeBuilder(ticks)
	if err != nil {
		return nil, err
	}
	var bars []ChartBar
	var placed int64
	keep := func(bar RangeBar) error {
		if len(bars) >= limit {
			return ErrTooManyBars
		}
		placed = bar.place(placed, len(bars) > 0)
		bars = append(bars, ChartBar{placed, bar})
		return nil
	}
	scale := scaleOf(decimals)
	var built []RangeBar
	for i, start := range starts {
		open, high, low, last := prices.At(i).inTicks(scale)
		built = builder.Add(built[:0], start, open, high, low, last)
		for _, bar := range built {
			if err := keep(bar); err != nil {
				return nil, err
			}
		}
	}
	if bar, grows := builder.Growing(); grows {
		if err := keep(bar); err != nil {
			return nil, err
		}
	}
	return bars, nil
}

// Volumes are the changes of the quote in each range bar, what stands for its volume: each ten seconds counted once, in
// the first bar running at their start. Several bars can end in the same ten seconds: the first takes them.
func Volumes(bars []ChartBar, starts, updates []int64) []int64 {
	volumes := make([]int64, len(bars))
	running := 0
	for i, start := range starts {
		for running < len(bars) && bars[running].Ended <= start {
			running++
		}
		if running < len(bars) && bars[running].Began <= start {
			volumes[running] += updates[i]
		}
	}
	return volumes
}

// SampleAt is, for each moment, the last value at or before it: Missing before the first.
func SampleAt(starts []int64, values []float64, moments []int64) []float64 {
	sampled := make([]float64, len(moments))
	for i, moment := range moments {
		sampled[i] = Missing()
		if after, _ := slices.BinarySearch(starts, moment+1); after > 0 {
			sampled[i] = values[after-1]
		}
	}
	return sampled
}

// AutoRange is a range, in ticks, that makes a period readable: about a twenty-fifth of what the price covered from its
// lowest to its highest, as 1, 2 or 5 times a power of ten, the nearest in proportion (1,200 is nearer 1,000 than 2,000).
func AutoRange(low, high int64) int64 {
	const share = 25
	target := max(float64(high-low)/share, 1)
	magnitude := math.Pow10(int(math.Floor(pynum.Log10(target))))
	best, nearest := 0.0, math.Inf(1)
	for _, factor := range [...]float64{1, 2, 5, 10} {
		size := factor * magnitude
		if away := math.Abs(pynum.Log(target / size)); away < nearest {
			best, nearest = size, away
		}
	}
	return int64(best)
}
