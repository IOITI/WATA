package simulated

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/rules/entrylimit"
	"github.com/IOITI/wata/internal/turbo"
)

// partialShare is the share of its trading hours the recorder has to have listened to, or a day is said partly
// recorded: its result rests on what was missed.
const partialShare = 0.95

// Account is one account traded day after day: Trade once per day, in order, then Finish.
type Account struct {
	// Quiet accounts keep their days alone, and how many trades they made: those a run is set against.
	Quiet bool

	Trades  []*Trade
	Signals []*Signal
	Days    []*Day
	Made    int     // the trades it closed
	Results float64 // what they made, each in percent of its own stake, added up

	settings *settings.Settings
	rules    *settings.Rules
	fills    Fills

	cash     float64
	held     []*position
	bought   int     // the positions it ever bought
	freeAt   float64 // when the trader has done with the signal in hand
	lastLoss float64 // when a trade last lost; 0 when none did

	// The account guard: the highest the account was worth, and when it paused the entries. Nothing resumes them in a run.
	highest      float64
	valued       bool
	guardedSince float64

	// The day under way.
	day     *recorded.Day
	flats   market.Flats
	results []float64 // of its closed trades, in the order they closed
	result  float64   // of the day so far, in percent, each trade as the whole stake: what the rules go by
	entries int
	opened  float64 // what the account was worth as it began
}

// NewAccount is an account that trades with these settings, its orders filled as fills say.
func NewAccount(s *settings.Settings, fills Fills) (*Account, error) {
	taken, err := s.Rules()
	if err != nil {
		return nil, err
	}
	return &Account{settings: s, rules: taken, fills: fills, cash: s.Capital.Float()}, nil
}

// Trade trades a day with the signals that reached the trader on it, and gives what is kept of it.
func (a *Account) Trade(day *recorded.Day, events []Event) *Day {
	a.day, a.results, a.result, a.entries = day, nil, 0, 0
	a.fills.StartDay(day.Date.String())
	a.flats = market.Flats{}
	if rule := a.rules.Entry.News; rule != nil {
		a.flats = rule.Flats(a.rules.Entry.Releases, float64(day.Start), float64(day.End+recorded.Step))
	}
	made, noted, cash := a.Made, len(a.Signals), a.cash
	a.opened = a.standing()
	a.carryOver()

	waiting := slices.Clone(events)
	slices.SortStableFunc(waiting, byArrival)
	for len(waiting) > 0 {
		waiting = a.serve(waiting)
	}
	a.watch(float64(day.End))
	for _, one := range slices.Clone(a.held) {
		// A sale Saxo could not take goes on being tried, on the next day the turbo is quoted. Anything else that nothing
		// sold by the end of the day is sold at its last bid.
		if one.sale == nil {
			a.closeAtLast(one, "End of data (no quote)")
		}
	}
	kept := a.record(a.Made-made, a.Signals[noted:], cash)
	a.Days = append(a.Days, kept)
	return kept
}

// Finish ends the run: what is still to be sold was never quoted again while it lasted. It is closed at its last bid,
// said unresolved, and counted in the last day.
func (a *Account) Finish() {
	if len(a.held) == 0 || len(a.Days) == 0 {
		return
	}
	last := a.Days[len(a.Days)-1]
	made, cash := a.Made, a.cash
	for _, one := range slices.Clone(a.held) {
		one.flag(Unresolved)
		one.note("Never quoted again while the run lasted: what it would have sold for is not known")
		a.closeAtLast(one, "End of data (never quoted again)")
	}
	last.Trades += a.Made - made
	last.Profit = cents(last.Profit + a.cash - cash)
	last.Equity = cents(a.cash)
	last.Percent = a.made()
}

// made is the day's result. A trade counts as the whole stake in it, as WATA counts a day; but with orders sized to what
// the day may lose, it is what the account did, or a loss on half of it would read as one on all of it.
func (a *Account) made() float64 {
	if !a.rules.DayLimit.On || a.opened <= 0 {
		return a.result
	}
	return pynum.Round((a.standing()/a.opened-1)*100, 2)
}

