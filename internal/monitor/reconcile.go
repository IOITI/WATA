package monitor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// settle is how long after a position left the stream WATA's rows are set against Saxo: whoever sold it writes its end
	// down within moments, and what is still open in them after that was sold by somebody else.
	settle = 3 * time.Second
	// lostFor is how many seconds a position stays at Saxo without a row before it is taken for lost: the trader looks for
	// about 11 for the one it just bought.
	lostFor = 60
	// boughtWithin is how many seconds after a purchase left, without an answer, its position may be opened: an order may
	// wait at Saxo for a quote. clocksApart is how much earlier it may be said to be, by Saxo's clock.
	boughtWithin = 900
	clocksApart  = 5
)

// ids say which positions Saxo holds. nil is not known.
type ids map[string]bool

func idsOf(at positions) ids {
	all := make(ids, len(at))
	for _, one := range at {
		all[one.ID] = true
	}
	return all
}

// keepReconciled sets the rows against Saxo at once, then again after each pause, until ctx ends.
func (m *monitor) keepReconciled(ctx context.Context, long time.Duration) {
	const failed = "Position reconciliation failed"
	m.turn(failed, func() { m.reconcile(ctx) })
	m.every(ctx, long, failed, m.reconcile)
}

// reconcileOnceSettled closes the row of a position that left the stream, once whoever sold it had the time to write its
// end down. One at a time, until ctx ends: a position that leaves meanwhile has another follow.
func (m *monitor) reconcileOnceSettled(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.left:
		}
		if pause.For(ctx, settle) != nil {
			return
		}
		m.turn("Position reconciliation failed", func() { m.closeSold(ctx, m.listed) }) // the stream says what Saxo holds: nothing to ask it
	}
}

// reconcile sets WATA's rows, and the stream's own list, against what Saxo's REST API says it holds: a position the stream
// still lists that was sold is dropped from it, one that WATA bought and has no row of gets it back, and the rows of what
// was sold behind WATA's back are closed. With nothing listed, Saxo is only asked when a row is open.
func (m *monitor) reconcile(ctx context.Context) {
	var held ids
	if !m.told || len(m.latest) > 0 {
		var at positions
		var err error
		m.aside(func() { at, err = m.broker.Positions(ctx) })
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.main.Warn(fmt.Sprintf("Could not read Saxo's positions for the reconciliation: %s", broker.Repr(err)))
		} else {
			mine := at.but(func(id string) bool { return at.of(id).Sold() })
			m.dropSold(ctx, idsOf(mine))
			err := fault.Try(func() error { return m.adopt(ctx, mine) })
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				m.main.Error("Looking for positions WATA lost failed: " + fault.Told(err))
			}
			held = idsOf(at)
			if !m.told { // the stream tells of no empty account: what was to be sold in one is over all the same
				m.endSold(ctx, mine)
				m.keepToSell(ctx)
			}
		}
	}
	m.closeSold(ctx, held)
}

// dropSold drops from the stream the positions it still lists that Saxo sold: those it does not hold, and names among its
// closed ones. One it does not list yet that no closure names was just bought, and is kept: dropped, nothing would sell it.
func (m *monitor) dropSold(ctx context.Context, held ids) {
	unheld := ids{}
	for _, one := range m.latest {
		if !held[one.ID] {
			unheld[one.ID] = true
		}
	}
	if len(unheld) == 0 {
		return
	}
	var closed []saxo.ClosedPosition
	var err error
	m.aside(func() { closed, err = m.broker.ClosedPositions(ctx, len(unheld)+50) })
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		m.main.Warn(fmt.Sprintf("Could not read Saxo's closed positions for the reconciliation: %s", broker.Repr(err)))
		return
	}
	var sold []string
	for _, one := range closed {
		if unheld[one.PositionID] && !slices.Contains(sold, one.PositionID) {
			sold = append(sold, one.PositionID)
		}
	}
	if len(sold) == 0 {
		return
	}
	slices.Sort(sold)
	m.main.Warn(fmt.Sprintf("Positions %s are sold at Saxo but the stream still listed them: dropped from it.", listOf(sold)))
	m.stream.Forget(sold...)
	// At once, for the sales tried each second until the stream tells its list without them.
	m.latest = m.latest.but(func(id string) bool { return slices.Contains(sold, id) })
}

