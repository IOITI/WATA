// Package ledger says what each of WATA's real trades lost between its signal and its fills, from what the services
// recorded of it and the quotes the price recorder kept of its turbo:
//
//   - its times: the signal's way to WATA, WATA's decision, Saxo's acceptance and its fill; and for its sale, the attempts
//     from the first one to the one Saxo took;
//   - its costs, in points of its result, a cost being positive: the delay (how much dearer the turbo's ask was when the
//     purchase left than when the signal was raised), the entry's slippage (paid above the ask the order was sized on, a
//     quote up to 30 seconds old where Saxo fills at its live price) and the exit's (sold under the price the sale was
//     decided on, over the price paid). The spread of the quote when the purchase left is in the result already, and is
//     shown apart.
//
// It is the console's only: no backtest knows of it.
package ledger

import (
	"cmp"
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/trades"
)

const (
	usualDays = 92 // read when none are asked: as many as the measure of the orders reads
	mostDays  = 366
)

// Where a trade's signal came from, and what its sale was decided on.
const (
	tradingView  = "TradingView"
	byEngine     = "WATA's engine"
	unknown      = "Not known"
	onSaxosQuote = "Saxo's quote"
	onTheIndex   = "The index between quotes"
)

// Trade is what a closed position took and cost. A pointer is nil where it is not known.
type Trade struct {
	ID                                             string
	Direction, Name                                *string
	Opened, Closed                                 *time.Time
	Result                                         *float64 // in percent
	Exit                                           string   // the group of its close reason (trades.ExitGroup)
	Source                                         string
	DecidedOn                                      *string
	SignalToReceived, ReceivedToOrder              *float64 // in seconds
	OrderToAccepted, AcceptedToFill                *float64
	SaleAttempts, SaleToFill                       *float64
	Delay, EntrySlippage, ExitSlippage, Spread     *float64 // in points of the result
	PricePaid, AskDecided, PriceSold, PriceDecided *float64
	Cost                                           *float64 // what is known of the three costs, together
}

// Read gives the ledger of the positions opened on some days of a zone, both ends included: the last 92 days to today
// where they are not given, a year at most. A period that is not one is refused.
func Read(ctx context.Context, db *postgres.DB, zone *time.Location, from, to *pytime.Date) (*Ledger, error) {
	last := pytime.DateOf(time.Now().In(zone))
	if to != nil {
		last = *to
	}
	first := last.Add(1 - usualDays)
	if from != nil {
		first = *from
	}
	if last.Before(first) || last.Sub(first) >= mostDays {
		return nil, refuse.Invalidf("A period of a year at most, its first day before its last")
	}
	rows, err := read(ctx, db, first.Localize(0, 0, 0, zone), last.Add(1).Localize(0, 0, 0, zone))
	if err != nil {
		return nil, err
	}
	return &Ledger{From: first, To: last, Trades: rows.trades()}, nil
}

func (r *recorded) trades() []Trade {
	alerts, bars := latest(r.alerts), latest(r.bars)
	quotes := make(map[string]quote, len(r.quotes))
	for _, one := range r.quotes {
		quotes[one.Key] = one
	}
	all := make([]Trade, len(r.positions))
	for i := range r.positions {
		p := &r.positions[i]
		var closed, alert *time.Time
		if p.Signal != nil {
			closed, alert = bars[*p.Signal], alerts[*p.Signal]
		}
		all[i] = p.trade(closed, alert, quotes[p.atSignal()], quotes[p.atPurchase()])
	}
	return all
}

func latest(moments []moment) map[string]*time.Time {
	by := make(map[string]*time.Time, len(moments))
	for _, one := range moments {
		if one.Signal != nil && one.At != nil {
			by[*one.Signal] = one.At
		}
	}
	return by
}

