package simulated

import (
	"slices"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/rules/twoparts"
	"github.com/IOITI/wata/internal/turbo"
)

// position is a turbo bought and not sold yet.
type position struct {
	id         int
	direction  turbo.Direction
	series     *recorded.Series
	units      int     // held: those bought, less a first part once it is sold
	opened     float64 // the price paid
	openedAt   float64
	cost, fee  float64 // what it cost, its commission included; that commission
	signal     int
	confidence *float64
	scale      float64
	dayBefore  float64
	entry      Entry

	best  float64 // starts at 0, as the monitor reads it
	worst *float64
	// The next bar of its turbo the monitor looks at.
	cursor  int
	fresh   turbo.Fresh
	between turbo.Between

	// A sale Saxo could not take when it was sent, which the monitor goes on trying; and whether it waits for a day its
	// turbo is recorded on, with nothing to look at meanwhile.
	sale   *sale
	orphan bool

	// Its first part once it is sold, and whether it had none to sell at its first target.
	first *Part
	whole bool

	notes []string
	flags []string
}

// sale is what a position is sold for: the reason, what decided it, the signal that asked for it (0 for none), and since
// when it is to be sold.
type sale struct {
	reason, kind string
	signal       int
	since        float64
}

// secondSale is the least time between the two sales of a position, in seconds: Saxo takes one order a second.
const secondSale = 1

// ready is when the rest of a position may be sold: its first part being sold until then, the monitor does not judge it. At
// once for a position held whole.
func (p *position) ready() float64 {
	if p.first == nil {
		return 0
	}
	return p.first.At + secondSale
}

// made is what a position makes, its last turbos sold at a price.
func (p *position) made(price float64) float64 {
	if p.first == nil {
		return rules.Result(p.opened, price)
	}
	return p.parted().Result(price)
}

func (p *position) parted() twoparts.Position {
	return twoparts.Position{Sold: p.first.Units, Left: p.units, SoldAt: p.first.Price, Paid: p.opened}
}

// lastBid is what its turbo was last bid at, the price paid without a quote since.
func (p *position) lastBid() float64 {
	if bars := p.series.Bars; len(bars) > 0 {
		return bars[len(bars)-1].Close
	}
	return p.opened
}

func (p *position) note(words string) { p.notes = append(p.notes, words) }

func (p *position) flag(name string) { p.flags = flagged(p.flags, name) }

func flagged(flags []string, name string) []string {
	if slices.Contains(flags, name) {
		return flags
	}
	return append(flags, name)
}

// seen notes a result it was seen at.
func (p *position) seen(result float64) {
	p.best = max(p.best, result)
	if p.worst == nil || result < *p.worst {
		p.worst = &result
	}
}