func listOf(texts []string) string {
	all := make([]string, len(texts))
	for i, text := range texts {
		all[i] = pytext.Repr(text)
	}
	return "[" + strings.Join(all, ", ") + "]"
}

// ended is how a position that WATA did not close, or did not write down, ended.
type ended struct {
	id      string
	closure postgres.Closure
	wrong   error // what Saxo says of it cannot be written
}

// closeSold closes the rows of the positions that Saxo no longer holds. held is what it holds; when it is nil, Saxo is
// asked.
func (m *monitor) closeSold(ctx context.Context, held ids) {
	all, err := m.soldElsewhere(ctx, held)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		m.main.Error("Position reconciliation failed: " + err.Error())
		return
	}
	for _, one := range all {
		err := one.wrong
		if err == nil {
			m.aside(func() { err = m.rows.RecordClosure(ctx, one.id, one.closure) })
		}
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			delete(m.saidSold, one.id)
			m.main.Info(fmt.Sprintf("Reconciled position %s as closed at Saxo.", one.id))
			continue
		}
		m.main.Log(ctx, logging.LevelCritical, fmt.Sprintf("SYNC ERROR: Failed DB update for Pos %s: %s", one.id, err))
		err = m.tell(ctx, fmt.Sprintf("CRITICAL SYNC ERROR: Failed DB update for Pos %s: %s", one.id, err))
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.main.Error("The operator could not be told: " + err.Error())
		}
	}
}

