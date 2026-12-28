package trader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

// entry is a signal to open a position, on its way to an order.
type entry struct {
	signal     *pyjson.Object
	id         string
	direction  turbo.Direction
	indice     string
	confidence *float64
	// log takes what the checks and the purchase say; that of a rehearsal keeps nothing.
	log *slog.Logger

	underlying any  // Saxo's number of the index
	flat       bool // nothing was held as the entry was checked

	message        *message.Trade
	began, checked time.Time
}

func entryOf(signal *pyjson.Object, log *slog.Logger) *entry {
	return &entry{
		signal: signal, id: signal.Text("signal_uuid"), direction: turbo.Direction(signal.Text("action")), indice: signal.Text("indice"),
		confidence: confidenceOf(signal), log: log, message: message.NewTrade(signal, log), began: pytime.Now(),
	}
}

// moment is one of the signal's, as the web server writes it: to the second, in UTC.
func (e *entry) moment(key string) (time.Time, error) {
	return pytime.Strptime(e.signal.Text(key), "%Y-%m-%dT%H:%M:%SZ")
}

// refused says a refusal in the log, and gives it as an error: nil for none.
func (e *entry) refused(no *rules.Refusal) error {
	if no == nil {
		return nil
	}
	return e.said(no, slog.LevelInfo, no.Reason)
}

// said does it with a line of its own.
func (e *entry) said(no *rules.Refusal, level slog.Level, line string) error {
	if no == nil {
		return nil
	}
	e.log.Log(context.Background(), level, line)
	return no
}

// enter handles a signal to open a position, from its checks to what is said of it.
func (t *trader) enter(ctx context.Context, signal *pyjson.Object) error {
	e := entryOf(signal, t.base)
	bought, err := t.trade(ctx, e)
	if err != nil {
		return t.notTraded(ctx, e, err)
	}
	// Written down before it is said: the trade is made, whatever becomes of the message.
	t.journal.record(signal, executed, "", bought.position.ID, bought.orderID)
	if err := t.say(ctx, e.message.String()); err != nil {
		return err
	}
	t.log.Info(fmt.Sprintf("Trade %s executed — Order %s, Position %s", e.direction, bought.orderID, bought.position.ID))
	return nil
}

func (t *trader) trade(ctx context.Context, e *entry) (*purchase, error) {
	for _, one := range t.checks.all() {
		if err := one.run(ctx, e); err != nil {
			return nil, err
		}
	}
	e.checked = pytime.Now()
	bought, err := t.turn(ctx, e)
	if err != nil {
		return nil, err
	}
	stop := t.buyer.protect(ctx, bought)
	t.tell(e, bought, stop)
	return bought, nil
}

// turn sells what is held and buys. The sale goes first, and the order is sized on its proceeds; with cash kept aside
// (reserve_cash_percent), the purchase does, and what was held is sold after it.
func (t *trader) turn(ctx context.Context, e *entry) (*purchase, error) {
	defer t.balance.moved() // whatever was sent
	if t.settings.size.ReservePercent.Float() > 0 {
		return t.buyThenSell(ctx, e)
	}
	closing, err := t.sales.Close(ctx, broker.Which{}, true)
	if err != nil {
		return nil, err
	}
	if closing.Unread != nil { // what is held stays held for now: nothing is bought beside it
		return nil, &unheard{closing.Unread, t.handOver(ctx, closing)}
	}
	t.broker.WaitClosed(ctx, slices.Concat(closing.Sold, closing.Elsewhere))
	if !t.balance.stands(e.flat && nothing(closing)) {
		t.balance.forget()
	}
	e.message.Section("Pre-Trade Closure", summary(closing, t.handOver(ctx, closing)))
	return t.buyer.buy(ctx, e)
}

func (t *trader) buyThenSell(ctx context.Context, e *entry) (*purchase, error) {
	if !t.balance.stands(e.flat) {
		t.balance.forget()
	}
	bought, err := t.buyer.buy(ctx, e)
	which, title := broker.Which{}, "Closure Without Entry"
	if err == nil {
		which.But, title = bought.position.ID, "Post-Trade Closure"
	}
	// What is held is sold even when nothing could be bought: the signal turned the other way.
	closing, wrong := t.sales.Close(ctx, which, true)
	if wrong == nil {
		t.balance.forget()
		e.message.Section(title, summary(closing, t.handOver(ctx, closing)))
	} else if err == nil {
		return nil, wrong
	} else {
		t.log.Error("The positions held could not be sold after the entry failed: " + wrong.Error())
		e.message.Section(title, "FAILED: "+broker.Words(wrong))
	}
	return bought, err
}

