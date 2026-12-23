package modelled

import (
	"context"
	"math"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// rungs are the levels made up in each direction, the nearest to the index first: the trader looks at the twenty nearest.
	rungs = 40
	// The number of the first turbo of each direction, the others under it: the recorder's own are above 0.
	firstLong  = -1_000_000
	firstShort = -1_500_000
)

// Data gives a run days of made-up turbos, in the place of those the recorder kept.
type Data struct {
	calibration *Calibration
	index       Index
	zone        *time.Location
	spreads     [24]float64 // at each hour of the day
}

// NewData makes turbos up by a measure, from the bars index reads: the days and the hours are those of a zone.
//
// An asset index cannot read has no bars, and its days no turbos. An error of index is for what must stop the run.
func NewData(calibration *Calibration, index Index, zone *time.Location) *Data {
	d := &Data{calibration: calibration, index: index, zone: zone}
	for hour := range d.spreads {
		d.spreads[hour] = calibration.spreadAt(hour)
	}
	return d
}

// spreadAt is the spread of an hour, or that of the nearest one measured.
func (c *Calibration) spreadAt(hour int) float64 {
	spread, nearest := usualSpread, math.MaxInt
	for _, one := range c.Spreads {
		if away := max(one.Hour-hour, hour-one.Hour); away < nearest {
			spread, nearest = one.Euros, away
		}
	}
	return spread
}

// Day is a day of made-up turbos.
func (d *Data) Day(ctx context.Context, indice string, date pytime.Date, start, end int64) (*recorded.Day, error) {
	rows, err := d.index(ctx, d.calibration.Underlying.Provider, d.calibration.Underlying.Key, start, end)
	if err != nil {
		return nil, err
	}
	quoted, listened := d.quoted(rows, date, start, end)
	var turbos []*recorded.Series
	if len(quoted) > 0 {
		turbos = make([]*recorded.Series, 0, rungs*len(d.calibration.Rules))
		for i := range d.calibration.Rules {
			rule := &d.calibration.Rules[i]
			for number, level := range ladder(quoted[0].Close, rule.Direction, rule.Spacing) {
				turbos = append(turbos, d.madeUp(rule, number, level, quoted))
			}
		}
	}
	return recorded.NewDay(date, start, end, indice, turbos, listened), nil
}

// tick is ten seconds of the index, and the spread of the turbos in them.
type tick struct {
	at int64
	bars.OHLC
	spread float64
}

// quoted are those of a day that turbos are quoted in, and the moments they begin at. A bar that lacks a price is left out.
func (d *Data) quoted(rows bars.Rows, date pytime.Date, start, end int64) (ticks []tick, moments []int64) {
	midnight, _ := recorded.Bounds(date, d.zone)
	start, end = max(start, midnight+int64(d.calibration.FirstMinute)*60), min(end, midnight+int64(d.calibration.LastMinute)*60)
	prices := rows.Of(d.calibration.Underlying.Side)
	ticks, moments = make([]tick, 0, rows.Len()), make([]int64, 0, rows.Len())
	for i, at := range rows.Start {
		if bar := prices.At(i); at >= start && at < end && bar.Whole() {
			ticks = append(ticks, tick{at, bar, d.spreads[time.Unix(at, 0).In(d.zone).Hour()]})
			moments = append(moments, at)
		}
	}
	return ticks, moments
}

// ladder are the knock-out levels of a day in a direction: multiples of the spacing beyond the index, the nearest first.
func ladder(index float64, direction turbo.Direction, spacing float64) (levels [rungs]float64) {
	first, step := float64(math.Ceil(index/spacing)*spacing), spacing
	beyond := first > index
	if direction == turbo.Long {
		first, step = float64(math.Floor(index/spacing)*spacing), -spacing
		beyond = first < index
	}
	if !beyond {
		first += step
	}
	for i := range levels {
		levels[i] = pynum.Round(first+float64(float64(i)*step), 2)
	}
	return levels
}

// madeUp is a turbo with a knock-out level: its bid follows the index, and its last bar is the one the index crosses the
// level in.
func (d *Data) madeUp(rule *Rule, number int, level float64, index []tick) *recorded.Series {
	first, letter := firstShort, "S"
	if rule.Direction == turbo.Long {
		first, letter = firstLong, "L"
	}
	named := pynum.General(level, 6)
	symbol, description := "MODEL-"+letter+named, "Modelled turbo "+string(rule.Direction)+" "+named
	issuer, currency := "Model", "EUR"
	series := &recorded.Series{
		Turbo: recorded.Turbo{
			ID: int64(first - number), AssetType: "WarrantOpenEndKnockOut", Symbol: &symbol, Description: &description, Issuer: &issuer,
			Level: level, Direction: rule.Direction, Currency: &currency,
		},
		Bars: make([]recorded.Bar, 0, len(index)),
	}
	decimals := d.calibration.Decimals
	least := pynum.Pow(10, -float64(decimals))
	price := func(index float64) float64 { return max(least, pynum.Round(rule.price(index, level), decimals)) }
	for i := range index {
		one := &index[i]
		best, worst, crossed := one.Low, one.High, one.High >= level
		if rule.Direction == turbo.Long {
			best, worst, crossed = one.High, one.Low, one.Low <= level
		}
		bar := recorded.Bar{At: one.at, Open: price(one.Open), High: price(best)}
		if crossed {
			// Knocked out inside these ten seconds.
			bar.High, bar.Low, bar.Close = max(bar.Open, bar.High), least, least
			bar.AskOpen, bar.AskClose = math.NaN(), math.NaN()
			series.Bars = append(series.Bars, bar)
			break
		}
		bar.Low, bar.Close = price(worst), price(one.Close)
		bar.AskOpen, bar.AskClose = pynum.Round(bar.Open+one.spread, decimals), pynum.Round(bar.Close+one.spread, decimals)
		series.Bars = append(series.Bars, bar)
	}
	return series
}
