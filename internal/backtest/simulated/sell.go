package simulated

import (
	"fmt"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/rules/twoparts"
	"github.com/IOITI/wata/internal/trades"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// A price this share away from the quote standing at its fill is said in the trade's notes.
	notedRequote = 0.01
	// A quote standing longer than this, in seconds, Saxo having sent the turbo nothing since, is frozen: an order on it is
	// priced from the index when the run has it.
	frozenAfter = recorded.NextQuoteWithin
	// The last bars a turbo's sensitivity to the index is learned from, to price one.
	learnedFrom = 3000
)

func (a *Account) clock(moment float64) string {
	return pytime.FromTimestamp(moment, a.rules.Entry.Trading).Format("15:04:05")
}

// ── what an order is priced at ──

// nextQuote is the turbo's next quote after the one standing at a boundary, when orders are priced at it.
func (a *Account) nextQuote(series *recorded.Series, boundary int64) (recorded.Quote, bool) {
	if a.settings.FillPrice != settings.Next || !a.fills.AtFill() {
		return recorded.Quote{}, false
	}
	return series.NextQuote(boundary)
}

// fill is what a purchase pays at its fill: the ask standing then or the next one Saxo sent, a frozen one priced from the
// index, and a slippage more. leftAsk is the ask standing as the order left. False when the turbo was not quoted.
func (a *Account) fill(p *purchase, leftAsk float64) bool {
	series, boundary := p.choice.series, recorded.Boundary(p.filledAt)
	quote, quoted := series.QuoteAt(boundary)
	if !quoted || !quote.HasAsk() {
		return false
	}
	p.quote, p.notes, p.flags = quote, nil, nil
	ask := quote.Ask
	later, any := a.nextQuote(series, boundary)
	if any && later.HasAsk() {
		ask = later.Ask
	}
	if quote.Ask > 0 && math.Abs(ask/quote.Ask-1) >= notedRequote {
		p.notes = append(p.notes, fmt.Sprintf("Priced at the turbo's next quote, %s: the ask standing at the fill was %s",
			pynum.General(ask, 6), pynum.General(quote.Ask, 6)))
	}
	if !any {
		// No new quote by then: Saxo fills at its live price, which a frozen ask is not.
		frozen := a.unfrozen(series, boundary, quote.Ask, quote.Ask-quote.Bid, "ask")
		ask = frozen.price
		p.notes, p.flags = append(p.notes, frozen.notes...), append(p.flags, frozen.flags...)
	}
	p.price = pynum.Round(a.fills.Purchase(leftAsk, ask), 6)
	if p.priced = ask; !a.fills.AtFill() {
		p.priced = leftAsk
	}
	return true
}

// priced is a price, and what is said of how it was found.
type priced struct {
	price        float64
	notes, flags []string
}

func (p *position) take(found priced) float64 {
	p.notes = append(p.notes, found.notes...)
	for _, flag := range found.flags {
		p.flag(flag)
	}
	return found.price
}

// unfrozen is the price of an order at a boundary on a quote Saxo may not have changed for long: the bid the index says
// the turbo is worth, spread more for an ask. A quote may stand still because nothing moved: without the index the two
// cannot be told apart, and the price stays as it is.
func (a *Account) unfrozen(series *recorded.Series, boundary int64, price, spread float64, side string) priced {
	stood := "over an hour"
	if changedAt, _, known := series.LastChange(boundary); known {
		age := float64(boundary) - changedAt
		if age < frozenAfter {
			return priced{price: price}
		}
		stood = pynum.Fixed(age, 0) + " s"
	}
	estimate, known := a.bidByIndex(series, boundary)
	if !known || math.Abs(estimate-(price-spread)) < math.Pow10(-series.Decimals())-1e-9 {
		return priced{price: price}
	}
	if !a.fills.AtFill() {
		// Priced from the quote as the order left, as what it draws was measured.
		return priced{price, []string{
			fmt.Sprintf("Priced at a quote %s old while the index moved: Saxo sent the turbo nothing since", stood),
		}, []string{FrozenQuote}}
	}
	worth := pynum.Round(estimate+spread, series.Decimals())
	return priced{worth, []string{fmt.Sprintf(
		"Saxo sent the turbo nothing for %s while the index moved: priced at the index's %s, not its frozen %s %s",
		stood, pynum.General(worth, 6), side, pynum.General(price, 6),
	)}, []string{FrozenQuote, IndexPriced}}
}