// standing is what the account is worth between two days: its cash, and what it could not sell yet at its last bid.
func (a *Account) standing() float64 {
	value := a.cash
	for _, one := range a.held {
		value += float64(float64(one.units) * one.lastBid())
	}
	return value
}

// carryOver gives a position still to be sold its turbo's bars of the day; without any, it waits for a day that has
// some.
func (a *Account) carryOver() {
	for _, one := range a.held {
		if one.sale == nil {
			continue
		}
		one.orphan = true
		for series := range a.day.Turbos {
			if series.Turbo.ID == one.series.Turbo.ID {
				one.series, one.cursor, one.orphan = series, 0, false
				one.flag(Carried)
				break
			}
		}
	}
}

func (a *Account) record(trades int, signals []*Signal, cash float64) *Day {
	kept := &Day{
		Day: a.day.Date.String(), Status: Tested, Entries: a.entries, Trades: trades, Percent: a.made(),
		Profit: cents(a.cash - cash), Equity: cents(a.cash),
	}
	if a.rules.Entry.Guard.On() {
		// The day's value as the daily report records it, which the guard counts its highest from.
		a.value(a.cash)
	}
	if a.Quiet {
		return kept
	}
	kept.Fates = map[string]int{}
	for _, signal := range signals {
		kept.Fates[signal.Fate]++
	}
	kept.Long, kept.Short, kept.Minutes = len(a.day.Long), len(a.day.Short), a.day.Minutes()
	if first, last, any := a.day.Span(); any {
		kept.First, kept.Last = recorded.UTC(float64(first)), recorded.UTC(float64(last))
	}
	if share, known := a.recordedShare(); known {
		kept.Share, kept.Partial = &share, share < partialShare
	}
	return kept
}

// recordedShare is how much of the day's trading hours the recorder listened to.
func (a *Account) recordedShare() (float64, bool) {
	if a.day.Empty() {
		return 0, false
	}
	hours := &a.rules.Entry.Hours
	start, end := a.day.Date.At(hours.Start, 0, 0, hours.Zone), a.day.Date.Add(1).At(0, 0, 0, hours.Zone)
	if hours.End < 24 {
		end = a.day.Date.At(hours.End, 0, 0, hours.Zone)
	}
	return a.day.ListenedShare(recorded.Boundary(float64(start.Unix())), end.Unix())
}

// ── the trader ──

// serve gives the trader the next signal, or, when it is busy, what the web server's store kept for it meanwhile. It
// gives back those still to come.
func (a *Account) serve(coming []Event) []Event {
	if next := &coming[0]; next.ArrivedAt >= a.freeAt {
		a.watch(next.ArrivedAt)
		a.handle(next, next.ArrivedAt, coming[1:])
		return coming[1:]
	}
	free := a.freeAt
	count := slices.IndexFunc(coming, func(event Event) bool { return event.ArrivedAt > free })
	if count < 0 {
		count = len(coming)
	}
	read := kept(coming[:count])
	for i := range coming[:count] {
		event := &coming[i]
		newest := &read[slices.IndexFunc(read, func(one Event) bool { return one.Indice == event.Indice })]
		if newest.ID == event.ID {
			continue
		}
		a.watch(free)
		said := fmt.Sprintf("Not kept by the web server: the %s of the same moment was waiting", newest.Action)
		if newest.ArrivedAt > event.ArrivedAt {
			said = fmt.Sprintf("Replaced by a newer %s of its indice before the trader read it", newest.Action)
		}
		a.note(event, free, Ignored, Superseded, said)
	}
	for i := range read {
		decided := max(read[i].ArrivedAt, a.freeAt)
		a.watch(decided)
		a.handle(&read[i], decided, coming[count:])
	}
	return coming[count:]
}

// handle gives a signal to the trader, those to come after it being known: a newer one ends what waits.
func (a *Account) handle(event *Event, decided float64, coming []Event) {
	side, closing := closes(event.Action)
	switch {
	case Enters(event.Action):
		a.enter(event, decided, coming)
	case closing:
		a.closeSide(event, side, decided)
	default:
		a.note(event, decided, Ignored, UnknownAction, "No such action: "+event.Action)
		a.freeAt = decided
	}
}

