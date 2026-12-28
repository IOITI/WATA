package trader

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

// turbos are where the one to buy comes from: the watchlist manager, which keeps the best of each direction ready, then a
// search at Saxo (finder.Finder).
type turbos interface {
	Find(ctx context.Context, s finder.Search) (*pyjson.Object, error)
	Details(ctx context.Context, uic int, assetType string) (*pyjson.Object, error)
}

// shortlist are the turbos chosen beforehand (watchlist).
type shortlist interface {
	// best is the one to buy now, nil when there is none.
	best(ctx context.Context, underlying any, direction turbo.Direction, log *slog.Logger) (*pyjson.Object, error)
}

// bought are the rows of a purchase (postgres.DB).
type bought interface {
	RecordOrder(ctx context.Context, o postgres.Order) error
	RecordPosition(ctx context.Context, p postgres.Position) error
	KeepStop(ctx context.Context, positionID, orderID string) error
}

// buyer buys a turbo for an entry that passed its checks.
type buyer struct {
	log       *slog.Logger
	settings  *settings
	stop      stop
	broker    *broker.Broker
	records   *broker.Records
	turbos    turbos
	watchlist shortlist
	balance   *balance
	loss      *dayLoss
	rows      bought
	timings   string // the folder of the logs, where how long each purchase took is kept
}

// purchase is a turbo that was bought.
type purchase struct {
	direction turbo.Direction
	turbo     finder.Turbo
	units     int
	orderID   string
	position  saxo.Position
	scale     float64
	refused   []int  // the sizes of the orders Saxo refused for funds before
	held      string // that it is smaller than the cash would have paid for, held to the day's limit, "" when it is not
	marks     marks
}

// means are what an order is sized on: the cash there is, and what the day may still lose, nil where orders are not sized
// to it.
type means struct {
	cash float64
	left *float64
}

// total is what the position cost: nothing when Saxo leaves out its size or its price.
func (p *purchase) total() pynum.Number {
	amount, price := p.position.Amount, p.position.OpenPrice
	if !amount.Known {
		amount.Number = pynum.Whole(0)
	}
	if !price.Known {
		price.Number = pynum.Whole(0)
	}
	if amount.IsWhole() && price.IsWhole() {
		return pynum.Whole(int64(amount.Float()) * int64(price.Float()))
	}
	return pynum.Real(amount.Float() * price.Float())
}

// The moments of a purchase, in their order.
const (
	scaleCalculated = iota
	turboFound
	spendingPowerFetched
	amountCalculated
	orderPlaced
	positionConfirmed
	dbPersisted
	moments
)

// marks are when each was.
type marks struct {
	start time.Time
	each  [moments]time.Time
}

func (m *marks) mark(moment int)         { m.each[moment] = pytime.Now() }
func (m *marks) at(moment int) time.Time { return m.each[moment] }

// summary is how long each part took, as the message and the log show it.
func (m *marks) summary() *pyjson.Object {
	names := [moments]string{"Scale Calc", "Find Turbo", "Get Balance", "Calc Amount", "Place Order", "Confirm Pos", "DB Persist"}
	took, before := &pyjson.Object{}, m.start
	for i, at := range m.each {
		took.Set(names[i], milliseconds(at.Sub(before)))
		before = at
	}
	took.Set("TOTAL", milliseconds(before.Sub(m.start)))
	return took
}