// bidByIndex is a turbo's bid at a boundary estimated from the index: its last quote moved as the index moved since, by
// the euros a point its quotes of the day taught. False when it is not to be believed.
func (a *Account) bidByIndex(series *recorded.Series, boundary int64) (float64, bool) {
	index := a.day.Index
	if index == nil || len(index.Times) == 0 {
		return 0, false
	}
	changedAt, place, known := series.LastChange(boundary)
	if !known {
		return 0, false
	}
	then, knownThen := index.Level(changedAt)
	now, knownNow := index.Level(float64(boundary))
	if !knownThen || !knownNow {
		return 0, false
	}
	learned := turbo.NewSensitivity(series.Turbo.Direction)
	for i := max(0, place-learnedFrom); i <= place; i++ {
		if i > 0 && !series.Changed(i) {
			continue
		}
		if level, known := index.Level(float64(series.Bars[i].At) + recorded.Step/2); known {
			learned.Quote(series.Bars[i].Close, level)
		} else {
			learned.Lost()
		}
	}
	last := series.Bars[place].Close
	sensitivity, known := learned.Value(last, then, series.Turbo.Level)
	if !known || last <= 0 {
		return 0, false
	}
	bid := turbo.EstimatedBid(last, then, now, sensitivity, series.Turbo.Direction)
	if bid <= 0 || math.Abs(bid/last-1) > turbo.MostStep {
		return 0, false
	}
	return pynum.Round(bid, series.Decimals()), true
}

// ── sales ──

// close is a sell order that left at a moment and is filled at sold.since, on the bid of the next boundary. A turbo not
// quoted then leaves the sale to the monitor.
func (a *Account) close(p *position, sold sale, left float64) {
	if p.sale != nil {
		return
	}
	sold.since = max(sold.since, p.ready())
	boundary := recorded.Boundary(sold.since)
	quote, quoted := p.series.QuoteAt(boundary)
	if p.orphan || !quoted {
		p.sale = &sold
		return
	}
	bid := quote.Bid
	later, any := a.nextQuote(p.series, boundary)
	if any {
		bid = later.Bid
	}
	if quote.Bid > 0 && math.Abs(bid/quote.Bid-1) >= notedRequote {
		p.note(fmt.Sprintf("Sold at the turbo's next quote, %s: the bid standing at the fill was %s",
			pynum.General(bid, 6), pynum.General(quote.Bid, 6)))
	}
	if !any {
		bid = p.take(a.unfrozen(p.series, boundary, bid, 0, "bid"))
	}
	leftBid := bid
	if standing, quoted := p.series.QuoteAt(recorded.Boundary(left)); quoted {
		leftBid = standing.Bid
	}
	a.sell(p, sold, sold.since, leftBid, bid)
}

// sellAtLast is the sale Saxo could not take, now that the turbo has a bar again: at its first new quote from there, when
// the monitor tries again. Never the open of a bar that is still the quote of before: after its own silence the recorder
// opens a bar on that one.
func (a *Account) sellAtLast(p *position, place int) {
	series, sold := p.series, *p.sale
	begins := series.Bars[place].At
	var at, bid float64
	if quotedAt, quote, any := a.requoted(series, place); any {
		at, bid = triedAgain(sold.since, quotedAt), quote
		boundary := recorded.Boundary(at)
		if standing, quoted := series.QuoteAt(boundary); quoted && float64(boundary) > quotedAt {
			bid = standing.Bid
		}
		if sold.kind == Explicit {
			if later, any := a.nextQuote(series, boundary); any {
				bid = later.Bid
			}
		}
	} else {
		// Quoted, and still the frozen quote of before: sold at what the index says it is worth, or on it.
		at = triedAgain(sold.since, float64(begins))
		bid = p.take(a.unfrozen(series, recorded.Boundary(at), series.Bars[place].Open, 0, "bid"))
	}
	p.note(fmt.Sprintf("Not quoted when it was to be sold (%s): sold at %s, when Saxo quoted it again",
		a.clock(sold.since), a.clock(at)))
	p.flag(SoldAfterHole)
	p.sale = nil
	a.sell(p, sold, max(at, p.ready()), bid, bid)
}

// requoted is when Saxo quotes a turbo again from one of its bars on, and its bid: the bar's open, unless it is the quote
// from before the recorder's own silence; then its first change, if it comes soon enough.
func (a *Account) requoted(series *recorded.Series, place int) (at, bid float64, found bool) {
	bars := series.Bars
	begins := bars[place].At
	silent := place > 0 && begins-bars[place-1].At > recorded.Step && !a.day.ListenedBetween(bars[place-1].At+recorded.Step, begins)
	if !silent || bars[place].Open != bars[place-1].Close {
		return float64(begins), bars[place].Open, true
	}
	for i := place; i < len(bars) && bars[i].At < begins+recorded.NextQuoteWithin; i++ {
		if series.ChangedInside(i) {
			return float64(bars[i].At + recorded.Step), bars[i].Close, true
		}
	}
	return 0, 0, false
}