// note keeps what became of a signal.
func (a *Account) note(event *Event, decided float64, fate, rule, reason string) *Signal {
	signal := &Signal{
		ID: event.ID, Day: a.day.Date.String(), Source: event.Source, Action: event.Action, Indice: event.Indice,
		Confidence: event.Confidence, ArrivedAt: recorded.UTC(event.ArrivedAt), DecidedAt: recorded.UTC(decided),
		Fate: fate, Rule: rule, Reason: reason, Detail: event.Detail,
	}
	if !a.Quiet {
		a.Signals = append(a.Signals, signal)
	}
	return signal
}

// refusal is what refuses an entry, by the trader's rules.
func (a *Account) refusal(event *Event, direction turbo.Direction, decided float64) *rules.Refusal {
	moment := rules.Moment{
		Now: decided, SignalAt: event.AlertAt, Direction: direction, Indice: event.Indice, Confidence: event.Confidence,
		Day: a.result, Results: a.results, Trades: a.entries, LastLoss: a.lastLoss, GuardedSince: a.guardedSince,
	}
	for _, one := range a.held {
		moment.Open = append(moment.Open, one.direction)
	}
	if a.rules.Entry.Guard.On() && a.guardedSince == 0 {
		moment.Value, moment.ValueKnown = a.worth(decided), true
		moment.Peak = a.value(moment.Value)
	}
	refused := a.rules.Entry.Check(&moment)
	if refused != nil && refused.Rule == rules.GuardedAccount && a.guardedSince == 0 {
		a.guardedSince = decided
	}
	return refused
}

// worth is the account's value: its cash, and its positions at the bid standing then.
func (a *Account) worth(moment float64) float64 {
	value, boundary := a.cash, recorded.Boundary(moment)
	for _, one := range a.held {
		bid := one.opened
		if quote, quoted := one.series.QuoteAt(boundary); quoted {
			bid = quote.Bid
		}
		value += float64(float64(one.units) * bid)
	}
	return value
}

// value notes what the account is worth, and gives the highest it was.
func (a *Account) value(worth float64) float64 {
	if !a.valued || worth > a.highest {
		a.highest, a.valued = worth, true
	}
	return a.highest
}

// enter is an entry: refused, failed, or a turbo bought.
func (a *Account) enter(event *Event, decided float64, coming []Event) {
	direction := turbo.Direction(event.Action)
	if refused := a.refusal(event, direction, decided); refused != nil {
		a.freeAt = decided
		reason := refused.Reason
		sold := a.sellOtherSide(event, direction.Other(), decided)
		if len(sold) > 0 {
			reason = rules.SoldOtherSide(reason, direction.Other(), len(sold), "")
		}
		a.note(event, decided, Refused, refused.Rule, reason).Sold = sold
		return
	}
	reserve := a.settings.ReservePercent.Float() > 0
	var sold []int
	chosenAt := decided
	if !reserve && len(a.held) > 0 {
		// Everything is sold first, and the new order is sized on what it gave.
		soldAt := decided + a.fills.OrderTime()
		a.watch(float64(recorded.Boundary(soldAt)))
		sold = a.closeAll(event, "All", slices.Clone(a.held), soldAt, decided)
		chosenAt = soldAt + a.settings.CloseWait.Float()
	}

	choice := choose(a.day, direction, recorded.Boundary(chosenAt), a.rules.Preference)
	purchase := purchase{decided: decided, chosenAt: chosenAt, left: chosenAt, choice: choice}
	if choice.failed == nil {
		purchase.scale = a.rules.Size.Scale(a.minuteOf(chosenAt), event.Confidence)
		choice.failed = a.order(&purchase, following(event, coming))
	}
	if failed := choice.failed; failed != nil {
		if reserve {
			// The entry failed, and the signal still turned the other way: what is held is sold.
			sold = append(sold, a.sellHeld(event, purchase.left)...)
		}
		if failed.rule == FundsRefused {
			failed.reason = fundsRefused(purchase.refusals, a.cash) // the cash said is what the sale above left
		}
		signal := a.note(event, decided, failed.fate, failed.rule, failed.reason)
		signal.Sold, signal.Looked, signal.Selection, signal.Refusals = sold, choice.looked(), choice.candidates, failed.refusals
		signal.Limit = purchase.limit
		a.freeAt = max(purchase.left, a.freeAt)
		return
	}
	bought := a.open(event, direction, &purchase)
	signal := a.note(event, decided, Executed, "", "")
	signal.TradeID, signal.Sold, signal.Looked, signal.Refusals = bought.id, sold, choice.looked(), purchase.refusals
	signal.Limit = purchase.limit
	a.freeAt = purchase.filledAt
	if !reserve {
		return
	}
	// With a cash reserve the new position comes first, then the others are sold.
	if soldAt := purchase.filledAt + a.fills.OrderTime(); len(a.held) > 1 {
		a.watch(float64(recorded.Boundary(soldAt)))
		others := slices.DeleteFunc(slices.Clone(a.held), func(one *position) bool { return one == bought })
		signal.Sold = append(signal.Sold, a.closeAll(event, "All", others, soldAt, purchase.filledAt)...)
		a.freeAt = soldAt
	}
}

