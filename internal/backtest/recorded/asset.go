package recorded

import (
	"sort"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/turbo"
)

// How old, in seconds, a last bar may be: the index's to say where it was, the asset's to say its price where a move is
// measured from it or to it.
const (
	levelFresh = 30
	priceFresh = 120
)

// Asset are the ten-second closes of the asset a run's signals and chart are of, whose price is noted beside each trade.
type Asset struct {
	Times  []int64
	Closes []float64
}

// NewAsset are the closes of one side of an asset's bars, the bid's where there is no ask.
func NewAsset(rows bars.Rows, side bars.Side) *Asset {
	a := &Asset{Times: make([]int64, 0, rows.Len()), Closes: make([]float64, 0, rows.Len())}
	for i, at := range rows.Start {
		closed := rows.Of(side).Close[i]
		if bars.IsMissing(closed) {
			closed = rows.Bid.Close[i]
		}
		if !bars.IsMissing(closed) {
			a.Add(at, closed)
		}
	}
	return a
}

// Add adds a bar.
func (a *Asset) Add(at int64, closed float64) {
	a.Times = append(a.Times, at)
	a.Closes = append(a.Closes, closed)
}

// At is the asset's price at a moment: the close of the last bar over by then.
func (a *Asset) At(moment float64) (float64, bool) {
	place := after(a.Times, moment-Step) - 1
	if place < 0 {
		return 0, false
	}
	return a.Closes[place], true
}

// Recent is the place of the bar whose close was the asset's price at a moment: the last one over by then, if that was
// lately. There is none while the asset was not quoted.
func (a *Asset) Recent(moment float64) (place int, quoted bool) {
	place = after(a.Times, moment-Step) - 1
	if place < 0 || moment-float64(a.Times[place]+Step) > priceFresh {
		return 0, false
	}
	return place, true
}

// after is the place of the first of the times past a moment.
func after(times []int64, moment float64) int {
	return sort.Search(len(times), func(i int) bool { return float64(times[i]) > moment })
}

// IndexBar is ten seconds of the index, in the middle of its bid and ask.
type IndexBar struct{ Open, High, Low, Close float64 }

// Index are the ten-second bars of the index the position monitor follows between the turbos' quotes: only those it was
// quoted in, since a quote ten seconds old is not fresh.
type Index struct {
	Times []int64
	Bars  []IndexBar
}

// NewIndex are the bars of an index in which it was quoted.
func NewIndex(rows bars.Rows) *Index {
	x := &Index{Times: make([]int64, 0, rows.Len()), Bars: make([]IndexBar, 0, rows.Len())}
	for i, at := range rows.Start {
		bid, ask := rows.Bid.At(i), rows.Ask.At(i)
		if rows.Updates[i] == 0 || bars.IsMissing(bid.Open) || bars.IsMissing(bid.High) || bars.IsMissing(bid.Low) || bars.IsMissing(bid.Close) {
			continue
		}
		x.Add(at, IndexBar{middle(bid.Open, ask.Open), middle(bid.High, ask.High), middle(bid.Low, ask.Low), middle(bid.Close, ask.Close)})
	}
	return x
}

// middle is that of a bid and an ask, or the bid when nobody asked anything.
func middle(bid, ask float64) float64 {
	if bars.IsMissing(ask) {
		return bid
	}
	return (bid + ask) / 2
}

// Add adds a bar.
func (x *Index) Add(at int64, bar IndexBar) {
	x.Times = append(x.Times, at)
	x.Bars = append(x.Bars, bar)
}

// place is that of the first bar that begins at or after a moment.
func (x *Index) place(moment int64) int {
	if len(x.Times) == 0 || moment <= x.Times[0] {
		return 0
	}
	guess := int((moment - x.Times[0]) / Step)
	if guess < len(x.Times) && x.Times[guess] == moment && x.Times[guess-1] < moment {
		return guess
	}
	return sort.Search(len(x.Times), func(i int) bool { return x.Times[i] >= moment })
}

// At is the bar that begins at a boundary, if the index was quoted in those ten seconds.
func (x *Index) At(boundary int64) (IndexBar, bool) {
	if place := x.place(boundary); place < len(x.Times) && x.Times[place] == boundary {
		return x.Bars[place], true
	}
	return IndexBar{}, false
}

// Middle is the index in the middle of the bar, when a turbo's quote of those ten seconds is taken to come.
func (b IndexBar) Middle() float64 { return (b.Open + b.Close) / 2 }

// Level is where the index was at a moment: in the middle of the bar that holds it, or of the last one within half a
// minute before.
func (x *Index) Level(moment float64) (float64, bool) {
	place := after(x.Times, moment) - 1
	if place < 0 || moment-float64(x.Times[place]) > levelFresh {
		return 0, false
	}
	return x.Bars[place].Middle(), true
}

// Crossing is the first bar, from one moment until another, in which the index reached a knock-out level from the side
// a turbo of that direction lives on.
func (x *Index) Crossing(from, until, level float64, direction turbo.Direction) (int64, bool) {
	begins := int64(from)
	for i := x.place(begins - begins%Step); i < len(x.Times) && float64(x.Times[i]) < until; i++ {
		if direction == turbo.Long && x.Bars[i].Low <= level || direction == turbo.Short && x.Bars[i].High >= level {
			return x.Times[i], true
		}
	}
	return 0, false
}
