// Package broker buys and sells for WATA: the orders the trader and the position monitor send to Saxo, what became of each,
// and how a position that was sold ended.
//
// Real money goes through here. An order leaves once: nothing is sent again but by whoever decided it, who is told what
// happened to the last one. A position is sold once at a time (Sales). And what is written down of all that never holds back
// a trade, nor makes one fail (Records).
package broker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
)

// Saxo is what a broker asks of it (saxo.Client). What runs beside WATA without trading gives another, whose orders go
// nowhere.
type Saxo interface {
	Place(ctx context.Context, requestID string, order *pyjson.Object) (*pyjson.Object, error)
	Cancel(ctx context.Context, requestID string, account saxo.Account, orderIDs string) (*pyjson.Object, error)
	Positions(ctx context.Context, account saxo.Account) ([]saxo.Position, error)
	ClosedPositions(ctx context.Context, account saxo.Account, top, skip int) ([]saxo.ClosedPosition, error)
	OpenOrders(ctx context.Context, account saxo.Account) ([]saxo.OpenOrder, error)
	Balance(ctx context.Context, account saxo.Account) (saxo.Balance, error)
}

// Broker sends the orders of one account and reads what it holds. It may be used by several goroutines.
type Broker struct {
	saxo    Saxo
	account saxo.Account
	records *Records
	log     *slog.Logger
	looks   []time.Duration // the waits before each look for the position of an order

	mu    sync.Mutex
	worth Worth
}

// Worth is what the account was worth, cash and positions, when its balance was last read.
type Worth struct {
	Value float64
	At    time.Time // zero while it was never read
}

// New makes the broker of an account.
func New(c *config.Config, account saxo.Account, exchange Saxo, records *Records, log *slog.Logger) (*Broker, error) {
	looks, err := looksFor(c)
	if err != nil {
		return nil, err
	}
	return &Broker{saxo: exchange, account: account, records: records, log: logging.Named(log, "src.trade.async_services"), looks: looks}, nil
}

// looksFor gives the waits before each look: at once, then more and more, since Saxo lists a position within milliseconds of
// taking its order most of the time. trade.config.general.retry_config says for how long, by a number of tries that each had
// its own wait once: 10.8 s at most.
func looksFor(c *config.Config) ([]time.Duration, error) {
	each := []float64{0.3, 0.5, 1.0, 1.5, 2.0, 2.5, 3.0}
	tries := 5
	if set := c.Value("trade.config.general.retry_config"); set != nil {
		retry, _ := set.(*pyjson.Object)
		for _, name := range []string{"max_retries", "retry_sleep_seconds"} {
			if !retry.Has(name) {
				return nil, fmt.Errorf("'%s'", name)
			}
		}
		whole, is := pyjson.Whole(retry.Get("max_retries"))
		if !is {
			return nil, errors.New("slice indices must be integers or None or have an __index__ method")
		}
		tries = int(whole)
	}
	if tries < 0 {
		tries = max(0, len(each)+tries)
	}
	return append([]time.Duration{0}, gaps(pynum.Sum(each[:min(tries, len(each))]))...), nil
}

// gaps are waits that add up to so many seconds: a tenth, then twice as long each time, a second at most.
func gaps(total float64) []time.Duration {
	var all []time.Duration
	for gap, left := 0.1, total; left > 1e-9; gap = min(gap*2, 1) {
		step := min(gap, left)
		all = append(all, time.Duration(math.Round(step*float64(time.Second))))
		left -= step
	}
	return all
}

