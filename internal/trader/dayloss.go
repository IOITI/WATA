package trader

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// started is what WATA's rows say of the day's start (postgres.DB).
type started interface {
	// ProfitToday is what the positions closed today made.
	ProfitToday(ctx context.Context) (float64, error)
	// BalanceBefore is the last value of the account recorded before a day, nil when there is none.
	BalanceBefore(ctx context.Context, day pytime.Date) (*float64, error)
}

// dayLoss is what the day may still lose, for orders sized to it (rules.DayLimit): what the account is worth against what
// it was worth as the day began.
//
// Nothing writes that start down as a day begins. It is worked out at each balance read between two signals with nothing
// held: the cash there is, less what the positions closed today made. An entry never works it out itself: the sale it has just
// made is in the cash, and in the rows a few seconds later. The highest of the day counts, for a sale whose result is not
// known, or cash that left, never gives the day more to lose. Until the first such reading after a start, the last value
// recorded before today stands in for it; without one, nothing is bought.
type dayLoss struct {
	rule rules.DayLimit
	// all has the account's whole value count in the place of its cash: with cash kept aside, what is held is sold after the
	// purchase.
	all  bool
	rows started
	last func() broker.Worth // the account's value at the last balance read
	log  *slog.Logger

	mu     sync.Mutex
	day    pytime.Date // the day that opened is of
	opened float64
	sure   bool     // opened was worked out, and does not stand in
	worth  *float64 // the account at the last reading, for the heartbeat
}

func thisDay() pytime.Date { return pytime.DateOf(pytime.Now()) }

// value is what the account counts for, given its cash.
func (d *dayLoss) value(cash float64) float64 {
	if seen := d.last(); d.all && !seen.At.IsZero() {
		return seen.Value
	}
	return cash
}

// look takes a balance read between two signals. flat says whether it was read with nothing held, and still is so.
func (d *dayLoss) look(ctx context.Context, cash float64, flat func() bool) error {
	if !d.rule.On {
		return nil
	}
	if !flat() {
		if seen := d.last(); !seen.At.IsZero() { // what is held counts in it
			d.mu.Lock()
			d.worth = &seen.Value
			d.mu.Unlock()
		}
		if _, err := d.start(ctx); err != nil {
			d.log.Debug(err.Error()) // an entry says it, when one comes
		}
		return nil
	}
	day, worth := thisDay(), d.value(cash)
	made, err := d.rows.ProfitToday(ctx)
	if err != nil || math.IsNaN(made) {
		return err
	}
	if !flat() || thisDay() != day {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.day != day || !d.sure {
		d.day, d.opened, d.sure = day, 0, true
	}
	d.opened, d.worth = max(d.opened, worth-made), &worth
	return nil
}

// start is what the account was worth as the day began.
func (d *dayLoss) start(ctx context.Context) (float64, error) {
	day := thisDay()
	d.mu.Lock()
	opened, known := d.opened, d.day == day
	d.mu.Unlock()
	if known {
		return opened, nil
	}
	recorded, err := d.rows.BalanceBefore(ctx, day)
	if err != nil {
		return 0, &noStart{fault.Told(err)}
	}
	if recorded == nil || !(*recorded > 0) {
		return 0, &noStart{"no value of it was recorded before today either"}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.day != day {
		d.day, d.opened, d.sure = day, *recorded, false
		d.log.Info("The day's limit counts from the last value recorded before today, until the balance is read with nothing held.")
	}
	return d.opened, nil
}

// left is what the day may still lose as an order is sized, nil where orders are not sized to it.
func (d *dayLoss) left(ctx context.Context, cash float64) (*float64, error) {
	if !d.rule.On {
		return nil, nil //nolint:nilnil // no limit, and nothing wrong
	}
	opened, err := d.start(ctx)
	if err != nil {
		return nil, err
	}
	left := d.rule.Left(d.value(cash), opened)
	return &left, nil
}

// figures are what the heartbeat shows of it, in percent of the account: its result today, what it may still lose, and how
// much of it the next order may use. They are nil while its start is not known.
func (d *dayLoss) figures() *pyjson.Object {
	d.mu.Lock()
	defer d.mu.Unlock()
	day := thisDay()
	if d.day != day || d.worth == nil || d.opened <= 0 {
		return pyjson.Obj("day", day.String(), "result_percent", nil, "room_percent", nil, "next_order_percent", nil)
	}
	return pyjson.Obj("day", day.String(),
		"result_percent", pynum.Round((*d.worth/d.opened-1)*100, 2),
		"room_percent", pynum.Round(max(0, d.rule.Left(*d.worth, d.opened)/d.opened*100), 2),
		"next_order_percent", pynum.Round(d.rule.Share(*d.worth, d.opened)*100, 1))
}

// noRoom is an entry that buys nothing: not one turbo fits what the day may still lose.
type noRoom struct{ words string }

func (*noRoom) Kind() string    { return rules.KindNoRoom }
func (n *noRoom) Error() string { return n.words }

// noStart is an entry that buys nothing because what the day may still lose is not known.
type noStart struct{ why string }

const noStartKind = "DayLimitUnknown"

func (*noStart) Kind() string { return noStartKind }
func (n *noStart) Error() string {
	return fmt.Sprintf("What the account was worth as the day began is not known (%s): no order can be sized to what the day may still lose", n.why)
}