// soldElsewhere are the positions open in the rows and closed at Saxo, with how each ended.
func (m *monitor) soldElsewhere(ctx context.Context, held ids) ([]ended, error) {
	var managed []postgres.OpenPosition
	var err error
	m.aside(func() { managed, err = m.rows.OpenPositions(ctx) })
	if err != nil {
		return nil, err
	}
	// The end of one that the monitor is selling is written down by its own bookkeeping.
	managed = slices.DeleteFunc(slices.Clone(managed), func(one postgres.OpenPosition) bool { return m.sales.UnderWay(one.ID) })
	if len(managed) == 0 {
		return nil, nil
	}
	if held == nil {
		var at positions
		m.aside(func() { at, err = m.broker.Positions(ctx) })
		if err != nil {
			if ctx.Err() == nil {
				m.log.Error("Failed to get API open positions: " + err.Error())
			}
			return nil, nil
		}
		held = idsOf(at)
	}
	var gone []string
	for _, one := range managed {
		if !held[one.ID] {
			gone = append(gone, one.ID)
		}
	}
	if len(gone) == 0 {
		return nil, nil
	}
	var last []saxo.ClosedPosition
	m.aside(func() { last, err = m.broker.ClosedPositions(ctx, len(gone)+50) })
	if err != nil {
		if ctx.Err() == nil {
			m.log.Error("Failed to get API closed positions: " + err.Error())
		}
		return nil, nil
	}
	closed := map[string]saxo.ClosedPosition{}
	for _, one := range last {
		closed[one.PositionID] = one
	}
	reasons := m.saleReasons(ctx, slices.DeleteFunc(slices.Clone(gone), func(id string) bool { _, is := closed[id]; return !is }))
	var all []ended
	for _, id := range gone {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		one, is := closed[id]
		if !is {
			m.log.Warn(fmt.Sprintf("ANOMALY: %s open in DB, not in API open or closed.", id))
			continue
		}
		// WATA's own reason for a sale nobody wrote down yet: its bookkeeping may take longer than this, or have given up.
		reason, ours := reasons[id]
		if reason == "" {
			reason = "SaxoAPI"
		}
		end, wrong := broker.ClosureOf(one, reason)
		all = append(all, ended{id, end, wrong})
		said, noted := m.saidSold[id]
		m.saidSold[id] = said
		percent := "None"
		if end.Percent != nil {
			percent = pynum.Repr(*end.Percent)
			if *end.Percent < 0 && !noted { // a stop left at Saxo, for one: no position is opened for a while either
				m.aside(func() { m.sales.Lost(ctx) })
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !ours && !said {
			if err := m.tell(ctx, fmt.Sprintf("SYNC CLOSE: %s (%s)\nPerf: %s%%", id, nameOf(one.Raw), percent)); err != nil {
				return nil, err
			}
			m.saidSold[id] = true
		}
	}
	return all, nil
}

// saleReasons are why WATA sold each of these positions, when it did; none when the rows cannot say in time.
func (m *monitor) saleReasons(ctx context.Context, sold []string) map[string]string {
	if len(sold) == 0 {
		return nil
	}
	var reasons map[string]string
	err := m.ofTables(ctx, func(ctx context.Context) (err error) {
		reasons, err = m.rows.SaleReasons(ctx, sold)
		return err
	})
	if err != nil {
		if ctx.Err() == nil {
			m.log.Warn(fmt.Sprintf("Could not read WATA's sales of %s: %s", listOf(sold), broker.Repr(err)))
		}
		return nil
	}
	return reasons
}

// adopt gives a row back to the positions Saxo holds that WATA bought and lost: listed once the trader had stopped looking
// for it, or bought as it was stopped. They are then sold like the others. One WATA did not buy is named once, and left
// alone.
func (m *monitor) adopt(ctx context.Context, held positions) error {
	now := now()
	var managed []postgres.OpenPosition
	var err error
	m.aside(func() { managed, err = m.rows.OpenPositions(ctx) })
	if err != nil {
		return err
	}
	recorded := ids{}
	for _, one := range managed {
		recorded[one.ID] = true
	}
	unrecorded := held.but(func(id string) bool { return recorded[id] || m.sales.UnderWay(id) || m.sales.Ended(id) })
	for id := range m.lost {
		if !unrecorded.lists(id) {
			delete(m.lost, id)
		}
	}
	var orders []string // that opened those lost for long enough, each with its positions
	opened := map[string][]*saxo.Position{}
	for i := range unrecorded {
		one := &unrecorded[i]
		since, seen := m.lost[one.ID]
		if !seen {
			since = now
			m.lost[one.ID] = now
		}
		switch {
		case now-since < lostFor:
		case one.OrderID == "":
			m.leaveAlone(ctx, one)
		default:
			if opened[one.OrderID] == nil {
				orders = append(orders, one.OrderID)
			}
			opened[one.OrderID] = append(opened[one.OrderID], one)
		}
	}
	if len(orders) == 0 {
		return nil
	}
	var purchases map[string]postgres.Purchase
	m.aside(func() { purchases, err = m.rows.Purchases(ctx, orders) })
	if err != nil {
		return err
	}
	var wrong []error // one that fails keeps none of the others from being taken back
	for _, order := range orders {
		for _, one := range opened[order] {
			purchase, ours := purchases[order]
			request := ""
			if !ours {
				if purchase, request, err = m.unanswered(ctx, one); err != nil {
					wrong = append(wrong, err)
					continue
				}
			}
			if !ours && request == "" {
				m.leaveAlone(ctx, one)
				continue
			}
			wrong = append(wrong, m.takeBack(ctx, one, purchase.Direction, request))
		}
	}
	return errors.Join(wrong...)
}

// takeBack gives a position its row. request is the purchase without an answer that it came of, "" when Saxo's was known.
func (m *monitor) takeBack(ctx context.Context, one *saxo.Position, direction, request string) error {
	row, err := rowOf(one, direction)
	if err == nil {
		m.aside(func() { err = m.rows.RecordPosition(ctx, row) })
	}
	if err != nil {
		return err
	}
	delete(m.lost, one.ID)
	delete(m.foreign, one.ID)
	if request != "" {
		m.matched[request] = true
	}
	m.log.Warn(fmt.Sprintf("Adopted position %s (order %s), which had no row.", one.ID, one.OrderID))
	return m.tell(ctx, fmt.Sprintf("Position %s (%s), bought by WATA (order %s), had no record: WATA manages it again (stops, the day's close).",
		one.ID, nameOf(one.Raw), one.OrderID))
}

// unanswered finds the purchase that a position came of when its answer never arrived, "" for none: one of the same turbo,
// of as many or more, that left shortly before the position was opened. Each gives one position.
func (m *monitor) unanswered(ctx context.Context, one *saxo.Position) (of postgres.Purchase, request string, err error) {
	at, amount := boughtAt(one), one.Amount.Float()
	if at == 0 || one.UIC == nil || amount <= 0 {
		return of, "", nil
	}
	var sent []postgres.Unanswered
	m.aside(func() {
		sent, err = m.rows.UnansweredPurchases(ctx, pytime.FromTimestamp(at-boughtWithin, time.UTC))
	})
	if err != nil {
		return of, "", err
	}
	for _, purchase := range sent {
		if purchase.UIC == *one.UIC && amount <= purchase.Amount && !m.matched[purchase.ID] && pytime.Timestamp(purchase.RequestedAt) <= at+clocksApart {
			return purchase.Purchase, purchase.ID, nil
		}
	}
	return of, "", nil
}

// leaveAlone says once that a position is not WATA's. Whether it is goes on being asked: the row of its purchase may come
// late, after the database was lost.
func (m *monitor) leaveAlone(ctx context.Context, one *saxo.Position) {
	delete(m.lost, one.ID)
	if m.foreign[one.ID] {
		return
	}
	m.foreign[one.ID] = true
	m.log.Info(fmt.Sprintf("Position %s at Saxo was not bought by WATA: left alone.", one.ID))
	m.tellBeside(ctx, fmt.Sprintf("Position %s (%s) at Saxo was not bought by WATA: WATA leaves it alone.", one.ID, nameOf(one.Raw)))
}

// rowOf is the row of a position that Saxo holds, as the trader writes one for a position it bought. Its direction is that
// of its purchase, else the one its turbo's name says.
func rowOf(p *saxo.Position, direction string) (postgres.Position, error) {
	price, whole := p.OpenPrice.Float(), int(p.Amount.Float())
	total := p.Amount.Float() * price
	row := postgres.Position{
		ID: p.ID, Direction: direction, Amount: &whole, OpenPrice: &price, OpenTotal: &total, OrderID: p.OrderID, Related: p.Resting,
		Instrument: postgres.Instrument{Name: p.Name, Symbol: p.Symbol, Currency: p.Currency, UIC: p.UIC},
	}
	if !turbo.Direction(direction).Known() {
		row.Direction = ""
		words := ""
		if p.Name != nil {
			words = " " + strings.ToLower(*p.Name) + " "
		}
		for _, one := range [...]turbo.Direction{turbo.Short, turbo.Long} {
			if strings.Contains(words, " "+string(one)+" ") {
				row.Direction = string(one)
				break
			}
		}
	}
	var err error
	row.OpenedAt, err = postgres.Moment(p.OpenedAt, "execution_time_open")
	return row, err
}

// nameOf is the name of what a position is of, as the messages give it.
func nameOf(raw *pyjson.Object) string {
	display := raw.In("DisplayAndFormat")
	if !display.Has("Description") {
		return "N/A"
	}
	return pytext.Str(display.Get("Description"))
}
