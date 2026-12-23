package modelled

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// A recorded turbo with fewer bars beside the index says nothing of its price. Nor does one whose index barely moved
	// (its standard deviation, in points), nor a bid this close to nothing.
	leastBars   = 60
	leastSpread = 5.0
	leastBid    = 0.05
	// The model is judged on so many of the bars of each turbo, or up to twice as many.
	judgedBars = 200
)

// Turbos are the days of an index's turbos, as the price recorder kept them.
type Turbos interface {
	Day(ctx context.Context, indice string, date pytime.Date, start, end int64) (*recorded.Day, error)
}

// Index reads the ten-second bars of an asset that begin from a moment until another.
type Index func(ctx context.Context, provider, key string, start, end int64) (bars.Rows, error)

// Asked says what to measure: the turbos of an index, over some days, against an asset.
type Asked struct {
	First, Last pytime.Date
	Indice      string
	Underlying  Underlying
	Zone        *time.Location // of the days, and of the hours
}

// Calibrate measures the recorded turbos. The days without any are passed over.
func Calibrate(ctx context.Context, turbos Turbos, index Index, asked Asked) (*Calibration, error) {
	measure := NewMeasure(asked.Zone)
	for date := asked.First; !date.After(asked.Last); date = date.Add(1) {
		start, end := recorded.Bounds(date, asked.Zone)
		day, err := turbos.Day(ctx, asked.Indice, date, start, end)
		if err != nil {
			return nil, err
		}
		if day.Empty() {
			continue
		}
		rows, err := index(ctx, asked.Underlying.Provider, asked.Underlying.Key, start, end)
		if err != nil {
			return nil, err
		}
		measure.Add(day, recorded.NewAsset(rows, asked.Underlying.Side))
	}
	c, err := measure.Calibration()
	if err != nil {
		return nil, err
	}
	c.MadeAt, c.Indice, c.Underlying = time.Now().UTC().Format(pytime.Zulu), asked.Indice, asked.Underlying
	return c, nil
}

// Measure is what the recorded days say, taken one at a time.
type Measure struct {
	zone          *time.Location
	directions    [len(turbo.Directions)]measured
	spreads       [24]counted    // of the bars of each hour of the day
	firsts, lasts []float64      // the minutes each day's turbos were quoted from and until
	decimals      []float64      // of each turbo's prices
	issuers       []string       // each once, as they came
	turbosOf      map[string]int // how many each had
	days          []string
}

// measured is what they say of the turbos of a direction.
type measured struct {
	factors, offsets []float64 // of each turbo that could be measured
	spacings         []float64 // of each day's levels
	bars             int
	judged           []point
}

// point is a recorded bid, with the index's price of the same ten seconds and the turbo's knock-out level.
type point struct{ index, knockOut, bid float64 }

// NewMeasure is one of no day yet. The hours are those of a zone.
func NewMeasure(zone *time.Location) *Measure {
	return &Measure{zone: zone, turbosOf: map[string]int{}}
}

// Add takes a recorded day, and what the index closed at in its ten seconds.
func (m *Measure) Add(day *recorded.Day, index *recorded.Asset) {
	if day.Empty() || len(index.Times) == 0 {
		return
	}
	fitted, begins, ends := false, int64(math.MaxInt64), int64(math.MinInt64)
	for i, direction := range turbo.Directions {
		of, turbos := &m.directions[i], day.Of(direction)
		if points, known := spacing(turbos); known {
			of.spacings = append(of.spacings, points)
		}
		for _, series := range turbos {
			if of.add(series, index) {
				fitted = true
			}
			m.countSpreads(series)
			m.decimals = append(m.decimals, float64(series.Decimals()))
			issuer := "Unknown"
			if named := series.Turbo.Issuer; named != nil && *named != "" {
				issuer = *named
			}
			if m.turbosOf[issuer]++; m.turbosOf[issuer] == 1 {
				m.issuers = append(m.issuers, issuer)
			}
			if count := len(series.Bars); count > 0 {
				begins, ends = min(begins, series.Bars[0].At), max(ends, series.Bars[count-1].At+recorded.Step)
			}
		}
	}
	if begins < ends {
		m.firsts = append(m.firsts, float64(m.minute(begins)))
		m.lasts = append(m.lasts, float64(m.minute(ends-1)+1))
	}
	if fitted {
		m.days = append(m.days, day.Date.String())
	}
}

// countSpreads counts those of a turbo's bars, each in its hour.
func (m *Measure) countSpreads(series *recorded.Series) {
	for i := range series.Bars {
		bar := &series.Bars[i]
		if !(bar.AskClose >= bar.Close) { // without an ask neither
			continue
		}
		hour := time.Unix(bar.At, 0).In(m.zone).Hour()
		if m.spreads[hour] == nil {
			m.spreads[hour] = counted{}
		}
		m.spreads[hour][pynum.Round(bar.AskClose-bar.Close, 6)]++
	}
}

// minute is that of the day a moment falls in.
func (m *Measure) minute(moment int64) int {
	local := time.Unix(moment, 0).In(m.zone)
	return local.Hour()*60 + local.Minute()
}

// spacing is how many points lie between two of a day's knock-out levels, in the middle.
func spacing(turbos []*recorded.Series) (points float64, known bool) {
	levels := make([]float64, len(turbos))
	for i, series := range turbos {
		levels[i] = series.Turbo.Level
	}
	slices.Sort(levels)
	levels = slices.Compact(levels)
	if len(levels) < 2 {
		return 0, false
	}
	gaps := make([]float64, len(levels)-1)
	for i := range gaps {
		gaps[i] = levels[i+1] - levels[i]
	}
	return pynum.Median(gaps), true
}

