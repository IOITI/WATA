package simulated

import (
	"fmt"
	"slices"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/rules/twoparts"
	"github.com/IOITI/wata/internal/turbo"
)

// knockedOutShare is the share of its best of the day under which the last bid of a turbo no longer quoted says it was
// knocked out, when the index is not there to tell.
const knockedOutShare = 0.25

// closedAtSaxo is the reason a position Saxo closed by itself is recorded with.
const closedAtSaxo = "SaxoAPI"

// watch is the monitor's look at each ten seconds of the positions held that were over by a moment, in time order.
func (a *Account) watch(until float64) {
	for len(a.held) > 0 {
		var next *position // the one whose next ten seconds come first
		var at int64
		for _, one := range a.held {
			if one.orphan || one.cursor >= len(one.series.Bars) {
				continue
			}
			begins := one.series.Bars[one.cursor].At
			if float64(begins+recorded.Step) <= until && (next == nil || begins < at || begins == at && one.id < next.id) {
				next, at = one, begins
			}
		}
		if next == nil {
			break
		}
		a.look(next)
	}
	for i := 0; i < len(a.held); {
		if one := a.held[i]; !a.knockedOut(one, until) {
			i++
		}
	}
}

// look is its look at the next ten seconds of a position's turbo.
func (a *Account) look(p *position) {
	place := p.cursor
	bar := &p.series.Bars[place]
	p.cursor++
	resumed := int64(0)
	if place > 0 {
		if over := p.series.Bars[place-1].At + recorded.Step; bar.At > over {
			resumed = over
			a.noteHole(p, over, bar.At)
		}
	}
	if p.sale != nil {
		a.sellAtLast(p, place) // a sale Saxo could not take: made once the turbo is quoted again
		return
	}
	if resumed != 0 {
		// Live goes on during a hole: on the index while its estimate may be believed, and towards a release.
		if a.judgedThroughHole(p, resumed, bar.At) {
			return
		}
		if window, since, in := a.flatBetween(resumed, bar.At); in {
			p.sale = &sale{reason: a.flatReason(window), kind: FlatBeforeRelease, since: float64(since)}
			a.sellAtLast(p, place)
			return
		}
	}
	changed := p.series.Changed(place)
	// Between Saxo's quotes, on the bid estimated from the index: before the quote this bar brings, or all through it.
	if a.judgedBetweenQuotes(p, bar.At, !changed) {
		return
	}
	for _, one := range looks(bar.At, bar.Open, bar.High, bar.Low, bar.Close) {
		result := rules.Result(p.opened, one.price)
		// A bid still the one standing at the purchase is not judged.
		judged := !a.settings.WaitForFreshQuote || p.fresh.Judged(one.price, p.openedAt, one.at)
		if one.at < p.ready() {
			p.seen(result) // its first part is being sold
			continue
		}
		if judged {
			if exit, sold := a.decide(p, one.price); sold {
				a.exit(p, exit, one, one.price, exit.Reason)
				return
			}
		}
		// The monitor's last check: nothing is held into a release.
		if window, in := a.flats.At(one.at); in {
			price := one.price
			filledAt := one.at + a.fills.ExitTime()
			if later, any := a.nextQuote(p.series, recorded.Boundary(one.at)); any {
				price = later.Bid
			}
			a.sell(p, sale{reason: a.flatReason(window), kind: FlatBeforeRelease}, filledAt, price, price)
			return
		}
		if judged {
			p.seen(result)
			if exit, reached := a.first(p, one.price); reached {
				a.sellFirst(p, exit, one, one.price, exit.Reason)
			}
		}
	}
	if _, quoted := p.between.Last(); changed || !quoted {
		a.noteQuote(p, place)
	}
}

// decide says whether what is held of a position is sold at a bid, and why.
func (a *Account) decide(p *position, bid float64) (rules.Exit, bool) {
	if p.first == nil {
		return a.rules.Exits.Decide(rules.Result(p.opened, bid), &p.best, &a.result)
	}
	return a.rules.TwoParts.Decide(&a.rules.Exits, p.parted(), bid, &p.best, &a.result)
}

// first says whether the first part of a position is sold at a bid.
func (a *Account) first(p *position, bid float64) (rules.Exit, bool) {
	if !a.rules.TwoParts.On() || p.first != nil || p.whole {
		return rules.Exit{}, false
	}
	exit, reached := a.rules.TwoParts.Reached(rules.Result(p.opened, bid))
	if reached && a.rules.TwoParts.First(p.units) == 0 {
		p.whole = true
		p.note("Its first target was reached: a single turbo is not sold in two parts")
		return rules.Exit{}, false
	}
	return exit, reached
}

// aLook is a price the monitor looks at, and when. opening is the first of its ten seconds: a quote that was standing.
type aLook struct {
	at, price float64
	opening   bool
}

// looks are the four of ten seconds: the open, then the low and the high, the nearer to the close last, and the close.
func looks(begins int64, opened, high, low, closed float64) [4]aLook {
	first, second := high, low
	if closed >= opened {
		first, second = low, high
	}
	start, end := float64(begins), float64(begins+recorded.Step)
	return [4]aLook{{start, opened, true}, {end, first, false}, {end, second, false}, {end, closed, false}}
}

var stops = []string{rules.StopLoss, rules.Trailing, twoparts.RestStop}

// exit sells a position on the price that decided it, the bid the monitor sees and sells on: a take-profit as a stop,
// never a level no quote reached. A stop crossed inside the ten seconds may be asked to sell at its own price: the first
// quote at or under it.
func (a *Account) exit(p *position, exit rules.Exit, look aLook, bid float64, reason string) {
	price := bid
	if !look.opening && a.settings.StopFill != settings.WorstFill && slices.Contains(stops, exit.Kind) {
		price = max(p.series.TickBelow(exit.Level(p.opened)), bid)
	}
	a.sell(p, sale{reason: "Performance (" + reason + ")", kind: exit.Kind}, look.at+a.fills.ExitTime(), price, price)
}