// buy chooses a turbo, sizes the order, sends it, and follows it until its position is written down. An order that Saxo
// refuses for funds is sent again with fewer turbos.
func (b *buyer) buy(ctx context.Context, e *entry) (*purchase, error) {
	p := &purchase{direction: e.direction, marks: marks{start: pytime.Now()}}
	confidence := e.signal.Get("confidence")
	b.log.Info(fmt.Sprintf("--- Executing trade signal: %s on %s (conf=%s) ---", e.direction, pytext.Str(e.underlying), pytext.Str(confidence)))
	p.scale = b.scale(e)
	p.marks.mark(scaleCalculated)
	power, err := b.ready(ctx, e, p)
	if err != nil {
		return nil, err
	}
	with := means{cash: power}
	if with.left, err = b.loss.left(ctx, power); err != nil {
		return nil, err
	}
	paid := 0
	if p.units, paid, err = b.units(p.turbo, with, p.scale, 0); err != nil {
		return nil, err
	}
	if p.units < paid {
		p.held = rules.Smaller(p.units, paid, *with.left)
		b.log.Info(p.held)
	}
	p.marks.mark(amountCalculated)
	trace := broker.NewTrace(broker.ToOpen, "")
	if p.orderID, err = b.order(ctx, e, p, with, trace); err != nil {
		return nil, err
	}
	b.balance.forget()
	p.marks.mark(orderPlaced)
	trace.Accepted(p.orderID)
	b.records.Keep(trace, nil)

	if err = fault.Try(func() (err error) { p.position, err = b.broker.Find(ctx, trace); return err }); err != nil {
		b.lost(ctx, e, p, trace, err)
		return nil, err
	}
	p.marks.mark(positionConfirmed)
	b.records.Keep(trace, nil)
	if err := fault.Try(func() error { return b.write(ctx, p, trace) }); err != nil {
		b.log.Log(ctx, logging.LevelCritical, fmt.Sprintf("CRITICAL DB ERROR after execution! Order=%s. %s", p.orderID, err))
		return nil, &unwritten{orderID: p.orderID, cause: err}
	}
	p.marks.mark(dbPersisted)
	b.log.Info("Trade execution complete. Timing: " + pytext.ReprOf(p.marks.summary()))
	b.keepTimings(p, confidence)
	return p, nil
}

// scale is the share of the funds that the hour and the signal's confidence give.
func (b *buyer) scale(e *entry) float64 {
	now := time.Now().In(b.settings.entry.Trading)
	hour, sure := b.settings.size.Shares(now.Hour()*60+now.Minute(), e.confidence)
	b.said(e).Info(fmt.Sprintf("Position scale: tod=%.2f × conf=%.2f = %.2f", hour, sure, hour*sure))
	return hour * sure
}

// said is the purchase's log for an entry, which keeps nothing of a rehearsal's.
func (b *buyer) said(e *entry) *slog.Logger { return logging.Named(e.log, servicesLog) }

// ready has the turbo to buy and the cash there is, both asked for at once. The first that fails ends the purchase: the
// balance is then still read, for what follows.
func (b *buyer) ready(ctx context.Context, e *entry, p *purchase) (power float64, err error) {
	type answer struct {
		turbo *finder.Turbo
		power float64
		err   error
	}
	answers := make(chan answer, 2)
	go func() {
		var found finder.Turbo
		err := fault.Try(func() (err error) { found, err = b.choose(ctx, e); return err })
		p.marks.mark(turboFound)
		answers <- answer{turbo: &found, err: err}
	}()
	go func() {
		var power float64
		err := fault.Try(func() (err error) { power, err = b.balance.now(ctx, b.log); return err })
		answers <- answer{power: power, err: err}
	}()
	for range 2 {
		one := <-answers
		if one.err != nil {
			return 0, one.err
		}
		if one.turbo != nil {
			p.turbo = *one.turbo
		} else {
			power = one.power
		}
	}
	p.marks.mark(spendingPowerFetched)
	return power, nil
}

func (b *buyer) choose(ctx context.Context, e *entry) (finder.Turbo, error) {
	found, err := b.watchlist.best(ctx, e.underlying, e.direction, e.log)
	if err != nil {
		return finder.Turbo{}, err
	}
	if found != nil {
		b.log.Info(fmt.Sprintf("Using watchlist-managed turbo for underlying=%s direction=%s", pytext.Str(e.underlying), e.direction))
	} else if found, err = b.turbos.Find(ctx, finder.Search{Exchange: b.settings.exchange, Underlying: e.underlying, Direction: e.direction}); err != nil {
		return finder.Turbo{}, err
	}
	return finder.TurboOf(found)
}

// units is how many turbos are bought, sized a margin (in percent) above their ask, and how many the cash pays for: more
// when the day's limit holds the order.
func (b *buyer) units(of finder.Turbo, with means, scale, margin float64) (units, paid int, err error) {
	return b.sized(b.log, of, with, scale, margin)
}