func (a *Account) minuteOf(moment float64) int {
	local := pytime.FromTimestamp(moment, a.rules.Entry.Trading)
	return local.Hour()*60 + local.Minute()
}

// sellOtherSide sells the positions a refused entry turned against, when the settings say so and the signal itself
// stands. Never one of its own direction.
func (a *Account) sellOtherSide(event *Event, side turbo.Direction, decided float64) []int {
	if !a.settings.CloseOnRefusedEntry || len(a.heldOn(side)) == 0 ||
		!a.rules.Entry.SignalStands(decided, event.AlertAt, event.Indice, event.Confidence) {
		return nil
	}
	soldAt := decided + a.fills.OrderTime()
	a.watch(float64(recorded.Boundary(soldAt))) // the monitor goes on until the orders leave: it may have sold first
	return a.soldBy(soldAt, a.closeAll(event, string(side), a.heldOn(side), soldAt, decided))
}

// sellHeld sells everything held after an entry that failed at a moment.
func (a *Account) sellHeld(event *Event, failedAt float64) []int {
	if len(a.held) == 0 {
		return nil
	}
	soldAt := failedAt + a.fills.OrderTime()
	a.watch(float64(recorded.Boundary(soldAt)))
	return a.soldBy(soldAt, a.closeAll(event, "All", slices.Clone(a.held), soldAt, failedAt))
}

// soldBy keeps the trader busy until the sales it made are filled.
func (a *Account) soldBy(moment float64, sold []int) []int {
	if len(sold) > 0 {
		a.freeAt = moment
	}
	return sold
}

// closeSide is a signal that closes the positions of a side, or all of them.
func (a *Account) closeSide(event *Event, side turbo.Direction, decided float64) {
	soldAt := decided + a.fills.OrderTime()
	if len(a.heldOn(side)) > 0 {
		a.watch(float64(recorded.Boundary(soldAt)))
	}
	targets := a.heldOn(side)
	if len(targets) == 0 {
		a.note(event, decided, Ignored, "", "No open position to close")
		a.freeAt = decided
		return
	}
	scope := string(side)
	if side == "" {
		scope = "All"
	}
	sold := a.closeAll(event, scope, targets, soldAt, decided)
	a.note(event, decided, Closed, "", fmt.Sprintf("Closed %d position(s). Errors: 0", len(sold))).Sold = sold
	a.freeAt = soldAt
}

// heldOn are the positions of a side, all of them for "".
func (a *Account) heldOn(side turbo.Direction) []*position {
	return slices.DeleteFunc(slices.Clone(a.held), func(one *position) bool { return side != "" && one.direction != side })
}

func (a *Account) closeAll(event *Event, scope string, targets []*position, soldAt, left float64) []int {
	sold := make([]int, len(targets))
	for i, one := range targets {
		a.close(one, sale{reason: "Explicit Close (" + scope + ")", kind: Explicit, signal: event.ID, since: soldAt}, left)
		sold[i] = one.id
	}
	return sold
}