// add measures a turbo, when its bars say enough of its price.
func (m *measured) add(series *recorded.Series, index *recorded.Asset) bool {
	levels, bids := pairs(series, index)
	factor, nothing, known := fit(series.Turbo.Direction, levels, bids)
	if !known {
		return false
	}
	m.factors, m.offsets = append(m.factors, factor), append(m.offsets, nothing-series.Turbo.Level)
	m.bars += len(bids)
	for i := 0; i < len(bids); i += max(1, len(bids)/judgedBars) {
		m.judged = append(m.judged, point{levels[i], series.Turbo.Level, bids[i]})
	}
	return true
}

// pairs are the bids of a turbo, and the index's price of the same ten seconds.
func pairs(series *recorded.Series, index *recorded.Asset) (levels, bids []float64) {
	at := 0
	for i := range series.Bars {
		bar := &series.Bars[i]
		for at < len(index.Times) && index.Times[at] < bar.At {
			at++
		}
		if at < len(index.Times) && index.Times[at] == bar.At && bar.Close >= leastBid {
			levels, bids = append(levels, index.Closes[at]), append(bids, bar.Close)
		}
	}
	return levels, bids
}

// fit is what a turbo gains with a point of the index, and the level its price would be nothing at, by the line that goes
// the nearest to its bids. It is not known when they say too little, nor when they go against its direction.
func fit(direction turbo.Direction, levels, bids []float64) (factor, nothing float64, known bool) {
	if len(levels) < leastBars {
		return 0, 0, false
	}
	count := float64(len(levels))
	level, bid := pynum.Sum(levels)/count, pynum.Sum(bids)/count
	var squares, products pynum.Accumulator
	for i := range levels {
		away := levels[i] - level
		squares.Add(pynum.Pow(away, 2))
		products.Add(float64(away * (bids[i] - bid)))
	}
	if math.Sqrt(squares.Sum()/count) < leastSpread {
		return 0, 0, false
	}
	slope := products.Sum() / squares.Sum()
	atZero := bid - float64(slope*level)
	if direction == turbo.Long {
		return slope, -atZero / slope, slope > 0
	}
	return -slope, atZero / -slope, slope < 0
}

// Calibration is what the days come to, or why they come to nothing: a direction none of whose turbos could be measured.
// When it was made, for which index and against what is for whoever asked to say.
func (m *Measure) Calibration() (*Calibration, error) {
	c := &Calibration{Zone: m.zone.String(), Days: slices.Sorted(slices.Values(m.days)), FewDays: len(m.days) < fewDays}
	for i, direction := range turbo.Directions {
		of := &m.directions[i]
		if len(of.factors) == 0 || len(of.spacings) == 0 {
			return nil, fmt.Errorf("No recorded %s turbo could be measured against the index on those days", direction)
		}
		c.Rules = append(c.Rules, of.rule(direction))
	}
	for hour, spreads := range m.spreads {
		if len(spreads) > 0 {
			c.Spreads = append(c.Spreads, Spread{hour, pynum.Round(spreads.median(), 4)})
		}
	}
	// There was a turbo, so none of these is empty.
	c.FirstMinute, c.LastMinute = int(pynum.Median(m.firsts)), int(pynum.Median(m.lasts))
	c.Decimals = int(pynum.Median(m.decimals))
	issuer := m.issuers[0]
	for _, other := range m.issuers {
		if m.turbosOf[other] > m.turbosOf[issuer] {
			issuer = other
		}
	}
	c.Issuer = &issuer
	return c, nil
}

// rule is how the turbos of a direction are priced, and how far their bids were from it.
func (m *measured) rule(direction turbo.Direction) Rule {
	r := Rule{
		Direction: direction, Factor: pynum.Median(m.factors), Offset: pynum.Median(m.offsets), Spacing: pynum.Median(m.spacings),
		Turbos: len(m.factors), Bars: m.bars,
	}
	var bids, unexplained, moves pynum.Accumulator
	euros, percent := make([]float64, len(m.judged)), make([]float64, len(m.judged))
	for i, one := range m.judged {
		away := one.bid - r.price(one.index, one.knockOut)
		euros[i] = math.Abs(away)
		percent[i] = math.Abs(away) / one.bid * 100
		unexplained.Add(pynum.Pow(away, 2))
		bids.Add(one.bid)
	}
	mean := bids.Sum() / float64(len(m.judged))
	for _, one := range m.judged {
		moves.Add(pynum.Pow(one.bid-mean, 2))
	}
	if total := moves.Sum(); total > 0 {
		r.R2 = new(pynum.Round(1-unexplained.Sum()/total, 4))
	}
	r.ErrorEUR, r.ErrorPercent = new(pynum.Round(pynum.Median(euros), 4)), new(pynum.Round(pynum.Median(percent), 2))
	r.Factor, r.Offset, r.Spacing = pynum.Round(r.Factor, 8), pynum.Round(r.Offset, 2), pynum.Round(r.Spacing, 2)
	return r
}

// counted is how many times each spread was seen: weeks of bars have millions of them, and a few cents of each.
type counted map[float64]int

func (c counted) median() float64 {
	spreads, count := slices.Sorted(maps.Keys(c)), 0
	for _, times := range c {
		count += times
	}
	// at is the spread at a place, had they all been put in order.
	at := func(place int) float64 {
		i := 0
		for ; place >= c[spreads[i]]; i++ {
			place -= c[spreads[i]]
		}
		return spreads[i]
	}
	return (at((count-1)/2) + at(count/2)) / 2
}