func pause(ctx context.Context, long time.Duration) error {
	if long <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(long)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Order sends an order to buy or to sell at the market, and gives the id Saxo took it under. Its error is
// saxo.OrderRefusal when Saxo refused it otherwise than for funds (saxo.RefusedForFunds).
func (b *Broker) Order(ctx context.Context, m saxo.Market, why Why) (id string, err error) {
	b.log.Info(fmt.Sprintf("Placing Market Order: %s %d of %d (%s)", m.Side, int64(m.Amount.Float()), m.UIC, m.AssetType))
	order := m.Order(b.account)
	if id, err = b.place(ctx, order, order, why, saxo.OrderID); err != nil {
		return "", err
	}
	b.log.Info("Order placed — OrderId: " + id)
	return id, nil
}

// Protect leaves a stop at Saxo under a position, and gives its order's id.
func (b *Broker) Protect(ctx context.Context, s saxo.Stop, why Why) (id string, err error) {
	b.log.Info(fmt.Sprintf("Placing %s at %s on position %s (%d of %d)", s.Type, pynum.Repr(s.Price), s.PositionID, int64(s.Amount.Float()), s.UIC))
	body := s.Order(b.account)
	if id, err = b.place(ctx, body, body.Objects("Orders")[0], why, saxo.StopID); err != nil {
		return "", err
	}
	b.log.Info(fmt.Sprintf("Stop order placed on position %s — OrderId: %s", s.PositionID, id))
	return id, nil
}

func (b *Broker) place(ctx context.Context, body, order *pyjson.Object, why Why, idIn func(*pyjson.Object) string) (string, error) {
	asked := b.records.about(place, body, order, why)
	answer, err := b.saxo.Place(ctx, asked.row.ID, body)
	if err != nil {
		asked.failed(err, nil)
		if why.Purpose == ToProtect {
			return "", err
		}
		return "", saxo.OrderRefused(body, err)
	}
	if answer == nil && why.Purpose == ToProtect {
		answer = &pyjson.Object{} // as an empty answer to a stop is written down
	}
	id := idIn(answer)
	if id == "" {
		err := saxo.OrderUnnamed(body, answer)
		asked.failed(err, answer)
		return "", err
	}
	asked.done(answer, id)
	return id, nil
}

// Cancel asks Saxo to take back orders that rest there, their ids between commas. Its error says why it did not.
func (b *Broker) Cancel(ctx context.Context, orderIDs string, why Why) error {
	b.log.Info("Cancelling order: " + orderIDs)
	body := pyjson.Obj("OrderIds", orderIDs)
	asked := b.records.about(cancel, body, body, why)
	asked.row.OrderID = orderIDs
	answer, err := b.saxo.Cancel(ctx, asked.row.ID, b.account, orderIDs)
	if err != nil {
		asked.failed(err, nil)
		if ctx.Err() == nil {
			b.log.Error(fmt.Sprintf("Failed to cancel order %s: %s", orderIDs, err))
		}
		return err
	}
	asked.done(answer, "")
	b.log.Info(fmt.Sprintf("Order %s cancelled.", orderIDs))
	return nil
}

// NotFound is an order that Saxo took and never showed the position of. It was asked to take the order back.
type NotFound struct {
	OrderID string
	Looks   int
	Refused string // why it did not take it back, "" when it did
}

// Kind is the name Python gives it.
func (*NotFound) Kind() string { return "PositionNotFoundException" }

func (e *NotFound) Error() string {
	attempt := "succeeded"
	if e.Refused != "" {
		attempt = "failed: " + e.Refused
	}
	return fmt.Sprintf("Position not found after %d retries for order %s (Order ID: %s) (Order cancellation attempt: %s)", e.Looks, e.OrderID, e.OrderID, attempt)
}

// Find looks for the position that an order gave, as long as it takes Saxo to list it, and marks each look in its trace.
// Once it was looked for long enough, Saxo is asked to take the order back, and the error is a NotFound.
func (b *Broker) Find(ctx context.Context, trace *Trace) (saxo.Position, error) {
	id := trace.OrderID()
	for n, wait := range b.looks {
		if err := pause(ctx, wait); err != nil {
			return saxo.Position{}, err
		}
		held, err := b.Positions(ctx)
		if err != nil {
			return saxo.Position{}, err
		}
		trace.Looked()
		for _, one := range held {
			if one.OrderID == id {
				trace.Confirmed(one.ID)
				b.log.Info(fmt.Sprintf("Position found for order %s after %d attempt(s).", id, n+1))
				return one, nil
			}
		}
		b.log.Debug(fmt.Sprintf("Position not found for order %s (attempt %d/%d)", id, n+1, len(b.looks)))
	}
	b.log.Log(ctx, logging.LevelCritical, fmt.Sprintf("Position not found for order %s after %d retries. Cancelling.", id, len(b.looks)))
	err := b.Cancel(ctx, id, Why{Purpose: ToOpen, Reason: "Saxo showed no position for the order"})
	cancelled, why := err == nil, ""
	if err != nil {
		why = Words(err)
	}
	trace.GaveUp(why, &cancelled)
	return saxo.Position{}, &NotFound{OrderID: id, Looks: len(b.looks), Refused: why}
}

// Positions are those the account holds.
func (b *Broker) Positions(ctx context.Context) ([]saxo.Position, error) {
	return b.saxo.Positions(ctx, b.account)
}

// ClosedPositions are the last ones Saxo sold, so many at most.
func (b *Broker) ClosedPositions(ctx context.Context, most int) ([]saxo.ClosedPosition, error) {
	return b.saxo.ClosedPositions(ctx, b.account, most, 0)
}

// OpenOrders are those that still work at Saxo: a sale it took and has not filled yet is one.
func (b *Broker) OpenOrders(ctx context.Context) ([]saxo.OpenOrder, error) {
	return b.saxo.OpenOrders(ctx, b.account)
}

// SpendingPower is the cash there is to buy with.
func (b *Broker) SpendingPower(ctx context.Context) (float64, error) {
	balance, err := b.balance(ctx, func(balance saxo.Balance) saxo.Figure { return balance.SpendingPower }, saxo.ErrNoSpendingPower)
	if err == nil {
		b.log.Debug("Spending power: " + balance.String())
	}
	return balance.Float(), err
}

// Value is what the account is worth now, cash and positions.
func (b *Broker) Value(ctx context.Context) (float64, error) {
	balance, err := b.balance(ctx, func(balance saxo.Balance) saxo.Figure { return balance.TotalValue }, saxo.ErrNoTotalValue)
	if err == nil {
		b.log.Info("Current account balance: " + balance.String())
	}
	return balance.Float(), err
}

func (b *Broker) balance(ctx context.Context, of func(saxo.Balance) saxo.Figure, otherwise error) (saxo.Figure, error) {
	balance, err := b.saxo.Balance(ctx, b.account)
	if err != nil {
		return saxo.Figure{}, err
	}
	asked := of(balance)
	if !asked.Known {
		return saxo.Figure{}, otherwise
	}
	if balance.TotalValue.Known {
		b.mu.Lock()
		b.worth = Worth{balance.TotalValue.Float(), time.Now()}
		b.mu.Unlock()
	}
	return asked, nil
}

// LastWorth is what the account was worth at the last balance read, whatever it was read for: it costs no request.
func (b *Broker) LastWorth() Worth {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.worth
}

// WaitClosed waits until Saxo lists none of these positions as open, a second and a half at most, and says whether it came
// to that. The order that follows is then sized on a balance that has what their sales brought.
func (b *Broker) WaitClosed(ctx context.Context, positionIDs []string) bool {
	const within = 1.5
	pending := map[string]bool{}
	for _, id := range positionIDs {
		pending[id] = true
	}
	if len(pending) == 0 {
		return true
	}
	for _, wait := range append([]time.Duration{0}, gaps(within)...) {
		if pause(ctx, wait) != nil {
			return false
		}
		held, err := b.Positions(ctx)
		if err != nil {
			b.log.Warn(fmt.Sprintf("Could not check whether %s are closed: %s", listed(pending), err))
			continue
		}
		open := map[string]bool{}
		for _, one := range held {
			if pending[one.ID] && !one.Sold() {
				open[one.ID] = true
			}
		}
		if pending = open; len(pending) == 0 {
			return true
		}
	}
	b.log.Warn(fmt.Sprintf("Positions %s still reported open %.1fs after their sell order.", listed(pending), within))
	return false
}

// listed are ids in their order, as Python writes a list of texts.
func listed(ids map[string]bool) string { return pytext.ReprOf(sorted(ids)) }
