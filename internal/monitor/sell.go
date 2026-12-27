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
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
)

// elsewhereFor is how many seconds a position that another service is selling is left to it.
const elsewhereFor = 2

// endOfDay is the reason of a sale of what is still held once the day is over.
const endOfDay = "Explicit Close (End of day)"

// outcome is what a try to sell a position came to, in the words of the lines.
type outcome struct {
	id, status string
	failed     bool
}

const sent = "Close order sent"

// keepFlat is what is done every second, whether prices come or not: an issuer that stops quoting brings none. What is held
// once the day is over, or into a US release, is to be sold; a position is judged on the index between two of its quotes;
// and the sales that are due are tried.
func (m *monitor) keepFlat(ctx context.Context) {
	at, now := m.latest.but(m.sales.Ended), now()
	m.endSold(ctx, at)
	m.judgeBetween(ctx, at, now)
	over := m.settings.closed(now)
	why := endOfDay
	if !over {
		why = m.settings.flat(now)
	}
	if why != "" && len(at) > 0 { // with nothing listed there is nothing to read: a night costs no query
		managed, _, err := m.readManaged(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.log.Warn(fmt.Sprintf("Could not read the managed positions to keep them flat: %s", broker.Repr(err)))
		}
		for _, one := range managed {
			if at.lists(one.ID) && m.intents.of(one.ID) == nil {
				m.sellInTime(ctx, one, why, over, now)
			}
		}
	}
	m.sellDue(ctx, at, now)
}

// sellInTime decides a sale that comes with time. None is urgent: another sale of it may be at work already, the
// scheduler's or the trader's.
func (m *monitor) sellInTime(ctx context.Context, one postgres.OpenPosition, why string, over bool, now float64) {
	if !over {
		m.intents.want(intent{id: one.ID, direction: one.Direction, reason: ofPerformance(why)}, now)
		return
	}
	m.intents.want(intent{id: one.ID, direction: one.Direction, reason: why}, now)
	m.tellBeside(ctx, fmt.Sprintf("Position %s was still open after the day's close (%s): WATA sells it.",
		one.ID, m.settings.clock(m.settings.saleMoment(now), "15:04")))
}

// closing is what a close that was asked for came to.
type closing struct {
	sold    bool
	failed  bool
	pending bool // it is to be sold still: tried again until Saxo no longer lists it
}

// said is what the line of a close says it came to.
func (c closing) said(id string) string {
	sold, failed, ids := 0, 0, []any{}
	if c.sold {
		sold, ids = 1, []any{id}
	}
	if c.failed {
		failed = 1
	}
	return pytext.ReprOf(pyjson.Obj("closed_initiated_count", sold, "errors_count", failed, "closed_position_ids", ids, "pending", c.pending))
}

// requestClose sells a position somebody asks to be sold, and goes on until Saxo no longer lists it. Neither sold nor
// pending, it is not open.
func (m *monitor) requestClose(ctx context.Context, id, reason string) (closing, error) {
	var managed []postgres.OpenPosition
	var at []saxo.Position
	var err error
	m.aside(func() { managed, err = m.rows.OpenPositions(ctx) })
	if err != nil {
		return closing{}, err
	}
	which := slices.IndexFunc(managed, func(one postgres.OpenPosition) bool { return one.ID == id })
	if which < 0 {
		return closing{}, nil
	}
	m.aside(func() { at, err = m.broker.Positions(ctx) })
	if err != nil {
		return closing{}, err
	}
	p := positions(at).of(id)
	if p == nil || m.sales.Ended(id) {
		return closing{}, nil
	}
	now := now()
	decided := m.intents.want(intent{id: id, direction: managed[which].Direction, reason: reason}, now)
	m.keepToSell(ctx)
	if m.sales.UnderWay(id) || now < decided.nextAt {
		return closing{pending: true}, nil // a sale of it is on its way, or waits for its next try
	}
	tried := m.attempt(ctx, decided, p, now, func() {})
	if ctx.Err() != nil {
		return closing{}, ctx.Err()
	}
	if tried != nil && tried.status == sent {
		return closing{sold: true}, nil
	}
	return closing{failed: true, pending: true}, nil
}

// sellDue tries the sales that are due, the oldest decided first and a few at a time, and gives what each came to and how
// many failed.
func (m *monitor) sellDue(ctx context.Context, at positions, now float64) (tried []outcome, failed int) {
	m.keepToSell(ctx)
	due := m.intents.due(now, at.lists)
	due = slices.DeleteFunc(due, func(one *intent) bool { return m.sales.UnderWay(one.id) })
	if len(due) == 0 {
		return nil, 0
	}
	all := make([]*outcome, len(due))
	m.aside(func() {
		program.InTurn(due, broker.AtOnce, func(i int, one *intent, onItsWay func()) {
			m.mu.Lock()
			defer m.mu.Unlock()
			all[i] = m.attempt(ctx, one, at.of(one.id), now, onItsWay)
		})
	})
	for _, one := range all {
		if one == nil {
			continue
		}
		tried = append(tried, *one)
		if one.failed {
			failed++
		}
	}
	return tried, failed
}