// ── a purchase ──

// failure is what an entry failed on.
type failure struct {
	fate, rule, reason string
	refusals           []RefusedOrder
}

// choice is the turbo an entry buys, or why there is none.
type choice struct {
	series     *recorded.Series
	bid, ask   float64
	candidates []Candidate // what the trader looked at
	failed     *failure
}

// choose is the turbo the trader would have bought at a boundary among those recorded then: Saxo's search is not kept,
// but the recorder kept its first twenty at every refresh, which are thus the first twenty of those alive.
func choose(day *recorded.Day, direction turbo.Direction, boundary int64, preference turbo.Preference) *choice {
	none := func(fate, rule, reason string, looked []Candidate) *choice {
		return &choice{candidates: looked, failed: &failure{fate: fate, rule: rule, reason: reason}}
	}
	turbos := day.Of(direction)
	if len(turbos) == 0 {
		return none(Unpriced, NoRecordedTurbo, fmt.Sprintf("No %s turbo was recorded that day", direction), []Candidate{})
	}
	if !day.Listened(boundary) {
		return none(Unpriced, RecordingGap, "The price recorder was not listening at that moment", []Candidate{})
	}
	looked := make([]*recorded.Series, 0, turbo.CandidateLimit)
	for _, one := range turbos { // already the nearest to their level first
		if one.Alive(boundary) {
			looked = append(looked, one)
		}
		if len(looked) == turbo.CandidateLimit {
			break
		}
	}
	if len(looked) == 0 {
		return none(Unpriced, NoRecordedTurbo, fmt.Sprintf("No %s turbo was recorded at that moment", direction), []Candidate{})
	}
	prices := make([]turbo.Prices, len(looked))
	candidates := make([]Candidate, len(looked))
	for i, one := range looked {
		candidates[i] = Candidate{ID: one.Turbo.ID, Symbol: one.Turbo.Symbol, Issuer: one.Turbo.Issuer, Level: one.Turbo.Level}
		place, quoted := one.At(boundary)
		if !quoted {
			continue
		}
		bar := &one.Bars[place]
		quote := recorded.Quote{Bid: bar.Open, Ask: bar.AskOpen}
		prices[i] = turbo.Prices{Bid: quote.Bid, HasBid: true, Ask: quote.Ask, HasAsk: quote.HasAsk(), DelayMinutes: int(bar.DelayMinutes)}
		candidates[i].Bid, candidates[i].InRange = &quote.Bid, preference.InRange(quote.Bid)
		if quote.HasAsk() {
			candidates[i].Ask = &quote.Ask
		}
	}
	place, missing := turbo.Choose(prices, preference)
	if missing != nil {
		switch missing.Shortage {
		case turbo.NoBid, turbo.Delayed:
			return none(Failed, NoMarket, "NoMarketAvailableException: "+missing.Reason, candidates)
		case turbo.NoMarket:
			return none(Failed, NoMarket, fmt.Sprintf("NoMarketAvailableException: No markets available for %s.", direction), candidates)
		case turbo.NoneInRange:
			return none(Failed, NoTurboInRange, "NoTurbosAvailableException: "+missing.Reason, candidates)
		}
		return none(Failed, NoTurboInSpread, "NoTurbosAvailableException: "+missing.Reason, candidates)
	}
	candidates[place].Chosen = true
	chosen := &prices[place]
	if !chosen.HasAsk {
		return none(Failed, NoAsk, "Invalid ask price: None", candidates)
	}
	if chosen.Ask <= 0 {
		return none(Failed, NoAsk, "Invalid ask price: "+pynum.Repr(chosen.Ask), candidates)
	}
	return &choice{series: looked[place], bid: chosen.Bid, ask: chosen.Ask, candidates: candidates}
}

func (c *choice) looked() *Looked {
	counted := &Looked{At: len(c.candidates)}
	for i := range c.candidates {
		if c.candidates[i].Bid != nil {
			counted.Quoted++
		}
		if c.candidates[i].InRange {
			counted.InRange++
		}
	}
	return counted
}

