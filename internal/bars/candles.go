package bars

import "slices"

// Candle is a bar of the chart a script runs on. Its moments are in milliseconds.
type Candle struct {
	OpenTime int64 // where the chart puts it
	OHLC
	Volume    int64 // the changes of the quote in it
	CloseTime int64 // when it became final
}

// Series makes the candles of one side of an instrument from its ten-second bars, each once it is final: a script gives
// in the engine and in a backtest what it gives on a chart.
type Series interface {
	// Add takes the ten-second bars that follow those already taken, and appends to made the candles they made final.
	// recordedUntil is the moment before which every ten seconds have been recorded, 0 when it is not known: a bucket
	// of time is over once its last ten seconds are, whether they held a quote or not. A range bar ends with a price.
	Add(made []Candle, rows Rows, recordedUntil int64) []Candle
}

// BucketEnd is when a bucket of so many seconds is over: with the last ten seconds that begin in it. One of 45 seconds
// holds 50 or 40 seconds of prices by turns.
func BucketEnd(start, seconds int64) int64 { return -floor(-(start + seconds), Seconds) }

// TimeBars makes bars of a length of time: the ten-second bars that begin in each bucket, the buckets counted from 1970,
// joined into one.
type TimeBars struct {
	seconds int64
	side    Side
	bucket  Candle // the one being filled, its OpenTime in seconds until it is final
	fills   bool
}

// NewTimeBars makes one for bars of so many seconds of a side.
func NewTimeBars(seconds int64, side Side) (*TimeBars, error) {
	if err := side.check(); err != nil {
		return nil, err
	}
	return &TimeBars{seconds: seconds, side: side}, nil
}

// Add makes a TimeBars a Series.
func (b *TimeBars) Add(made []Candle, rows Rows, recordedUntil int64) []Candle {
	prices := rows.Of(b.side)
	for i, at := range rows.Start {
		start := floor(at, b.seconds)
		if b.fills && b.bucket.OpenTime != start {
			// A later bucket began: the ten seconds come in their order.
			made = b.finish(made)
		}
		if !b.fills {
			b.bucket, b.fills = Candle{OpenTime: start, OHLC: prices.At(i), Volume: rows.Updates[i]}, true
			continue
		}
		b.bucket.join(prices.At(i))
		b.bucket.Volume += rows.Updates[i]
	}
	if b.fills && recordedUntil >= BucketEnd(b.bucket.OpenTime, b.seconds) {
		made = b.finish(made)
	}
	return made
}

// finish hands over the bucket, unless a price of its side was never there.
func (b *TimeBars) finish(made []Candle) []Candle {
	b.fills = false
	done := b.bucket
	if !done.whole() {
		return made
	}
	done.CloseTime = BucketEnd(done.OpenTime, b.seconds) * 1000
	done.OpenTime *= 1000
	return append(made, done)
}

// RangeBars makes range bars, each a second after the one before when several begin in the same ten seconds, and the
// changes of the quote of each ten seconds counted once, in the first bar running at their start.
type RangeBars struct {
	builder  *RangeBuilder
	side     Side
	decimals int
	// The ten-second bars whose changes are in no candle yet.
	starts, updates []int64
	// Where the candle made last was put, and when it ended.
	placed, ended int64
	any           bool
	built         []RangeBar
}

// NewRangeBars makes one for bars of so many ticks of a side, a tick being one unit of the last of the decimals its
// prices are quoted with.
func NewRangeBars(ticks int64, decimals int, side Side) (*RangeBars, error) {
	if err := side.check(); err != nil {
		return nil, err
	}
	builder, err := NewRangeBuilder(ticks)
	if err != nil {
		return nil, err
	}
	return &RangeBars{builder: builder, side: side, decimals: decimals}, nil
}

// Add makes a RangeBars a Series.
func (b *RangeBars) Add(made []Candle, rows Rows, _ int64) []Candle {
	prices, scale := rows.Of(b.side), scaleOf(b.decimals)
	for i, start := range rows.Start {
		bar := prices.At(i)
		if !bar.whole() {
			continue
		}
		b.starts = append(b.starts, start)
		b.updates = append(b.updates, rows.Updates[i])
		open, high, low, last := bar.inTicks(scale)
		b.built = b.builder.Add(b.built[:0], start, open, high, low, last)
		for _, one := range b.built {
			made = append(made, b.candle(one))
		}
	}
	return made
}

// candle gives a range bar its place on the chart and its volume.
func (b *RangeBars) candle(bar RangeBar) Candle {
	from := bar.Began
	if b.any {
		from = max(from, b.ended)
	}
	first, _ := slices.BinarySearch(b.starts, from)
	until, _ := slices.BinarySearch(b.starts, bar.Ended)
	var volume int64
	for i := first; i < until; i++ {
		volume += b.updates[i]
	}
	b.starts, b.updates = slices.Delete(b.starts, 0, until), slices.Delete(b.updates, 0, until)
	b.placed, b.ended, b.any = bar.place(b.placed, b.any), bar.Ended, true
	return Candle{OpenTime: b.placed * 1000, OHLC: bar.Prices(b.decimals), Volume: volume, CloseTime: bar.Ended * 1000}
}