// tell writes in the message of an entry what was bought, and what it took.
func (t *trader) tell(e *entry, p *purchase, stop string) {
	e.message.Chosen(message.Turbo{
		Description: p.turbo.Description, Symbol: p.turbo.Symbol, Currency: p.turbo.Currency, Ask: figure(p.turbo.Ask), AskTime: p.turbo.AskTime,
		CostBuy: p.turbo.CostBuy, CostSell: p.turbo.CostSell,
	})
	base := p.position.Raw.In("PositionBase")
	shown := p.position.Raw.In("DisplayAndFormat")
	e.message.Opened(message.Position{
		Instrument: shown.Get("Description"), Currency: shown.Get("Currency"), OpenPrice: base.Get("OpenPrice"), Amount: base.Get("Amount"),
		Total: p.total(), OpenedAt: base.Get("ExecutionTimeOpen"), ID: p.position.Raw.Get("PositionId"), Order: p.orderID, OrderCost: p.turbo.CostBuy,
	})
	if stop != "" {
		e.message.Section("Protective Stop", stop)
	}
	e.message.Values("Execution Timing", e.took(p))
	scale := "Scale: " + pynum.Repr(p.scale) + "%"
	if e.confidence != nil {
		scale += " (confidence: " + pytext.Str(e.signal.Get("confidence")) + ")"
	}
	if p.held != "" {
		scale += "\n" + p.held
	}
	e.message.Section("Position Sizing", scale)
	if len(p.refused) > 0 {
		var units []string
		for _, one := range p.refused {
			units = append(units, fmt.Sprint(one))
		}
		e.message.Section("Refused for funds", fmt.Sprintf("Saxo refused %s turbos for funds: %d bought at attempt %d",
			strings.Join(units, ", then "), p.units, len(p.refused)+1))
	}
}

// took is how long each part of the signal's way was, as its message shows it.
func (e *entry) took(p *purchase) *pyjson.Object {
	between := func(key string, until time.Time) string {
		since, is := momentIn(e.signal, key)
		if !is || until.IsZero() {
			return "N/A"
		}
		return milliseconds(until.Sub(since))
	}
	received, _ := momentIn(e.signal, "received_timestamp")
	confirmed := p.marks.at(positionConfirmed)
	return pyjson.Obj(
		"api", pyjson.Obj("signal_to_received", between("signal_timestamp", received), "alert_to_received", between("alert_timestamp", received)),
		"trader", pyjson.Obj(
			"received_to_handle", between("received_timestamp", e.began), "rule_check", milliseconds(e.checked.Sub(e.began)),
			"execution_details", p.marks.summary(),
		),
		"signal_to_position", between("signal_timestamp", confirmed), "received_to_position", between("received_timestamp", confirmed),
	)
}

func milliseconds(long time.Duration) string { return pynum.Fixed(long.Seconds()*1000, 0) + "ms" }

// figure is a number of Saxo's as the messages show it, nil when it gave none.
func figure(of saxo.Figure) any {
	if !of.Known {
		return nil
	}
	return of.Number
}

// notTraded handles an entry that bought nothing, or whose purchase could not be followed: it is written down and said by
// what stopped it. An error it gives back is one nobody here knows what to do with.
func (t *trader) notTraded(ctx context.Context, e *entry, err error) error {
	if no := refusalIn(err); no != nil {
		t.log.Warn("Rule violation: " + no.Reason)
		reason, say := no.Reason, ""
		if t.settings.sellsWhenRefused {
			// The sale first: the console reads as this signal's the sales sent until its line of the journal.
			reason, say = t.sellOtherSide(ctx, e, reason)
		}
		t.journal.record(e.signal, refused, reason, "", "")
		if say == "" { // a refusal is not said, only a sale made for one
			return nil
		}
		return t.say(ctx, say)
	}
	critical := func(said string) { t.log.Log(ctx, logging.LevelCritical, said) }
	switch kind := broker.Kind(err); kind {
	case "NoMarketAvailableException", "NoTurbosAvailableException", saxo.KindFundsShort, saxo.KindNotSent,
		rules.KindNoRoom, noStartKind:
		t.log.Warn(fmt.Sprintf("Trade setup issue (%s): %s", kind, err))
		t.journal.record(e.signal, failed, broker.Words(err), "", "")
		e.message.Failed(kind, err)
		return t.say(ctx, e.message.String())
	case saxo.KindOrderRefused:
		t.log.Error("Order rejected: " + err.Error())
		t.journal.record(e.signal, failed, "Order rejected: "+err.Error(), "", "")
		e.message.OrderRefused(err, refusalOf(err))
		return t.say(ctx, e.message.String())
	case notFoundKind:
		critical("Position not found after order: " + err.Error())
		// With the order's id: the console finds by it the signal behind an order that gave no position.
		t.journal.record(e.signal, failed, broker.Words(err), "", orderBehind(err))
		e.message.PositionNotFound(err)
	case unwrittenKind:
		critical("DB error during trade: " + err.Error())
		t.journal.record(e.signal, failed, broker.Words(err), "", "")
		e.message.NotRecorded(err, unwrittenOperation, orderBehind(err))
	default:
		return err
	}
	if told := t.say(ctx, e.message.String()); told != nil {
		return told
	}
	return err
}