func (b *buyer) sized(log *slog.Logger, of finder.Turbo, with means, scale, margin float64) (units, paid int, err error) {
	if !of.Ask.Known || of.Ask.Float() <= 0 {
		return 0, 0, &odd{"ValueError", "Invalid ask price: " + of.Ask.String()}
	}
	ask := of.Ask.Number
	if margin != 0 {
		ask = pynum.Real(rules.SizingAsk(ask.Float(), margin))
	}
	size := &b.settings.size
	funds := size.Funds(with.cash, scale)
	if paid = size.Units(with.cash, ask.Float(), scale); paid == 0 {
		return 0, 0, &short{funds: funds, ask: ask}
	}
	units = paid
	if with.left != nil {
		if units = min(paid, b.loss.rule.Most(*with.left, ask.Float())); units == 0 {
			return 0, paid, &noRoom{b.loss.rule.NoRoom(*with.left, ask.Float())}
		}
	}
	log.Info(fmt.Sprintf("Calculated bid amount: %d (available=%.2f, ask=%.4f, scale=%.2f)", units, funds, ask.Float(), scale))
	return units, paid, nil
}

// order sends the purchase, again with fewer turbos while Saxo refuses it for funds: WATA sizes it on the turbo's last
// quote, and Saxo checks the cash at its live price.
func (b *buyer) order(ctx context.Context, e *entry, p *purchase, with means, trace *broker.Trace) (id string, err error) {
	why := broker.Why{
		Purpose: broker.ToOpen, SignalUUID: e.id, Direction: string(e.direction),
		Instrument: instrumentOf(p.turbo), PriceSeen: known(p.turbo.Ask),
	}
	retry := &b.settings.retry
	for attempt := 1; ; attempt++ {
		trace.Sent()
		purchase := saxo.Market{Side: saxo.Buy, Amount: pynum.Whole(int64(p.units)), UIC: p.turbo.UIC, AssetType: p.turbo.AssetType}
		if id, err = b.broker.Order(ctx, purchase, why); err == nil {
			return id, nil
		}
		if !retry.On() || attempt > retry.Retries || !saxo.RefusedForFunds(err) {
			return "", err
		}
		margin := retry.Margin(attempt)
		sized, _, short := b.units(p.turbo, with, p.scale, margin)
		fewer := rules.NextAmount(p.units, sized)
		if short != nil || fewer == 0 {
			return "", err
		}
		b.log.Warn(fmt.Sprintf("Saxo refused %d turbos for funds: sending %d, sized %s %% above the ask (retry %d of %d)",
			p.units, fewer, pynum.General(margin, 6), attempt, retry.Retries))
		why.Reason = fmt.Sprintf("Sent again with %d turbos, sized %s %% above the ask: Saxo refused %d for funds", fewer, pynum.General(margin, 6), p.units)
		p.refused = append(p.refused, p.units)
		p.units = fewer
	}
}

// lost keeps an order that Saxo took and whose position was not seen, with the order itself, which nothing else writes. It
// is taken back when something other than the end of the looks stopped them: they have done it themselves.
func (b *buyer) lost(ctx context.Context, e *entry, p *purchase, trace *broker.Trace, err error) {
	if _, looked := errors.AsType[*broker.NotFound](err); !looked {
		b.log.Warn(fmt.Sprintf("Cancelling orphan order %s due to failure: %s", p.orderID, err))
		cancelled := b.broker.Cancel(ctx, p.orderID, broker.Why{
			Purpose: broker.ToOpen, SignalUUID: e.id, Direction: string(e.direction),
			Reason: "Stopped by an error once Saxo had the order: " + broker.Kind(err),
		}) == nil
		trace.Failed(broker.Words(err), &cancelled)
	}
	order := p.order(trace, "")
	b.records.Keep(trace, &order)
}

// order is the purchase's row, with the position it gave, "" when it gave none.
func (p *purchase) order(trace *broker.Trace, positionID string) postgres.Order {
	row := postgres.Order{
		ID: p.orderID, Direction: string(p.direction), Side: string(saxo.Buy), Kind: "main", Type: "Market", Amount: &p.units,
		SentAt: trace.SentAt().Truncate(time.Second), PositionID: positionID, Price: known(p.turbo.Ask),
		Instrument: rowOf(instrumentOf(p.turbo)),
	}
	if cost, is := pyjson.Number(p.turbo.CostBuy); is {
		row.Cost = &cost
	}
	return row
}

func instrumentOf(t finder.Turbo) saxo.Instrument {
	return saxo.Instrument{UIC: &t.UIC, AssetType: t.AssetType, Name: &t.Description, Symbol: &t.Symbol, Currency: &t.Currency}
}

