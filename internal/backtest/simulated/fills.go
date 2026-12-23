package simulated

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyrand"
)

// Fills says how an account's orders are filled. What is drawn is drawn again at the start of each day, from a seed of
// its own: the same run gives the same files.
type Fills interface {
	StartDay(day string)
	// AtFill says whether an order is priced at the quote of its fill, or at the one standing as it left.
	AtFill() bool
	// OrderTime is how long an order takes to be filled, in seconds; ExitTime is a sale of the monitor's.
	OrderTime() float64
	ExitTime() float64
	// Purchase and Sale are the prices paid and got, given the turbo's when the order left and when it is filled.
	// decided is a sale the monitor made on the quote that decided it, the others coming between two quotes.
	Purchase(left, filled float64) float64
	Sale(left, filled float64, decided bool) float64
}

// What WATA's own orders were measured on, as a run's execution.json names it: how long they took, then what they paid
// beyond the quote standing as they left, then beyond the quote a run fills them at.
const (
	OrderTimes = "order_seconds"
	BuyLeft    = "slippage_buy"
	SellLeft   = "slippage_sell"
	BuyNext    = "slippage_buy_next"
	SellNext   = "slippage_sell_next"
	ExitQuote  = "slippage_exit"
)

// AtFillMeasures are those against the quote a run fills an order at.
var AtFillMeasures = []string{BuyNext, SellNext, ExitQuote}

// leastSamples is how many measures of each a run needs to draw from.
const leastSamples = 10

// Samples are what WATA's own orders took and cost, by what was measured. Those kept before v0.100.0 have none of
// AtFillMeasures.
type Samples map[string][]float64

// PricedAtFill says whether a run on measured fills prices its orders where a run on fixed ones does, and draws what
// WATA's orders paid beyond that: it fills at the turbo's next quote, and its samples have those measures.
//
// Before, an order was priced at the quote standing as it left plus a slippage measured against that one. Saxo sends a
// turbo a new quote every 30 seconds and fills at its live price: that measure is mostly the turbo's move since its last
// quote, and drawn for another order it became a cost that order never had. The run of 23 November 2026 made +11 % where
// the one it was made of made +163 %, with stops "hit at -7 %" filled at -15 %.
func PricedAtFill(s *settings.Settings, samples Samples) bool {
	_, measured := samples[BuyNext]
	return s.FillPrice == settings.Next && measured
}

// Missing says what there are too few measures of to draw from; nothing when they will do.
func (s Samples) Missing(atFill bool) []string {
	buys, sells := len(s[BuyLeft]), len(s[SellLeft])
	if atFill {
		buys, sells = len(s[BuyNext]), len(s[SellNext])+len(s[ExitQuote])
	}
	var short []string
	for _, one := range []struct {
		count int
		name  string
	}{{len(s[OrderTimes]), "order times"}, {buys, "purchase prices"}, {sells, "sale prices"}} {
		if one.count < leastSamples {
			short = append(short, fmt.Sprintf("%d %s", one.count, one.name))
		}
	}
	return short
}

// FillsFor is how these settings fill their orders, drawn from seed. base are the run's own settings: a sweep's cell
// that is later or dearer than them is later and dearer than each draw by as much.
func FillsFor(s, base *settings.Settings, samples Samples, seed string) (Fills, error) {
	moved := noise{share: max(0, s.FillNoise.Float()) / 100, seed: s.FillNoiseSeed.String() + ":" + seed}
	if s.Execution != settings.Measured {
		return &fixedFills{seconds: s.OrderTime.Float(), slippage: s.Slippage.Float(), noise: moved}, nil
	}
	atFill := PricedAtFill(s, samples)
	if short := samples.Missing(atFill); len(short) > 0 {
		return nil, fmt.Errorf("Too few of WATA's orders measured to draw from: %s", strings.Join(short, ", "))
	}
	fills := &measuredFills{
		atFill: atFill, seed: seed, noise: moved,
		later: max(0, s.OrderTime.Float()-base.OrderTime.Float()), dearer: max(0, s.Slippage.Float()-base.Slippage.Float()),
		times: samples[OrderTimes], buys: samples[BuyLeft], sells: samples[SellLeft], exits: samples[SellLeft],
	}
	if atFill {
		// A sale by a signal and an exit of the monitor are measured against different quotes: each draws from its own, and
		// from both while its own are too few.
		fills.buys, fills.sells, fills.exits = samples[BuyNext], samples[SellNext], samples[ExitQuote]
		both := slices.Concat(fills.sells, fills.exits)
		if len(fills.sells) < leastSamples {
			fills.sells = both
		}
		if len(fills.exits) < leastSamples {
			fills.exits = both
		}
	}
	return fills, nil
}

// noise moves each price at random by up to a share of it, either way: how much a run's total rests on a few tenths of a
// percent of each fill.
type noise struct {
	share float64
	seed  string
	draw  *pyrand.Random
}

func (n *noise) startDay(day string) {
	if n.share != 0 {
		n.draw = pyrand.NewString(n.seed + ":" + day)
	}
}

func (n *noise) on(price float64) float64 {
	if n.share == 0 {
		return price
	}
	return float64(price * (1 + n.draw.Uniform(-n.share, n.share)))
}

// fixedFills are the settings' own values, for every order. The monitor's sale is taken at the bar that decided it.
type fixedFills struct {
	seconds, slippage float64
	noise             noise
}

func (f *fixedFills) StartDay(day string)             { f.noise.startDay(day) }
func (f *fixedFills) AtFill() bool                    { return true }
func (f *fixedFills) OrderTime() float64              { return f.seconds }
func (f *fixedFills) ExitTime() float64               { return 0 }
func (f *fixedFills) Purchase(_, ask float64) float64 { return f.noise.on(ask + f.slippage) }

func (f *fixedFills) Sale(_, bid float64, _ bool) float64 { return f.noise.on(bid - f.slippage) }

// measuredFills draw each order from WATA's own.
type measuredFills struct {
	atFill                    bool
	times, buys, sells, exits []float64
	later, dearer             float64
	seed                      string
	draw                      *pyrand.Random
	noise                     noise
}

func (f *measuredFills) StartDay(day string) {
	f.draw = pyrand.NewString(f.seed + ":" + day)
	f.noise.startDay(day)
}

func (f *measuredFills) AtFill() bool       { return f.atFill }
func (f *measuredFills) OrderTime() float64 { return max(0, pyrand.Choice(f.draw, f.times)) + f.later }
func (f *measuredFills) ExitTime() float64  { return f.OrderTime() }

func (f *measuredFills) Purchase(left, filled float64) float64 {
	return f.noise.on(f.quote(left, filled) + pyrand.Choice(f.draw, f.buys) + f.dearer)
}

func (f *measuredFills) Sale(left, filled float64, decided bool) float64 {
	beyond := f.sells
	if decided {
		beyond = f.exits
	}
	return f.noise.on(f.quote(left, filled) - pyrand.Choice(f.draw, beyond) - f.dearer)
}

func (f *measuredFills) quote(left, filled float64) float64 {
	if f.atFill {
		return filled
	}
	return left
}