// attempt is a try to sell a position. The first, for a threshold just crossed, asks nothing of Saxo before it sells; any
// other looks for a sale at work there already, with which a new one would only compete, and so does each for a while once
// this server took the lead from another. It gives nothing when the position is being sold by another, or the service is
// stopping.
//
// The position is claimed before anything is waited for, and given back when the sale fails. Once Saxo has the order,
// that is noted with the claim still held: whoever comes next finds the position being sold, or its intent waiting for the
// order to be filled, and never neither.
func (m *monitor) attempt(ctx context.Context, one *intent, p *saxo.Position, now float64, onItsWay func()) *outcome {
	if m.stopping || m.sales.UnderWay(one.id) {
		return nil
	}
	if !p.CanBeClosed {
		m.failed(ctx, one, "Saxo says it cannot be closed now", now)
		return &outcome{one.id, "Skipped (Cannot Be Closed)", true}
	}
	if !m.sales.Claim(one.id) {
		return nil
	}
	m.inHand.Add(1)
	defer m.inHand.Done()
	direction := one.direction
	var working []string
	var trace *broker.Trace
	err := fault.Try(func() (err error) {
		if one.attempts > 0 || one.taken || !one.urgent || now < m.looksFirst {
			onItsWay() // these looks do not wait for one another
			if working = m.atWork(ctx, p); ctx.Err() != nil || len(working) > 0 {
				return ctx.Err()
			}
		}
		m.aside(func() { trace, err = m.sales.Sell(saxo.WhenInLine(ctx, onItsWay), *p, one.id, direction, one.reason) })
		return err
	})
	switch {
	case ctx.Err() != nil && err != nil:
		return nil // cut by the stop, which said so
	case errors.Is(err, broker.ErrElsewhere): // the trader sells it: it is looked at again shortly, sold or not
		m.sales.Release(one.id)
		m.log.Info(fmt.Sprintf("Position %s is being sold by another service.", one.id))
		one.nextAt, one.urgent = now+elsewhereFor, false // its order may be at work by then: it is looked for first
		return nil
	case err != nil:
		m.sales.Release(one.id)
		m.log.Error(fmt.Sprintf("Failed to close %s: %s", one.id, fault.Told(err)))
		m.failed(ctx, one, broker.Words(err), now)
		return &outcome{one.id, "Failed: " + err.Error(), true}
	case len(working) > 0:
		m.sales.Release(one.id)
		m.failed(ctx, one, fmt.Sprintf("A sale is still working at Saxo (order %s): waiting for it to be filled", strings.Join(working, ", ")), now)
		return &outcome{one.id, "Waiting for a working sale", false}
	}
	m.intents.accepted(one.id, now)
	m.sales.BookLater(one.id, one.reason, trace)
	return &outcome{one.id, sent, false}
}

// atWork are the orders at Saxo that sell a position already; none when Saxo cannot say. What rests on the position itself, as its
// protective stop, waits for a price of its own: a sale takes it back first.
func (m *monitor) atWork(ctx context.Context, p *saxo.Position) []string {
	var orders []saxo.OpenOrder
	var err error
	m.aside(func() { orders, err = m.broker.OpenOrders(ctx) })
	if err != nil {
		if ctx.Err() == nil {
			m.log.Warn(fmt.Sprintf("Could not list the orders working at Saxo: %s", broker.Repr(err)))
		}
		return nil
	}
	side := saxo.Buy
	if p.Amount.Float() > 0 {
		side = saxo.Sell
	}
	var working []string
	for _, one := range orders {
		if p.UIC != nil && one.UIC == *p.UIC && one.Side == side && one.ID != "" && !slices.Contains(p.Resting, one.ID) {
			working = append(working, one.ID)
		}
	}
	return working
}

// failed notes a try that sold nothing, and has the operator told: at the first, then less and less often.
func (m *monitor) failed(ctx context.Context, one *intent, why string, now float64) {
	if !m.intents.failed(one.id, why, now) {
		return
	}
	text := fmt.Sprintf("Could not sell position %s (%s): %s. WATA keeps trying until Saxo no longer lists it.", one.id, one.reason, why)
	if one.attempts != 1 {
		text = fmt.Sprintf("Position %s still not sold after %d attempts since %s (%s). Last: %s",
			one.id, one.attempts, m.settings.clock(one.since, time.TimeOnly), one.reason, why)
	}
	m.tellBeside(ctx, text)
}

// endSold forgets the sales of the positions that Saxo no longer lists, and tells how those that had failed ended.
func (m *monitor) endSold(ctx context.Context, at positions) {
	for _, one := range m.intents.gone(at.lists) {
		if one.attempts > 0 {
			m.tellBeside(ctx, fmt.Sprintf("Position %s is no longer open at Saxo, after %d failed attempt(s) to sell it (%s).", one.id, one.attempts, one.reason))
		}
	}
}

// stop has no sale started any more, and waits for those under way, a time at most: one cut between Saxo taking it and WATA
// writing it down would leave a position closed that nobody knows of. It says whether none is left.
func (m *monitor) stop(within time.Duration) bool {
	m.mu.Lock()
	m.stopping = true
	m.mu.Unlock()
	none := make(chan struct{})
	go func() {
		m.inHand.Wait()
		close(none)
	}()
	select {
	case <-none:
		return true
	case <-time.After(within):
		return false
	}
}