// refusalOf is an order that Saxo refused, as the trade's message shows it.
func refusalOf(err error) message.Refusal {
	of, is := errors.AsType[*saxo.OrderRefusal](err)
	if !is {
		return message.Refusal{}
	}
	code, reason := saxo.Parts(of.Answer())
	return message.Refusal{Status: of.Status, Answer: of.Answer(), Code: code, Reason: reason, Order: of.Order}
}

// sellOtherSide sells the positions held against an entry that is refused, as the entry would have before it bought: the
// strategy turned against them. Only when the signal itself is to be believed, and never a position of its own direction.
// It gives what the journal says of the signal, the refusal alone when nothing was to be sold, and what to say, "" for
// nothing. The signal stays refused, whatever becomes of the sale.
func (t *trader) sellOtherSide(ctx context.Context, e *entry, refusal string) (reason, say string) {
	side := otherSide(e.direction)
	open, err := t.checks.rows.OpenPositions(ctx)
	if err != nil {
		t.log.Error(fmt.Sprintf("Could not tell whether a %s position is held against the refused %s: %s", side, e.direction, err))
		return refusal, ""
	}
	held := false
	for _, one := range open {
		held = held || one.Direction == string(side)
	}
	if !held || !t.checks.stands(ctx, e) {
		return refusal, ""
	}
	closing, err := t.sales.Close(ctx, broker.Which{Direction: string(side)}, true)
	// Sold or not, cash may have moved: the balance is read again, and none read before stands.
	t.balance.forget()
	t.balance.moved()
	shown := func(reason string) string { return strings.ToUpper(string(e.direction)) + " refused: " + reason }
	if err != nil {
		t.log.Error(fmt.Sprintf("The %s position held against the refused %s could not be sold: %s", side, e.direction, err))
		reason = rules.OtherSideNotSold(refusal, side, broker.Words(err))
		return reason, shown(reason)
	}
	unsold := t.handOver(ctx, closing)
	if unsold == "" && closing.Failed > 0 {
		unsold = fmt.Sprintf("Errors: %d", closing.Failed)
	}
	if len(closing.Sold) == 0 && unsold == "" {
		return refusal, "" // sold meanwhile by the position monitor, or not at Saxo any more, which the reconciliation settles
	}
	reason = rules.SoldOtherSide(refusal, side, len(closing.Sold), unsold)
	t.log.Info(fmt.Sprintf("Refused %s: %s", e.direction, reason))
	return reason, shown(reason)
}

// unheard is an entry given up because Saxo did not say what it holds, with what became of the positions to sell before it.
type unheard struct {
	cause  error
	unsold string
}

func (u *unheard) Kind() string  { return broker.Kind(u.cause) }
func (u *unheard) Unwrap() error { return u.cause }
func (u *unheard) Error() string {
	if u.unsold == "" {
		return u.cause.Error()
	}
	return strings.TrimRight(u.cause.Error(), ".") + ". " + u.unsold
}

// handOver gives the position monitor what a closing could not sell: it keeps those positions to be sold until Saxo no
// longer lists them, which the trader, one signal after the other, cannot wait for. It gives what to say of them, "" when
// all was sold.
func (t *trader) handOver(ctx context.Context, closing *broker.Closing) string {
	var said []string
	for _, one := range closing.Unsold {
		handed := "NOT handed to the position monitor"
		if t.hand(ctx, one.PositionID, one.Reason) {
			handed = "handed to the position monitor"
		}
		said = append(said, fmt.Sprintf("%s (%s), %s", one.PositionID, one.Why, handed))
	}
	if len(said) == 0 {
		return ""
	}
	return "Not sold: " + strings.Join(said, "; ") + "."
}

func summary(closing *broker.Closing, unsold string) string {
	said := fmt.Sprintf("Closed existing positions. Initiated: %d, Errors: %d", len(closing.Sold), closing.Failed)
	if len(closing.Elsewhere) > 0 {
		said += "\n" + soldElsewhere(closing)
	}
	if unsold != "" {
		said += "\n" + unsold
	}
	return said
}

func soldElsewhere(closing *broker.Closing) string {
	return "Being sold by the position monitor already: " + strings.Join(closing.Elsewhere, ", ")
}

// nothing says whether a closing found nothing to sell.
func nothing(closing *broker.Closing) bool {
	return len(closing.Sold) == 0 && closing.Failed == 0 && len(closing.Unsold) == 0 && len(closing.NotListed) == 0 && len(closing.Elsewhere) == 0
}
