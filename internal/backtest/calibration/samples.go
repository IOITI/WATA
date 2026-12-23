package calibration

import (
	"math"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// What is measured beside what a run draws from (simulated.OrderTimes and the others).
const (
	exitPercent = "exit_slippage_percent" // of the bid that decided an exit
	signalDelay = "signal_delay_seconds"  // from a signal to the trader's decision
)

// kept are the measures in the order of a run's file.
var kept = []string{
	simulated.OrderTimes, simulated.BuyLeft, simulated.SellLeft, simulated.BuyNext, simulated.SellNext, simulated.ExitQuote,
	exitPercent, signalDelay,
}

// Object is how the measures are kept with a run that draws from them (execution.json).
func Object(samples simulated.Samples) *pyjson.Object {
	file := &pyjson.Object{}
	for _, name := range kept {
		file.Set(name, samples[name])
	}
	return file
}

// An order Saxo took longer than this to accept waited for Saxo's order limit, which WATA waited 60 seconds for until
// v0.48.0: it is not what an order takes now, and is left out.
const longestOrder = 30.0

// measures are those of a kind.
type measures []float64

// add leaves out one that lacks a price or a moment.
func (m *measures) add(value float64) {
	if !math.IsNaN(value) && !math.IsInf(value, 0) {
		*m = append(*m, value)
	}
}

// took is how many seconds passed from a moment to another, NaN when one is not known.
func took(from, until time.Time) float64 {
	if from.IsZero() || until.IsZero() {
		return math.NaN()
	}
	return pytime.Seconds(until.Sub(from))
}

// Samples gives each measure one by one: the seconds from an order leaving to Saxo's acceptance, those from a signal to
// the trader's decision, and what an order paid, in euros a turbo, positive when worse:
//
//   - beyond the quote a run prices it at. For an exit of the position monitor that left on a quote Saxo had just sent,
//     the bid standing when its order left, which decided it (ExitQuote); for a purchase and for any other sale, the
//     trader's or the monitor's by the clock or on an older bid, the turbo's next quote from its fill (BuyNext, SellNext).
//   - beyond the quote standing when it left (BuyLeft, SellLeft): what the runs made before v0.100.0 drew, and what a run
//     that fills at the standing quote still does.
func (r *Rows) Samples() simulated.Samples {
	var buysLeft, salesLeft, buysNext, salesNext, exits, exitsPercent, delays measures
	for i := range r.orders {
		o := &r.orders[i]
		if !o.confirmed {
			continue
		}
		quote, quoted := r.quotes[o.id]
		series, onItsQuote := r.around[o.id], false
		switch {
		case quoted && o.purpose == purchase:
			buysLeft.add(o.bought - quote.Ask)
		case quoted && o.purpose == sale && !math.IsNaN(quote.Bid-o.sold):
			salesLeft.add(quote.Bid - o.sold)
			if !o.byTheTrader && series != nil && quotedJustBefore(series, pytime.Timestamp(o.sent)) {
				// The monitor's exit, sent on the quote that decided it: against that quote.
				onItsQuote = true
				exits.add(quote.Bid - o.sold)
				if quote.Bid > 0 {
					exitsPercent.add((quote.Bid - o.sold) / quote.Bid * 100)
				}
			}
		}
		if series == nil {
			continue
		}
		priced, there := atTheFill(series, pytime.Timestamp(o.filled()))
		if !there {
			continue
		}
		switch {
		case o.purpose == purchase:
			buysNext.add(o.bought - priced.Ask)
		case o.purpose == sale && !onItsQuote:
			salesNext.add(priced.Bid - o.sold)
		}
	}
	for _, one := range r.decided() {
		delays.add(took(one.signal.at, one.at))
	}
	times, _ := r.orderTimes()
	return simulated.Samples{
		simulated.OrderTimes: times, simulated.BuyLeft: buysLeft, simulated.SellLeft: salesLeft, simulated.BuyNext: buysNext,
		simulated.SellNext: salesNext, simulated.ExitQuote: exits, exitPercent: exitsPercent, signalDelay: delays,
	}
}

// orderTimes are how long the orders took to be accepted, and how many of them waited too long to count.
func (r *Rows) orderTimes() (seconds measures, leftOut int) {
	var all measures
	for i := range r.orders {
		all.add(took(r.orders[i].sent, r.orders[i].accepted))
	}
	for _, one := range all {
		if one <= longestOrder {
			seconds = append(seconds, one)
		}
	}
	return seconds, len(all) - len(seconds)
}

// decision is when the trader decided on a signal.
type decision struct {
	signal *signal
	at     time.Time
}

// decided gives them: when its purchase left for Saxo, for a signal that bought, since the journal's own moment is stamped
// only once Saxo has filled it; that moment for the others.
func (r *Rows) decided() []decision {
	left := map[string]time.Time{}
	for i := range r.orders {
		if o := &r.orders[i]; o.purpose == purchase && o.position != "" && !o.sent.IsZero() {
			left[o.position] = o.sent
		}
	}
	all := make([]decision, len(r.signals))
	for i := range r.signals {
		one := &r.signals[i]
		all[i] = decision{one, one.decided}
		if at, bought := left[one.position]; bought {
			all[i].at = at
		}
	}
	return all
}

// atTheFill is what a run prices an order filled at a moment at, when it fills at the next quote: the turbo's next one
// from the boundary the fill falls on, read by the run's own code, or else the one standing there. False when the turbo
// had no bar then.
func atTheFill(series *recorded.Series, moment float64) (recorded.Quote, bool) {
	boundary := recorded.Boundary(moment)
	standing, there := series.QuoteAt(boundary)
	if !there {
		return recorded.Quote{}, false
	}
	later, came := series.NextQuote(boundary)
	if !came {
		return standing, true
	}
	if !later.HasAsk() {
		later.Ask = standing.Ask
	}
	return later, true
}

// quotedJustBefore says whether Saxo sent the turbo a new quote in the ten seconds a moment falls in, or in the ten
// before. An order that left then left on a quote just sent, as the monitor's exits do: it sells within a second of the
// quote that decides one. Not so for an exit by the clock (the day's end, a release), nor for the stop of 19 October 2026,
// "hit" on a bid older than the purchase, before the monitor waited for a fresh quote (v0.38.0), and sold 9 % above it: set
// against that bid, it would be drawn as a windfall no exit gets.
func quotedJustBefore(series *recorded.Series, moment float64) bool {
	begins := int64(math.Floor(pynum.Round(moment, 6)/recorded.Step)) * recorded.Step
	for _, boundary := range [...]int64{begins, begins - recorded.Step} {
		if i, there := series.At(boundary); there && series.Changed(i) {
			return true
		}
	}
	return false
}