// trade measures a position: closed is when its signal's bar did, for the engine's; alert when its alert fired.
func (p *position) trade(closed, alert *time.Time, atSignal, atPurchase quote) Trade {
	source, raised := unknown, alert
	switch {
	case closed != nil:
		source, raised = byEngine, closed
	case alert != nil:
		source = tradingView
	}
	paid, sold, asked := finite(p.Paid), finite(p.Sold), finite(p.Asked)
	askThen, askNow, bidNow := finite(atSignal.Ask), finite(atPurchase.Ask), finite(atPurchase.Bid)
	decided, on := p.decided()
	t := Trade{
		ID: p.ID, Direction: p.Direction, Name: p.Name, Opened: p.Opened, Closed: p.Closed, Result: finite(p.Result),
		Exit: trades.ExitGroup(orEmpty(p.Reason)), Source: source, DecidedOn: on,
		SignalToReceived: seconds(p.Received, raised), ReceivedToOrder: seconds(p.BuySent, p.Received), OrderToAccepted: seconds(p.BuyAccepted, p.BuySent),
		// Saxo's clock against WATA's: they are two.
		AcceptedToFill: seconds(p.Opened, p.BuyAccepted), SaleAttempts: seconds(p.Sale, p.FirstSale), SaleToFill: seconds(p.Closed, p.Sale),
		Delay: over(askNow, askThen, askThen), EntrySlippage: over(paid, asked, asked), ExitSlippage: over(decided, sold, paid), Spread: over(askNow, bidNow, askNow),
		PricePaid: paid, AskDecided: asked, PriceSold: sold, PriceDecided: decided,
	}
	var known []float64
	for _, cost := range []*float64{t.Delay, t.EntrySlippage, t.ExitSlippage} {
		if cost != nil {
			known = append(known, *cost)
		}
	}
	if len(known) > 0 {
		t.Cost = new(pynum.Round(pynum.Sum(known), 3))
	}
	return t
}

// estimated is how the reason of a sale decided between Saxo's quotes says the bid estimated from the index, then Saxo's:
// "<exit>; US100 between quotes: <estimate> from <Saxo's bid>, <age> s".
var estimated = regexp.MustCompile(`between quotes: (-?[0-9.]+) from (-?[0-9.]+)`)

// decided is the price the sale was decided on, and what gave it: the index's estimate when the reason says so, else the
// bid of Saxo's that WATA saw.
func (p *position) decided() (price *float64, on *string) {
	reason := cmp.Or(orEmpty(p.SaleReason), orEmpty(p.Reason))
	if found := estimated.FindStringSubmatch(reason); found != nil {
		if read, err := strconv.ParseFloat(found[1], 64); err == nil {
			price = finite(&read)
		}
		return price, new(onTheIndex)
	}
	if price = finite(p.SaleSeen); price != nil {
		on = new(onSaxosQuote)
	}
	return price, on
}

