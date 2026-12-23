// Package edge says whether a strategy's entries point the right way before WATA's exits have a say: how the asset moved
// after each signal of entry, taken or not, 1 to 60 minutes after the trader saw it, for the signal's direction and in
// hundredths of a percent of its price; beside the same at random moments of the same hours of the same days.
//
// What a trade made depends on the turbo, the stop, the target and the day's rules. What the asset did after the signal
// depends on the signal alone: a strategy whose signals move the asset no further than random moments do has no edge for
// the exits to keep, whatever its trades made.
package edge

import (
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytime"
)

// Horizons are how long after a signal the asset is looked at, in minutes.
var Horizons = [...]int{1, 5, 15, 30, 60}

// Each signal is set beside so many random moments of its hour, always the same ones.
const (
	draws    = 20
	drawSeed = 20261020
)

// Move is how far the asset went from a signal to a horizon, on the closes of its ten-second bars: at the end, and at
// best and worst on the way.
type Move struct{ End, Best, Worst float64 }

// Moves are those of a signal, by horizon; nil at one the asset had no price at.
type Moves [len(Horizons)]*Move

// After is how the asset moved after a signal; false when it had no price as the signal came.
func After(asset *recorded.Asset, moment float64, direction string) (moves Moves, priced bool) {
	start, priced := asset.Recent(moment)
	if !priced {
		return moves, false
	}
	price, seen := asset.Closes[start], start
	var way Move
	for i, minutes := range Horizons {
		end, quoted := asset.Recent(moment + float64(minutes*60))
		if !quoted || end <= start {
			continue
		}
		for ; seen < end; seen++ {
			at := move(price, asset.Closes[seen+1], direction)
			if seen == start || at > way.Best {
				way.Best = at
			}
			if seen == start || at < way.Worst {
				way.Worst = at
			}
			way.End = at
		}
		moves[i] = new(way)
	}
	return moves, true
}

// move is how far a price went from another, in hundredths of a percent of it.
func move(from, to float64, direction string) float64 {
	if direction == simulated.EnterLong {
		return (to - from) / from * 10_000
	}
	return -(to - from) / from * 10_000
}

// Meter measures the moves after a run's signals of entry, a day at a time.
type Meter struct {
	zone     *time.Location
	signals  []signal
	random   [len(Horizons)][draws][]float64 // the moves after the random moments
	unpriced int                             // the signals the asset had no price for
}

type signal struct {
	id     int
	day    string
	action string
	at     float64
	hour   int
	moves  Moves
}

// NewMeter counts the hours of the day in that zone.
func NewMeter(zone *time.Location) *Meter { return &Meter{zone: zone} }

// Add measures the entries of a day on the asset the signals are of, nil when nothing of it was recorded.
func (m *Meter) Add(day string, asset *recorded.Asset, events []simulated.Event) {
	for _, event := range events {
		if !simulated.Enters(event.Action) {
			continue
		}
		if asset == nil {
			m.unpriced++
			continue
		}
		moves, priced := After(asset, event.ArrivedAt, event.Action)
		if !priced {
			m.unpriced++
			continue
		}
		local := pytime.FromTimestamp(event.ArrivedAt, m.zone)
		m.signals = append(m.signals, signal{event.ID, day, event.Action, event.ArrivedAt, local.Hour(), moves})
		into := float64(local.Minute()*60+local.Second()) + float64(local.Nanosecond()/1000)/1e6
		m.draw(day, asset, event, event.ArrivedAt-into)
	}
}

// draw measures the same at random moments of a signal's hour. They are drawn from the day and the signal, so that a run
// made again draws them again.
func (m *Meter) draw(day string, asset *recorded.Asset, event simulated.Event, hour float64) {
	draw := pyrand.NewString(fmt.Sprintf("%d:%s:%d", drawSeed, day, event.ID))
	for repetition := range draws {
		moment := hour + float64(draw.Float64()*3600)
		start, priced := asset.Recent(moment)
		if !priced {
			continue
		}
		for i, minutes := range Horizons {
			if end, quoted := asset.Recent(moment + float64(minutes*60)); quoted && end > start {
				kept := &m.random[i][repetition]
				*kept = append(*kept, move(asset.Closes[start], asset.Closes[end], event.Action))
			}
		}
	}
}