// triedAgain is when the monitor's tries of a sale, begun at a moment, made it once Saxo quoted the turbo.
func triedAgain(since, quotedAt float64) float64 {
	at := since
	for attempt := 1; at < quotedAt; attempt++ {
		at += rules.RetryAfter(attempt, at-since)
	}
	return min(at, quotedAt+rules.MaxRetryWait)
}

// closeAtLast sells a position at its last bid of the day, for want of a quote.
func (a *Account) closeAtLast(p *position, reason string) {
	price := p.opened
	if last := p.series.From(a.day.End) - 1; last >= 0 {
		price = p.series.Bars[last].Close
	}
	p.note("No quote to sell at: closed at its last bid")
	a.sell(p, sale{reason: reason, kind: NoQuote}, float64(a.day.End), price, price)
}

// onAQuote are the exits the monitor makes on the quote that decided them. Its sale before a release is by the clock,
// between two quotes.
var onAQuote = []string{rules.StopLoss, rules.TakeProfit, rules.Trailing, rules.DayTarget, twoparts.FirstTarget, twoparts.RestStop}

// sell sells a position at a price, given the bid standing as its order left and the one it is filled at.
func (a *Account) sell(p *position, sold sale, moment, leftBid, bid float64) {
	price := a.got(p, sold.kind, leftBid, bid)
	a.settle(p, sold, moment, price, a.commission(float64(float64(p.units)*price)))
}

// got is the price a sale gets, given the bid standing as its order left and the one it is filled at.
func (a *Account) got(p *position, kind string, leftBid, bid float64) float64 {
	decided := slices.Contains(onAQuote, kind)
	if slip := a.settings.ExitSlippage.Float(); slip != 0 && a.settings.Execution == settings.Fixed && (decided || kind == FlatBeforeRelease) {
		// The monitor's exits fill a little under the bid that decided them.
		bid = p.series.TickBelow(bid * (1 - slip/100))
	}
	return pynum.Round(max(0, a.fills.Sale(leftBid, bid, decided)), 6)
}

// sellFirst sells the first part of a position at the price that reached its target, and goes on holding the rest. Its cash
// is there at once. The trade is counted once, when the rest is sold: neither the day's result nor its rules move before.
func (a *Account) sellFirst(p *position, exit rules.Exit, look aLook, bid float64, reason string) {
	at := look.at + a.fills.ExitTime()
	price := a.got(p, exit.Kind, bid, bid)
	part := Part{Units: a.rules.TwoParts.First(p.units), At: at, Price: price, Reason: "Performance (" + reason + ")", Kind: exit.Kind}
	part.Commission = a.commission(part.gross())
	a.cash += part.gross() - part.Commission
	p.units -= part.Units
	p.first = &part
	p.seen(rules.Result(p.opened, price))
}

// settle ends a position at a price, for a commission: 0 for a knock-out, which takes no order.
func (a *Account) settle(p *position, sold sale, moment, price, fee float64) {
	gross := float64(float64(p.units) * price)
	a.cash += gross - fee
	p.seen(rules.Result(p.opened, price))
	result := p.made(price)
	a.results = append(a.results, result)
	a.result = rules.Compounded(a.results)
	if result < 0 {
		a.lastLoss = moment
	}
	a.held = slices.DeleteFunc(a.held, func(one *position) bool { return one == p })
	a.Made++
	a.Results += result
	if a.Quiet {
		return
	}
	units, proceeds := p.units, gross-fee
	var parts []Part
	if first := p.first; first != nil {
		parts = []Part{*first, {Units: p.units, At: moment, Price: price, Reason: sold.reason, Kind: sold.kind, Commission: fee}}
		units, proceeds, fee = units+first.Units, proceeds+first.gross()-first.Commission, fee+first.Commission
	}
	a.Trades = append(a.Trades, &Trade{
		ID: p.id, Day: pytime.DateOf(pytime.FromTimestamp(p.openedAt, a.rules.Entry.Trading)).String(), Direction: p.direction,
		SignalID: p.signal, Confidence: p.confidence, ScalePercent: p.scale, Turbo: &p.series.Turbo, Entry: p.entry,
		Exit: Exit{
			FilledAt: recorded.UTC(moment), Bid: price, Reason: sold.reason, Group: trades.ExitGroup(sold.reason), Kind: sold.kind,
			SignalID: sold.signal, AssetPrice: a.assetAt(moment),
		},
		Units: units, Cost: cents(p.cost), Proceeds: cents(proceeds), Commission: cents(p.fee + fee),
		Profit: cents(proceeds - p.cost), Result: result, Best: cents(p.best), Worst: cents(*p.worst),
		Held: pynum.RoundInt(moment - p.openedAt), DayBefore: p.dayBefore, CashAfter: cents(a.cash), Notes: p.notes, Flags: p.flags, Parts: parts,
	})
}
