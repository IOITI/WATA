package bars

import "errors"

// pauseSeconds is how long the data may stop before the price in between is no longer known.
const pauseSeconds = 60

// RangeBar is a bar that ends when the price leaves its range, whatever time that takes. Its prices are whole numbers of
// ticks, so that a complete one is its range exactly.
type RangeBar struct {
	Open, High, Low, Close int64
	// Began is the start of the ten seconds its first price fell in, and Ended the end of those of its last: as fine as
	// what was recorded allows.
	Began, Ended int64
	// Complete says that it reached its range. One cut by a pause did not, nor did the one still growing.
	Complete bool
	// AfterPause says that the data had stopped just before it.
	AfterPause bool
}

// RangeBuilder makes range bars from ten-second bars, one at a time.
//
// A bar grows with the price and is complete when the price leaves its range: it closes at its high or at its low, one
// range from the other end, and the next opens where it closed. A move of several ranges gives several bars. What
// happened inside ten seconds is not recorded, so the usual order is assumed: the low before the high when they rose,
// the high first when they fell. After a pause in the data (a night, a hole in what was recorded) the bar in progress
// ends as it is, and none is made up for the jump.
type RangeBuilder struct {
	ticks   int64
	growing RangeBar
	grows   bool  // whether there is one: from the first price on
	last    int64 // the start of the ten-second bar taken last
}

// NewRangeBuilder makes one for bars of so many ticks.
func NewRangeBuilder(ticks int64) (*RangeBuilder, error) {
	if ticks < 1 {
		return nil, errors.New("A range is one tick at least")
	}
	return &RangeBuilder{ticks: ticks}, nil
}

// Add takes the ten-second bar that follows, its prices in ticks, and appends to ended the range bars it ended, oldest
// first.
func (b *RangeBuilder) Add(ended []RangeBar, start, open, high, low, last int64) []RangeBar {
	paused := b.grows && start-b.last > pauseSeconds
	if paused {
		ended = append(ended, b.growing)
		b.grows = false
	}
	b.last = start

	prices := [...]int64{open, high, low, last}
	if last >= open {
		prices = [...]int64{open, low, high, last}
	}
	for _, price := range prices {
		if !b.grows {
			b.open(start, price)
			b.growing.AfterPause = paused
			continue
		}
		b.growing.Ended = start + Seconds
		for price > b.growing.Low+b.ticks {
			b.growing.High = b.growing.Low + b.ticks
			ended = b.complete(ended, start, b.growing.High)
		}
		for price < b.growing.High-b.ticks {
			b.growing.Low = b.growing.High - b.ticks
			ended = b.complete(ended, start, b.growing.Low)
		}
		b.growing.High = max(b.growing.High, price)
		b.growing.Low = min(b.growing.Low, price)
		b.growing.Close = price
	}
	return ended
}

// open begins a bar.
func (b *RangeBuilder) open(start, price int64) {
	b.growing = RangeBar{Open: price, High: price, Low: price, Close: price, Began: start, Ended: start + Seconds}
	b.grows = true
}

// complete ends the bar that reached its range at a price, and opens the next one there.
func (b *RangeBuilder) complete(ended []RangeBar, start, price int64) []RangeBar {
	b.growing.Close, b.growing.Complete = price, true
	ended = append(ended, b.growing)
	b.open(start, price)
	return ended
}

// Growing is the bar in progress as it stands, if there is one.
func (b *RangeBuilder) Growing() (RangeBar, bool) { return b.growing, b.grows }
