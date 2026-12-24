package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
)

// kept is where the measures go in a test: how many ticks each write had, and what was removed.
type kept struct {
	writes  []int
	removed []time.Time // everything before
	takes   time.Duration
	fails   error
	first   time.Time // tick written
	old     int64     // the rows there are to remove
}

func (k *kept) WriteMonitoring(ctx context.Context, ticks []postgres.EngineTick, _ []postgres.RuleRun) error {
	if k.first.IsZero() {
		k.first = ticks[0].At
	}
	k.writes = append(k.writes, len(ticks))
	if pauseOf(ctx, k.takes) != nil {
		return ctx.Err()
	}
	return k.fails
}

func (k *kept) PurgeMonitoring(_ context.Context, before time.Time) (int64, error) {
	k.removed = append(k.removed, before)
	return k.old, k.fails
}

// counted is a log by the number of its lines.
type counted struct {
	slog.Handler
	lines *[]string
}

func (c counted) Handle(_ context.Context, record slog.Record) error {
	*c.lines = append(*c.lines, record.Message)
	return nil
}

func measuring(t *testing.T, store measures) (m *monitoring, lines *[]string) {
	lines = new([]string)
	m = newMonitoring(store, 7, slog.New(counted{slog.Default().Handler(), lines}))
	go m.run(t.Context())
	return m, lines
}

func ended(at time.Time) postgres.EngineTick { return postgres.EngineTick{At: at} }

// A tick hands its measures over and goes on: the next one is never held by the database.
func TestMeasuresAreWrittenBesideTheTicks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &kept{takes: 3 * time.Second}
		m, _ := measuring(t, store)
		begun := time.Now()
		for range 4 {
			m.add(ended(begun), nil)
			synctest.Wait()
		}
		if since := time.Since(begun); since != 0 {
			t.Errorf("four ticks were held for %v", since)
		}
		m.flush(time.Minute)
		// One write at a time: the three that came during the first go together.
		if got := fmt.Sprint(store.writes); got != "[1 3]" {
			t.Error(got)
		}
		if len(store.removed) != 1 || !store.removed[0].Equal(time.Now().AddDate(0, 0, -7)) {
			t.Errorf("removed before %v", store.removed)
		}
	})
}

func TestTheOldestMeasuresGoWhenTheDatabaseIsTooSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &kept{}
		m := newMonitoring(store, 7, slog.New(slog.DiscardHandler)) // nothing writes yet
		begun := time.Now()
		for i := range 365 {
			m.add(ended(begun.Add(time.Duration(i)*pine.EngineTick)), nil)
		}
		if m.dropped != 5 || len(m.waiting) != 360 {
			t.Errorf("%d dropped, %d waiting", m.dropped, len(m.waiting))
		}
		go m.run(t.Context())
		m.flush(time.Minute)
		if got := fmt.Sprint(store.writes); got != "[60 60 60 60 60 60]" || !store.first.Equal(begun.Add(50*time.Second)) {
			t.Error(got, "from", store.first)
		}
	})
}

// Rows that were refused, or that got no answer, are lost and counted: the next tick tries its own.
func TestMeasuresThatAreRefusedAreNotWrittenAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &kept{fails: errors.New("the database is gone")}
		m, lines := measuring(t, store)
		for range 2 {
			m.add(ended(time.Now()), nil)
			synctest.Wait()
		}
		if m.dropped != 2 || m.failure == "" || len(store.removed) != 0 {
			t.Errorf("%d dropped, %q, removed %v", m.dropped, m.failure, store.removed)
		}
		store.fails = nil
		m.add(ended(time.Now()), nil)
		synctest.Wait()
		// What is too old goes once the rows are written, late as it is.
		if m.dropped != 2 || m.failure != "" || len(store.removed) != 1 {
			t.Errorf("%d dropped, %q, removed %v", m.dropped, m.failure, store.removed)
		}
		if len(*lines) != 1 {
			t.Errorf("the failure is said once, not %q", *lines)
		}
		store.takes = time.Hour
		m.add(ended(time.Now()), nil)
		time.Sleep(measuresWithin)
		synctest.Wait()
		if m.dropped != 3 || m.failure != "TimeoutError (no answer in time)" {
			t.Errorf("%d dropped, %q", m.dropped, m.failure)
		}
	})
}

// Those that waited behind them are tried once more as the engine stops.
func TestTheMeasuresLeftWaitingAreWrittenAtTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &kept{fails: errors.New("the database is gone")}
		m := newMonitoring(store, 7, slog.New(slog.DiscardHandler))
		for range ticksPerWrite + 1 {
			m.add(ended(time.Now()), nil)
		}
		go m.run(t.Context())
		synctest.Wait()
		store.fails = nil
		m.flush(time.Minute)
		if got := fmt.Sprint(store.writes, m.dropped, len(m.waiting)); got != "[60 1] 60 0" {
			t.Error(got)
		}
	})
}

func TestOldMeasuresGoAtEachRestartOfTheRules(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &kept{old: 1}
		m, lines := measuring(t, store)
		for _, restarted := range []bool{false, false, true, false} {
			m.add(postgres.EngineTick{At: time.Now(), Restarted: restarted}, nil)
			synctest.Wait()
		}
		if len(store.removed) != 2 {
			t.Errorf("removed %d times", len(store.removed))
		}
		if len(*lines) != 2 || (*lines)[0] != "TA engine: 1 measure(s) older than 7 day(s) removed." {
			t.Errorf("said %q", *lines)
		}
	})
}

// The engine stops without waiting for a database that does not answer.
func TestTheLastMeasuresAreWaitedForAMoment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := measuring(t, &kept{takes: time.Hour})
		m.add(ended(time.Now()), nil)
		begun := time.Now()
		m.flush(2 * time.Second)
		if waited := time.Since(begun); waited != 2*time.Second {
			t.Errorf("waited %v", waited)
		}
	})
}
