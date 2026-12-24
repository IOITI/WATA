package monitor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/postgres"
)

// What the tables say of the positions held. A sale never waits for them for long: they are given a second, and while they
// do not answer, what they said last stands.

func (m *monitor) resting() bool { return time.Now().Before(m.restUntil) }

func (m *monitor) rest() { m.restUntil = time.Now().Add(tablesRest) }

// ofTables asks something of the tables, for as long as a sale may be held back.
func (m *monitor) ofTables(ctx context.Context, ask func(ctx context.Context) error) (err error) {
	m.aside(func() {
		ctx, cancel := context.WithTimeout(ctx, tablesWithin)
		defer cancel()
		err = ask(ctx)
	})
	return err
}

// readManaged gives the positions WATA holds and the result of its day, nil while that is not known: the last ones read
// while the tables do not answer. Only the very first read has nothing to stand for it.
func (m *monitor) readManaged(ctx context.Context) ([]postgres.OpenPosition, *float64, error) {
	if m.resting() && m.known {
		return m.managed, m.today, nil
	}
	var managed []postgres.OpenPosition
	var today float64
	var unread, unknown error
	_ = m.ofTables(ctx, func(ctx context.Context) error {
		var both sync.WaitGroup
		both.Go(func() { managed, unread = m.rows.OpenPositions(ctx) })
		both.Go(func() { today, unknown = m.rows.PercentToday(ctx) })
		both.Wait()
		return nil
	})
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	switch { // they are waited for together: one that is late has both late
	case late(unread):
		unknown = unread
	case late(unknown):
		unread = unknown
	}
	if unread != nil {
		m.rest()
		if !m.known {
			return nil, nil, unread
		}
		m.log.Warn(fmt.Sprintf("Could not read open positions from DB (%s); using the last known ones.", broker.Repr(unread)))
	} else {
		m.managed, m.known = managed, true
	}
	if unknown != nil {
		m.log.Warn(fmt.Sprintf("Could not read today's realized percent from DB (%s); using the last known one.", broker.Repr(unknown)))
	} else {
		m.today = &today
	}
	return m.managed, m.today, nil
}

func late(err error) bool { return errors.Is(err, context.DeadlineExceeded) }

// bestOf is the best result a position reached so far, nil while its row cannot be read. It is read once: only the monitor
// writes it.
func (m *monitor) bestOf(ctx context.Context, id string) *float64 {
	if best := m.watching(id).best; best != nil {
		return best
	}
	if m.resting() {
		return nil
	}
	var best float64
	err := m.ofTables(ctx, func(ctx context.Context) (err error) {
		best, err = m.rows.BestOf(ctx, id)
		return err
	})
	if err != nil {
		if ctx.Err() == nil {
			m.rest()
			m.log.Warn(fmt.Sprintf("Could not read max performance of %s: %s", id, broker.Repr(err)))
		}
		return nil
	}
	one := m.watching(id)
	if one.best == nil { // a better one may have been reached while the row was read
		one.best = &best
	}
	return one.best
}

// unsaved are the results, the best or the worst, that the tables do not have yet, in the order the positions reached one.
type unsaved []result

type result struct {
	id      string
	percent float64
}

func (all *unsaved) put(id string, percent float64) {
	if at := slices.IndexFunc(*all, func(one result) bool { return one.id == id }); at >= 0 {
		(*all)[at].percent = percent
		return
	}
	*all = append(*all, result{id, percent})
}

// saved takes one out once it is written, unless another was reached meanwhile.
func (all *unsaved) saved(written result) {
	*all = slices.DeleteFunc(*all, func(one result) bool { return one == written })
}

func (all *unsaved) forget(gone func(id string) bool) {
	*all = slices.DeleteFunc(*all, func(one result) bool { return gone(one.id) })
}

// save writes the best and the worst results that the tables do not have yet, and gives the best ones it wrote. What a
// table did not take is written with the next look. failed is how many did not go.
func (m *monitor) save(ctx context.Context) (best []result, failed int) {
	if len(m.best) == 0 && len(m.worst) == 0 {
		return nil, 0
	}
	m.aside(func() { m.saving <- struct{}{} })
	defer func() { <-m.saving }()
	best, err := m.write(ctx, &m.best, "max-perf", m.rows.KeepBest)
	if err != nil {
		failed++
	}
	if _, err := m.write(ctx, &m.worst, "min-perf", m.rows.KeepWorst); err != nil {
		failed++
	}
	return best, failed
}

func (m *monitor) write(ctx context.Context, all *unsaved, what string, keep func(ctx context.Context, id string, percent float64) error) (written []result, err error) {
	for _, one := range slices.Clone(*all) {
		if m.resting() || ctx.Err() != nil {
			break
		}
		if err := m.ofTables(ctx, func(ctx context.Context) error { return keep(ctx, one.id, one.percent) }); err != nil {
			if ctx.Err() == nil {
				m.rest()
				m.log.Error(fmt.Sprintf("Failed %s update for %s: %s", what, one.id, broker.Repr(err)))
			}
			return written, err
		}
		written = append(written, one)
		all.saved(one)
	}
	return written, nil
}
