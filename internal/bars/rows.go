package bars

import (
	"fmt"
	"slices"

	"github.com/IOITI/wata/internal/pytext"
)

// Side is which of the two prices of an instrument is read: what it is bid, or asked.
type Side string

const (
	BidSide Side = "bid"
	AskSide Side = "ask"
)

// check refuses what is neither.
func (s Side) check() error {
	if s != BidSide && s != AskSide {
		return fmt.Errorf("Unknown side %s", pytext.Repr(string(s)))
	}
	return nil
}

// Rows are the ten-second bars of one instrument, oldest first, in columns: a backtest reads hundreds of thousands of
// them. Its zero value holds none, and Add fills it.
type Rows struct {
	Start    []int64
	Bid, Ask Prices
	Updates  []int64
}

// Prices are those of one side, in columns. One that is not there is Missing.
type Prices struct{ Open, High, Low, Close []float64 }

// Of are the prices of a side.
func (r Rows) Of(side Side) Prices {
	if side == AskSide {
		return r.Ask
	}
	return r.Bid
}

// Len is how many bars there are.
func (r Rows) Len() int { return len(r.Start) }

// Add puts one bar after the others.
func (r *Rows) Add(start int64, bid, ask OHLC, updates int64) {
	r.Start = append(r.Start, start)
	r.Bid.add(bid)
	r.Ask.add(ask)
	r.Updates = append(r.Updates, updates)
}

// Append puts more after them.
func (r *Rows) Append(more Rows) {
	r.Start = append(r.Start, more.Start...)
	r.Bid.append(more.Bid)
	r.Ask.append(more.Ask)
	r.Updates = append(r.Updates, more.Updates...)
}

// Grow makes room for so many more.
func (r *Rows) Grow(more int) {
	r.Start = slices.Grow(r.Start, more)
	for _, side := range []*Prices{&r.Bid, &r.Ask} {
		for _, column := range side.columns() {
			*column = slices.Grow(*column, more)
		}
	}
	r.Updates = slices.Grow(r.Updates, more)
}

// Slice are those from one place to another. They share their columns with r.
func (r Rows) Slice(from, to int) Rows {
	return Rows{Start: r.Start[from:to:to], Bid: r.Bid.slice(from, to), Ask: r.Ask.slice(from, to), Updates: r.Updates[from:to:to]}
}

// From is the place of the first that begins at a moment or after it.
func (r Rows) From(moment int64) int {
	place, _ := slices.BinarySearch(r.Start, moment)
	return place
}

// Between are those that begin from one moment to another, that one left out.
func (r Rows) Between(first, last int64) Rows {
	from := r.From(first)
	return r.Slice(from, max(from, r.From(last)))
}

// At are the prices of the bar at a place.
func (p Prices) At(i int) OHLC { return OHLC{p.Open[i], p.High[i], p.Low[i], p.Close[i]} }

func (p *Prices) columns() [4]*[]float64 { return [4]*[]float64{&p.Open, &p.High, &p.Low, &p.Close} }

func (p *Prices) add(bar OHLC) {
	p.Open = append(p.Open, bar.Open)
	p.High = append(p.High, bar.High)
	p.Low = append(p.Low, bar.Low)
	p.Close = append(p.Close, bar.Close)
}

func (p *Prices) append(more Prices) {
	p.Open = append(p.Open, more.Open...)
	p.High = append(p.High, more.High...)
	p.Low = append(p.Low, more.Low...)
	p.Close = append(p.Close, more.Close...)
}

func (p Prices) slice(from, to int) Prices {
	return Prices{p.Open[from:to:to], p.High[from:to:to], p.Low[from:to:to], p.Close[from:to:to]}
}