// purchase is an order on its way, tried again with fewer turbos when Saxo refuses it for funds.
type purchase struct {
	decided, chosenAt float64
	choice            *choice
	scale             float64

	left     float64 // when the last order left, or what failed ended
	filledAt float64
	units    int
	quote    recorded.Quote // standing at the fill
	price    float64
	priced   float64 // the quote that price was made from
	limit    *Limit  // of an order with one
	cost     float64 // without its commission
	fee      float64
	notes    []string
	flags    []string
	refusals []RefusedOrder
}

// order sends a purchase, and says what it failed on.
//
// It is sized on the ask standing as the turbo was chosen, and may cost more at the price it fills at: Saxo refuses an
// order the cash does not cover, and WATA sends it again with fewer turbos (rules.FundsRetry). One with a limit is sized on
// it, and waits for it until next comes.
func (a *Account) order(p *purchase, next *Event) *failure {
	if !a.rules.Limit.On() {
		return a.send(p, p.choice.ask, next)
	}
	p.limit = a.limited(p)
	failed := a.send(p, p.limit.Price, next)
	if failed == nil || failed.rule != entrylimit.NotReached || p.limit.Ended != entrylimit.RanOut || a.rules.Limit.Unfilled != entrylimit.Market {
		return failed
	}
	// The wait is over: at the market, on the ask standing now.
	p.limit.Then = entrylimit.Market
	quote, quoted := p.choice.series.QuoteAt(recorded.Boundary(p.left))
	if !quoted || !quote.HasAsk() {
		return &failure{fate: Failed, rule: OrderRejected, reason: failed.reason + "; not quoted when a market order was to follow", refusals: p.refusals}
	}
	return a.send(p, quote.Ask, next)
}

// send sends a purchase sized on an ask, or on the limit it may not pass.
func (a *Account) send(p *purchase, ask float64, next *Event) *failure {
	waits := p.limit != nil && p.limit.Then == ""
	left := a.left(p)
	paid, held := a.units(p, ask, left)
	if paid <= 0 {
		return &failure{fate: Failed, rule: InsufficientFunds,
			reason: "InsufficientFundsException: Insufficient funds @ " + pynum.Repr(ask)}
	}
	if held <= 0 {
		return &failure{fate: Failed, rule: rules.NoRoomToday, reason: rules.KindNoRoom + ": " + a.rules.DayLimit.NoRoom(left, ask)}
	}
	p.units = held
	retry := a.rules.Retry
	leftAsk := ask
	if waits {
		leftAsk = p.choice.ask
	}
	for {
		p.filledAt = p.left + a.fills.OrderTime()
		filled := a.fill(p, leftAsk)
		p.left = p.filledAt
		if !filled {
			return &failure{fate: Failed, rule: OrderRejected,
				reason: "Order rejected: the turbo was not quoted when the order arrived", refusals: p.refusals}
		}
		price := p.price
		if waits {
			price = ask // what an order with a limit may cost
		}
		p.cost = float64(float64(p.units) * price)
		p.fee = a.commission(p.cost)
		if p.cost+p.fee <= a.cash+1e-9 {
			break
		}
		p.refusals = append(p.refusals, RefusedOrder{p.units, price, p.cost + p.fee})
		attempt, fewer := len(p.refusals), 0
		if retry.On() && attempt <= retry.Retries {
			_, sized := a.units(p, rules.SizingAsk(ask, retry.Margin(attempt)), left)
			fewer = rules.NextAmount(p.units, sized)
		}
		if fewer <= 0 {
			failed := &failure{fate: Failed, rule: FundsRefused}
			if attempt > 1 {
				failed.refusals = p.refusals
			}
			return failed
		}
		// Saxo's refusal came back as the order would have been filled: the next one leaves then, on the ask standing then.
		p.units, leftAsk = fewer, p.quote.Ask
	}
	if waits {
		if failed := a.await(p, next); failed != nil {
			return failed
		}
	}
	if len(p.refusals) > 0 {
		p.notes = slices.Insert(p.notes, 0, boughtAfter(p.refusals, a.cash, retry.Margin(len(p.refusals))))
	}
	if held < paid {
		p.notes = slices.Insert(p.notes, 0, rules.Smaller(held, paid, left))
	}
	return nil
}

