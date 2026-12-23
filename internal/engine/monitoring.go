package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	measuresWithin = 5 * time.Second
	purgeWithin    = 2 * time.Minute
	// An hour of ticks waits for the database at most. Past it, the oldest go.
	mostWaiting   = 360
	ticksPerWrite = 60
)

// measures is where the ticks and the runs are kept: a postgres.DB.
type measures interface {
	WriteMonitoring(ctx context.Context, ticks []postgres.EngineTick, runs []postgres.RuleRun) error
	PurgeMonitoring(ctx context.Context, before time.Time) (removed int64, err error)
}

// monitoring writes what the engine measured of itself, beside the ticks and in none's way: a slow database makes the rows
// wait, then the oldest go, counted. They are kept for some days; the older ones are removed as the engine starts and
// after each restart of the rules.
type monitoring struct {
	store measures
	days  int
	log   *slog.Logger
	wake  chan struct{} // a turn for run, asked for with busy set

	mu       sync.Mutex
	waiting  []measured
	purgeDue bool
	busy     chan struct{} // closed once the turn asked for is over; nil without one
	dropped  int           // the ticks that were never written
	written  time.Time     // when the last one was
	purged   time.Time
	failure  string // the last one, "" once a write went well
	said     string // the failure the log has already
}

// measured is a tick with its runs.
type measured struct {
	tick postgres.EngineTick
	runs []postgres.RuleRun
}

func newMonitoring(store measures, days int, log *slog.Logger) *monitoring {
	return &monitoring{store: store, days: days, log: log, wake: make(chan struct{}, 1), purgeDue: true}
}

// run writes until ctx ends.
func (m *monitoring) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
			m.turn(ctx)
		}
	}
}

// add hands a tick over, and returns at once.
func (m *monitoring) add(tick postgres.EngineTick, runs []postgres.RuleRun) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.waiting = append(m.waiting, measured{tick, runs})
	m.purgeDue = m.purgeDue || tick.Restarted
	if over := len(m.waiting) - mostWaiting; over > 0 {
		m.waiting = append([]measured(nil), m.waiting[over:]...)
		m.dropped += over
	}
	m.ask()
}

// ask asks for a turn, unless there is one or nothing to do. m.mu is held.
func (m *monitoring) ask() {
	if m.busy == nil && (len(m.waiting) > 0 || m.purgeDue) {
		m.busy = make(chan struct{})
		m.wake <- struct{}{}
	}
}

// flush gives what waits a chance to be written, as the engine stops.
func (m *monitoring) flush(within time.Duration) {
	m.mu.Lock()
	m.ask()
	over := m.busy
	m.mu.Unlock()
	if over == nil {
		return
	}
	select {
	case <-over:
	case <-time.After(within):
	}
}

// turn writes all that waits, then removes what is too old when that is due.
func (m *monitoring) turn(ctx context.Context) {
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		close(m.busy)
		m.busy = nil
	}()
	for {
		ticks, runs := m.take()
		if len(ticks) == 0 {
			break
		}
		if err := m.write(ctx, ticks, runs); err != nil {
			// Not tried again: a database that refuses them would be asked for ever. The next tick tries its own.
			m.fail(ctx, err, len(ticks))
			return
		}
		m.note(func() { m.written, m.failure = pytime.Now(), "" })
	}
	if m.due() {
		m.purge(ctx)
	}
}

func (m *monitoring) take() (ticks []postgres.EngineTick, runs []postgres.RuleRun) {
	m.mu.Lock()
	defer m.mu.Unlock()
	batch := m.waiting[:min(ticksPerWrite, len(m.waiting))]
	m.waiting = m.waiting[len(batch):]
	for _, one := range batch {
		ticks, runs = append(ticks, one.tick), append(runs, one.runs...)
	}
	return ticks, runs
}

func (m *monitoring) write(ctx context.Context, ticks []postgres.EngineTick, runs []postgres.RuleRun) error {
	ctx, cancel := context.WithTimeout(ctx, measuresWithin)
	defer cancel()
	return m.store.WriteMonitoring(ctx, ticks, runs)
}

func (m *monitoring) due() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.purgeDue
}

// purge removes what is older than the days kept. When it fails it is still due, after the rows of the next tick.
func (m *monitoring) purge(ctx context.Context) {
	purging, cancel := context.WithTimeout(ctx, purgeWithin)
	defer cancel()
	removed, err := m.store.PurgeMonitoring(purging, pytime.Now().AddDate(0, 0, -m.days))
	if err != nil {
		m.fail(ctx, err, 0)
		return
	}
	m.note(func() { m.purgeDue, m.purged = false, pytime.Now() })
	if removed > 0 {
		m.log.Info(fmt.Sprintf("TA engine: %d measure(s) older than %d day(s) removed.", removed, m.days))
	}
}

func (m *monitoring) note(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

// fail notes a failure, and the ticks it lost, and says it once. One of the engine's stop is no failure.
func (m *monitoring) fail(ctx context.Context, err error, lost int) {
	why := named(err)
	if errors.Is(err, context.DeadlineExceeded) {
		why = "TimeoutError (no answer in time)"
	}
	m.mu.Lock()
	again := why == m.said || ctx.Err() != nil
	m.dropped += lost
	m.failure, m.said = pytext.Head(why, detailCharacters), why
	m.mu.Unlock()
	if !again {
		m.log.Warn("The TA engine's measures of itself could not be written: " + why)
	}
}

// figures is what the engine says of its measures, in its state.
func (m *monitoring) figures() *pyjson.Object {
	m.mu.Lock()
	defer m.mu.Unlock()
	return pyjson.Obj(
		"days", m.days, "waiting", len(m.waiting), "dropped", m.dropped,
		"written_at", inSeconds(m.written), "purged_at", inSeconds(m.purged), "error", orNull(m.failure),
	)
}

// inSeconds is a moment as the figures have it; null for one that has not come.
func inSeconds(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return pytime.Timestamp(t)
}

// named is a failure with the name of its kind, as the engine's state and its measures show one. Python's name for a wait
// that was too long has no words after it.
func named(err error) string {
	kind := postgres.Kind(err)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return kind + ": "
	case strings.Contains(kind, " "): // no name, but the words of what is not met in a normal day
		return err.Error()
	}
	return kind + ": " + err.Error()
}