// noteQuote is Saxo's new quote of a position it may be judged on: where its estimates between quotes start from, the
// index read in the middle of the ten seconds the quote came in.
func (a *Account) noteQuote(p *position, place int) {
	if !a.betweenQuotes() || p.fresh.Waiting() {
		return
	}
	bar := &p.series.Bars[place]
	quote := turbo.Quote{Bid: bar.Close, At: float64(bar.At) + recorded.Step/2}
	if a.day.Index != nil {
		if index, quoted := a.day.Index.At(bar.At); quoted {
			quote.Index, quote.IndexKnown = index.Middle(), true
		}
	}
	p.between.Quoted(quote, p.direction)
}

func (a *Account) betweenQuotes() bool {
	return a.settings.IndexBetweenQuotes && a.settings.IndexEpic != ""
}

// judgedBetweenQuotes is the monitor's look at a position between Saxo's quotes, on the index's bar of those ten seconds:
// at its open, then, whole being said, all through it. It sells at the estimate that decided it, as on a quote of the
// turbo, and says whether it did.
func (a *Account) judgedBetweenQuotes(p *position, begins int64, whole bool) bool {
	if !a.betweenQuotes() || a.day.Index == nil || p.fresh.Waiting() {
		return false
	}
	bar, quoted := a.day.Index.At(begins)
	if !quoted {
		return false
	}
	all := looks(begins, bar.Open, bar.High, bar.Low, bar.Close)
	seen := all[:1]
	if whole {
		seen = all[:]
	}
	for _, one := range seen {
		estimate, unknown := p.between.Estimate(one.price, one.at, one.at, p.series.Turbo.Level)
		if unknown != "" {
			continue
		}
		if one.at < p.ready() {
			continue
		}
		bid := pynum.Round(estimate.Bid, p.series.Decimals())
		exit, sold := a.decide(p, estimate.Bid)
		if !sold {
			if first, reached := a.first(p, estimate.Bid); reached {
				a.sellFirst(p, first, one, bid, estimate.Reason(first.Reason, a.settings.IndexEpic, one.at))
			}
			continue
		}
		a.exit(p, exit, one, bid, estimate.Reason(exit.Reason, a.settings.IndexEpic, one.at))
		return true
	}
	return false
}

// judgedThroughHole is that look at each ten seconds of a hole in the turbo's bars, as long as its estimate may be
// believed.
func (a *Account) judgedThroughHole(p *position, from, resumed int64) bool {
	last, quoted := p.between.Last()
	if !a.betweenQuotes() || a.day.Index == nil || p.fresh.Waiting() || !quoted {
		return false
	}
	for begins := from; begins < resumed && float64(begins)-last.At <= turbo.QuoteFresh; begins += recorded.Step {
		if a.judgedBetweenQuotes(p, begins, true) {
			return true
		}
	}
	return false
}

// flatBetween is the window of a release a hole of the turbo's bars ran into, and when.
func (a *Account) flatBetween(from, resumed int64) (market.NewsWindow, int64, bool) {
	for moment := from; moment < resumed; moment += 30 {
		if window, in := a.flats.At(float64(moment)); in {
			return window, moment, true
		}
	}
	return market.NewsWindow{}, 0, false
}

func (a *Account) flatReason(window market.NewsWindow) string {
	return "Performance (" + window.FlatReason(a.rules.Entry.Trading) + ")"
}

func (a *Account) noteHole(p *position, from, resumed int64) {
	why := "the price recorder was not listening"
	if a.day.ListenedBetween(from, resumed) {
		why = "the turbo was not quoted"
	}
	p.note(fmt.Sprintf("%s–%s: %s", a.clock(float64(from)), a.clock(float64(resumed)), why))
	p.flag(Hole)
}

// knockedOut says whether a turbo whose quotes stopped for good while the recorder listened was knocked out, and takes
// the position away, at nothing: where the index reached its knock-out level, or, without the index, when its bid had
// fallen far under the day's best. Otherwise it is held, as Saxo holds it, until it is sold.
func (a *Account) knockedOut(p *position, until float64) bool {
	bars := p.series.Bars
	if p.orphan || p.cursor < len(bars) || len(bars) == 0 {
		return false
	}
	last := &bars[len(bars)-1]
	over := last.At + recorded.Step
	if until <= float64(over) || !a.day.ListenedBetween(over, min(int64(until), a.day.End)) {
		return false
	}
	if index := a.day.Index; index != nil && len(index.Times) > 0 {
		crossed, did := index.Crossing(float64(last.At), min(until, float64(a.day.End)), p.series.Turbo.Level, p.series.Turbo.Direction)
		if !did {
			return false
		}
		p.note(fmt.Sprintf("Knocked out at %s: no quote after %s, the index at its knock-out level %s; "+
			"sold at nothing (what Saxo pays back is not known)", a.clock(float64(crossed)), a.clock(float64(over)),
			pynum.General(p.series.Turbo.Level, 6)))
		p.flag(KnockOut)
		a.settle(p, sale{reason: closedAtSaxo, kind: KnockedOut}, float64(max(crossed, last.At)), 0, 0)
		return true
	}
	if last.Close >= float64(knockedOutShare*p.series.High()) {
		return false
	}
	p.note(fmt.Sprintf("No quote after %s: taken for knocked out", a.clock(float64(over))))
	p.flag(KnockOutGuess)
	a.settle(p, sale{reason: closedAtSaxo, kind: KnockedOut}, float64(over), 0, 0)
	return true
}