func rowOf(of saxo.Instrument) postgres.Instrument {
	return postgres.Instrument{Name: of.Name, Symbol: of.Symbol, Currency: of.Currency, UIC: of.UIC}
}

func known(of saxo.Figure) *float64 {
	if !of.Known {
		return nil
	}
	value := of.Float()
	return &value
}

// write keeps the order and its position, by which the position monitor manages it.
func (b *buyer) write(ctx context.Context, p *purchase, trace *broker.Trace) error {
	of := &p.position
	row := postgres.Position{
		ID: of.ID, Direction: string(p.direction), OpenPrice: known(of.OpenPrice), Status: of.Status, OrderID: of.OrderID, Related: of.Resting,
		Instrument: rowOf(of.Instrument),
	}
	if of.Amount.Known {
		amount := int(of.Amount.Float())
		row.Amount = &amount
	}
	total := p.total().Float()
	row.OpenTotal = &total
	var err error
	if row.OpenedAt, err = postgres.Moment(of.OpenedAt, "execution_time_open"); err != nil {
		return err
	}
	order := p.order(trace, of.ID)
	var ordered error
	fault.Together(
		func() { ordered = b.rows.RecordOrder(ctx, order) },
		func() { err = b.rows.RecordPosition(ctx, row) },
	)
	return cmp.Or(ordered, err)
}

// keepTimings writes how long each part of the purchase took, for the console's Performance page.
func (b *buyer) keepTimings(p *purchase, confidence any) {
	now := time.Now().In(b.settings.entry.Trading)
	names := [moments]string{"scale_calculated", "turbo_found", "spending_power_fetched", "amount_calculated", "order_placed", "position_confirmed", "db_persisted"}
	steps := &pyjson.Object{}
	for i, at := range p.marks.each {
		steps.Set(names[i], pynum.RoundInt(at.Sub(p.marks.start).Seconds()*1000))
	}
	line := pyjson.MustMarshal(pyjson.Obj(
		"action", string(p.direction), "confidence", confidence, "position_scale", p.scale,
		"timestamp", now.Format("2006-01-02 15:04:05"), "steps", steps,
	), pyjson.Style{})
	err := os.MkdirAll(b.timings, 0o777) //nolint:gosec // the folder of the logs, as they are made
	if err == nil {
		err = appended(filepath.Join(b.timings, "execution_timing_"+now.Format("2006-01-02")+".jsonl"), append(line, '\n'))
	}
	if err != nil {
		b.log.Error("Failed to log execution timing: " + pytext.OSError(err))
	}
}

func appended(path string, line []byte) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666) //nolint:gosec // read by the console
	if err != nil {
		return err
	}
	_, err = file.Write(line)
	return errors.Join(err, file.Close())
}

// short is an order the cash does not pay for, as WATA reckons it before sending any.
type short struct {
	funds float64
	ask   pynum.Number
}

func (s *short) Kind() string { return saxo.KindFundsShort }
func (s *short) Error() string {
	return fmt.Sprintf("Insufficient funds @ %s (Available: %.2f, Required per unit: %s)", s.ask, s.funds, s.ask)
}

// odd is something that is not as it should be, under the name Python has for it.
type odd struct{ kind, words string }

func (o *odd) Kind() string  { return o.kind }
func (o *odd) Error() string { return o.words }

const (
	mainLog            = "__main__"
	servicesLog        = "src.trade.async_services"
	notFoundKind       = "PositionNotFoundException"
	unwrittenKind      = "DatabaseOperationException"
	unwrittenOperation = "insert_trade_data"
)

// unwritten is a trade that was made and has no row.
type unwritten struct {
	orderID string
	cause   error
}

func (u *unwritten) Kind() string  { return unwrittenKind }
func (u *unwritten) Unwrap() error { return u.cause }
func (u *unwritten) Error() string {
	return fmt.Sprintf("Failed to persist trade %s, Operation: %s, Entity ID: %s", u.orderID, unwrittenOperation, u.orderID)
}

// orderBehind is the id of the order an error is about.
func orderBehind(err error) string {
	switch of := err.(type) { //nolint:errorlint // the error itself, as Python's except
	case *broker.NotFound:
		return of.OrderID
	case *unwritten:
		return of.orderID
	}
	return ""
}