func orEmpty(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func finite(x *float64) *float64 {
	if x == nil || math.IsNaN(*x) || math.IsInf(*x, 0) {
		return nil
	}
	return x
}

func seconds(later, earlier *time.Time) *float64 {
	if later == nil || earlier == nil {
		return nil
	}
	return new(pynum.Round(pytime.Seconds(later.Sub(*earlier)), 3))
}

// over is how far a price is above another, in percent of a whole.
func over(price, other, whole *float64) *float64 {
	if price == nil || other == nil || whole == nil || *whole <= 0 {
		return nil
	}
	return new(pynum.Round(100*(*price-*other)/(*whole), 3))
}

// Ledger is what the trades of a period took and cost.
type Ledger struct {
	From, To pytime.Date
	Trades   []Trade
}

// measure is one of the ledger's, under the name the pages read it by.
type measure struct {
	name string
	of   func(*Trade) *float64
}

var (
	result = measure{"result_percent", func(t *Trade) *float64 { return t.Result }}
	cost   = measure{"cost_percent", func(t *Trade) *float64 { return t.Cost }}
	toWATA = measure{"signal_to_received", func(t *Trade) *float64 { return t.SignalToReceived }}
	entry  = measure{"entry_slippage_percent", func(t *Trade) *float64 { return t.EntrySlippage }}
	exit   = measure{"exit_slippage_percent", func(t *Trade) *float64 { return t.ExitSlippage }}
	spread = measure{"spread_percent", func(t *Trade) *float64 { return t.Spread }}

	times = []measure{
		toWATA,
		{"received_to_order", func(t *Trade) *float64 { return t.ReceivedToOrder }},
		{"order_to_accepted", func(t *Trade) *float64 { return t.OrderToAccepted }},
		{"accepted_to_fill", func(t *Trade) *float64 { return t.AcceptedToFill }},
		{"sale_attempts", func(t *Trade) *float64 { return t.SaleAttempts }},
		{"sale_to_fill", func(t *Trade) *float64 { return t.SaleToFill }},
	}
	costs = []measure{{"delay_percent", func(t *Trade) *float64 { return t.Delay }}, entry, exit}
)

// figures are a measure's over some trades, those it is not known of left out.
func figures(some []*Trade, m measure) *pyjson.Object {
	var kept []float64
	for _, t := range some {
		if value := m.of(t); value != nil {
			kept = append(kept, *value)
		}
	}
	if len(kept) == 0 {
		return pyjson.Obj("count", 0, "median", nil, "mean", nil, "p90", nil, "sum", nil)
	}
	slices.SortStableFunc(kept, cmp.Compare[float64])
	n := len(kept)
	return pyjson.Obj("count", n, "median", pynum.Round(pynum.MedianSorted(kept), 3), "mean", pynum.Round(pynum.Mean(kept), 3),
		"p90", pynum.Round(kept[min(n-1, int(math.Ceil(0.9*float64(n)))-1)], 3), "sum", pynum.Round(pynum.Sum(kept), 3))
}

// Object is how the pages read it: the trades one by one, then their figures in all, by what sold them, by what an exit was
// decided on and by where their signals came from.
func (l *Ledger) Object() *pyjson.Object {
	all := make([]*Trade, len(l.Trades))
	for i := range l.Trades {
		all[i] = &l.Trades[i]
	}
	each := make([]*pyjson.Object, len(all))
	for i, t := range all {
		each[i] = t.Object()
	}
	summary := pyjson.Obj("trades", len(all))
	for _, m := range slices.Concat(times, costs, []measure{spread, cost, result}) {
		summary.Set(m.name, figures(all, m))
	}
	decided := slices.DeleteFunc(slices.Clone(all), func(t *Trade) bool { return t.DecidedOn == nil })
	return pyjson.Obj(
		"from", l.From.String(), "to", l.To.String(), "trades", each, "summary", summary,
		"by_exit", by(all, func(t *Trade) string { return t.Exit }),
		"by_decided_on", by(decided, func(t *Trade) string { return *t.DecidedOn }),
		"by_source", by(all, func(t *Trade) string { return t.Source }),
	)
}

// by gives the figures of the trades that have something in common, the most numerous first.
func by(some []*Trade, of func(*Trade) string) []*pyjson.Object {
	var names []string
	groups := map[string][]*Trade{}
	for _, t := range some {
		name := of(t)
		if groups[name] == nil {
			names = append(names, name)
		}
		groups[name] = append(groups[name], t)
	}
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(len(groups[b]), len(groups[a])) })
	rows := make([]*pyjson.Object, len(names))
	for i, name := range names {
		rows[i] = pyjson.Obj("group", name, "trades", len(groups[name]))
		for _, m := range []measure{result, cost, toWATA, entry, exit} {
			rows[i].Set(m.name, figures(groups[name], m))
		}
	}
	return rows
}

// Object is how the pages read a trade.
func (t *Trade) Object() *pyjson.Object {
	o := pyjson.Obj(
		"position_id", t.ID, "action", pyjson.OrNull(t.Direction), "instrument_name", pyjson.OrNull(t.Name),
		"opened_at", pyjson.OrNull(t.Opened), "closed_at", pyjson.OrNull(t.Closed), "result_percent", pyjson.OrNull(t.Result),
		"exit_group", t.Exit, "source", t.Source, "decided_on", pyjson.OrNull(t.DecidedOn),
	)
	for _, m := range slices.Concat(times, costs, []measure{spread}) {
		o.Set(m.name, pyjson.OrNull(m.of(t)))
	}
	return o.Set("price_paid", pyjson.OrNull(t.PricePaid)).Set("ask_decided", pyjson.OrNull(t.AskDecided)).
		Set("price_sold", pyjson.OrNull(t.PriceSold)).Set("price_decided", pyjson.OrNull(t.PriceDecided)).Set("cost_percent", pyjson.OrNull(t.Cost))
}
