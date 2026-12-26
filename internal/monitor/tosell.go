package monitor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
)

// What is to be sold is kept in a table too, so that the monitor that starts after this one goes on with it: after a crash, or
// on the server that takes over. A threshold that was crossed is judged again on the next quote; a sale that somebody asked
// for, or that the trader handed over, would otherwise be forgotten.

const (
	// tableWithin is how long that table has to be read in, or written.
	tableWithin = 10 * time.Second
	// looksFirstFor is how many seconds a monitor whose server has just taken the lead looks for a sale at work at Saxo before
	// each of its own, the urgent ones too: the server before it may have sent one that it did not live to write down.
	looksFirstFor = 60.0
)

// table is what is known of the table of the positions to be sold.
type table struct {
	kept  bool   // this monitor keeps it, once it has begun to
	read  bool   // what the monitor before left in it was taken up: nothing is written in it before that
	holds string // the positions in it, as signed says them
	busy  bool   // it is being read or written
	said  bool   // that it could not be, until it can again
}

// takeUp goes on with the sales that the monitor before this one had not ended, once Saxo lists what it holds. When the table
// cannot be read now, it is at a look to come: no sale waits for it.
func (m *monitor) takeUp(ctx context.Context) {
	m.mu.Lock()
	m.toSell.kept, m.toSell.busy = true, true
	m.mu.Unlock()
	m.withTable(ctx, m.readToSell)
}

// keepToSell writes down what is to be sold now, once it changed, beside the sales. What failed, or came meanwhile, is for the
// next look, a second later.
func (m *monitor) keepToSell(ctx context.Context) {
	do := m.readToSell
	switch {
	case !m.toSell.kept || m.toSell.busy:
		return
	case m.toSell.read:
		wanted := make([]postgres.ToSell, len(m.intents))
		for i, one := range m.intents {
			wanted[i] = postgres.ToSell{PositionID: one.id, Direction: one.direction, Reason: one.reason, Since: pytime.FromTimestamp(one.since, time.UTC)}
		}
		if signed(wanted) == m.toSell.holds {
			return
		}
		do = func(ctx context.Context) (func(), error) {
			return func() { m.toSell.holds = signed(wanted) }, m.rows.ReplaceToSell(ctx, wanted)
		}
	}
	m.toSell.busy = true
	ctx = context.WithoutCancel(ctx)
	m.sales.Beside("Keeping the positions to be sold failed", func() { m.withTable(ctx, do) })
}

// withTable reads or writes the table, then notes what came of it, alone with what is known of the positions. That it failed is
// said once, until it works again.
func (m *monitor) withTable(ctx context.Context, do func(ctx context.Context) (then func(), err error)) {
	then, err := func() {}, error(nil)
	defer func() { // whatever happened: it is for the next look
		m.mu.Lock()
		defer m.mu.Unlock()
		m.toSell.busy = false
		if err == nil {
			then()
		} else if !m.toSell.said {
			m.main.Warn("The table of the positions to be sold cannot be reached, which is tried again until it is: " + broker.Repr(err))
		}
		m.toSell.said = err != nil
	}()
	ctx, end := context.WithTimeout(ctx, tableWithin)
	defer end()
	then, err = do(ctx)
}

// readToSell takes up what the table holds. For none of these is it known whether Saxo had an order already: that is looked for
// before one is sent.
func (m *monitor) readToSell(ctx context.Context) (func(), error) {
	found, err := m.rows.ToSell(ctx)
	return func() {
		m.toSell.read, m.toSell.holds = true, signed(found)
		for _, row := range found {
			since := pytime.Timestamp(row.Since)
			one := m.intents.want(intent{id: row.PositionID, direction: row.Direction, reason: row.Reason}, now())
			one.since, one.urgent, one.left = min(one.since, since), false, true
			m.main.Warn(fmt.Sprintf("Position %s was still to be sold (%s) as the position monitor before this one ended: taken up.", one.id, row.Reason))
		}
	}, err
}

// signed tells what the table holds from what it is to hold.
func signed(all []postgres.ToSell) string {
	ids := make([]string, len(all))
	for i, one := range all {
		ids[i] = one.PositionID
	}
	return strings.Join(ids, " ")
}
