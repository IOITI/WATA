package recorded

import (
	"sort"

	"github.com/IOITI/wata/internal/turbo"
)

// levelFresh is how old, in seconds, the index's last bar may be to say where it was.
const levelFresh = 30

// Asset are the ten-second closes of the asset a run's signals and chart are of, whose price is noted beside each trade.
type Asset struct {
	Times  []int64
	Closes []float64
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