// units are how many turbos an order buys at an ask: what the funds pay for, and how many of them the day's limit holds it
// to, given what the day may still lose.
func (a *Account) units(p *purchase, ask, left float64) (paid, held int) {
	paid = a.rules.Size.Units(a.cash, ask, p.scale)
	if !a.rules.DayLimit.On {
		return paid, paid
	}
	return paid, min(paid, a.rules.DayLimit.Most(left, ask))
}

// left is what the day may still lose as an order is sized. All was sold before it, unless cash is kept aside: what is held
// is then sold after it.
func (a *Account) left(p *purchase) float64 {
	worth := a.cash
	if a.settings.ReservePercent.Float() > 0 {
		worth = a.worth(p.chosenAt)
	}
	return a.rules.DayLimit.Left(worth, a.opened)
}

func (a *Account) commission(amount float64) float64 {
	return a.settings.CommissionPerOrder.Float() + amount*a.settings.CommissionPercent.Float()/100
}

// fundsRefused says why an entry failed when Saxo refused each of its orders for funds.
func fundsRefused(orders []RefusedOrder, cash float64) string {
	tried := make([]string, len(orders))
	for i, one := range orders {
		tried[i] = fmt.Sprintf("%d turbos at %s cost %.2f", one.Units, pynum.General(one.Price, 6), one.Cost)
	}
	if len(orders) == 1 {
		return fmt.Sprintf("Order rejected: %s, the account held %.2f [InsufficientFunds]", tried[0], cash)
	}
	return fmt.Sprintf("Order rejected %d times for funds, the account holding %.2f: %s [InsufficientFunds]", len(orders), cash,
		strings.Join(tried, ", then "))
}

// boughtAfter is the note of a trade bought once Saxo had refused its first orders for funds.
func boughtAfter(orders []RefusedOrder, cash, margin float64) string {
	tried := make([]string, len(orders))
	for i, one := range orders {
		tried[i] = fmt.Sprintf("%d turbos at %s (%s €)", one.Units, pynum.General(one.Price, 6), pynum.Grouped(one.Cost, 2))
	}
	return fmt.Sprintf("Bought at attempt %d: Saxo refused %s for funds, the account holding %s €; sized again %s %% above the ask",
		len(orders)+1, strings.Join(tried, ", then "), pynum.Grouped(cash, 2), pynum.General(margin, 6))
}

// open takes the position a purchase gave.
func (a *Account) open(event *Event, direction turbo.Direction, p *purchase) *position {
	a.cash -= p.cost + p.fee
	a.entries++
	a.bought++
	bought := &position{
		id: a.bought, direction: direction, series: p.choice.series, units: p.units, opened: p.price, openedAt: p.filledAt,
		cost: p.cost + p.fee, fee: p.fee, signal: event.ID, confidence: event.Confidence,
		scale: cents(p.scale * 100), dayBefore: a.result,
		entry: Entry{
			DecidedAt: recorded.UTC(p.decided), SelectedAt: recorded.UTC(p.chosenAt), FilledAt: recorded.UTC(p.filledAt),
			OpenedAt: p.filledAt, Ask: p.quote.Ask, Bid: p.quote.Bid, SelectedAsk: p.choice.ask, SelectedBid: p.choice.bid,
			Price: p.price, AssetPrice: a.assetAt(p.filledAt), Candidates: p.choice.candidates, Refusals: p.refusals, Limit: p.limit,
		},
		cursor: p.choice.series.From(recorded.Boundary(p.filledAt)), notes: p.notes, flags: p.flags,
	}
	a.held = append(a.held, bought)
	return bought
}

// assetAt is the price of the run's asset at a moment, noted beside a trade.
func (a *Account) assetAt(moment float64) *float64 {
	if a.day.Asset != nil {
		if price, known := a.day.Asset.At(moment); known {
			return &price
		}
	}
	return nil
}
