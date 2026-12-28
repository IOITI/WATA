package trader

import (
	"context"
	"fmt"
	"log/slog"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/schema"
	"github.com/IOITI/wata/internal/turbo"
)

// slowRehearsal is how long a rehearsal may take before it is said in the log.
const slowRehearsal = 50 * time.Millisecond

// keepReady does, on a timer and between two signals, what the next one would otherwise pay for: a connection to Saxo that
// is open, a login that is valid, a balance that may be sized on, and the way to an order gone through once more. A signal
// comes every few hours, and what it runs through has gone cold by then: the server's host takes back the memory that is
// left alone.
func (t *trader) keepReady(ctx context.Context, every time.Duration) {
	for {
		_ = pause.For(ctx, every)
		if ctx.Err() != nil {
			return
		}
		t.readyOnce(ctx)
	}
}

// readyOnce does it once. A part that goes wrong leaves the others: the account's guard and the watch come last.
func (t *trader) readyOnce(ctx context.Context) {
	power := 0.0
	err := fault.Try(func() (err error) {
		mark, flat := t.balance.mark(), t.nothingOpen(ctx)
		if power, err = t.balance.refresh(ctx); ctx.Err() != nil {
			return err // the trader stops
		}
		t.balance.prove(mark, flat && err == nil && t.nothingOpen(ctx))
		return err
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		t.log.Warn("Saxo keep-warm call failed: " + fault.Told(err))
	} else {
		// A signal in hand may have an order at Saxo that no row has yet.
		flat := func() bool { return !t.inHand.Load() && t.balance.stands(true) }
		if err := fault.Try(func() error { return t.buyer.loss.look(ctx, power, flat) }); err != nil && ctx.Err() == nil {
			t.log.Warn("What the day may still lose could not be worked out: " + fault.Told(err))
		}
	}
	if !t.inHand.Load() {
		fault.Guard(t.log, "A signal's way could not be rehearsed", func() {
			if took := rehearse(ctx, t.rehearsal(power), t.inHand.Load); ctx.Err() == nil && took.clock > slowRehearsal {
				t.log.Info("Rehearsing a signal's way to an order took " + took.String() + ".")
			}
		})
	}
	if t.settings.entry.Guard.On() {
		err := fault.Try(func() error {
			_, err := t.checks.guard.watch(ctx, t.lastWorth())
			return err
		})
		if err != nil && ctx.Err() == nil {
			t.log.Error("The account guard could not be checked: " + fault.Told(err))
		}
	}
	fault.Guard(t.log, "Trader watch check failed", func() { t.watch.look(ctx) })
}

// nothingOpen says whether WATA's rows hold no open position; false when they cannot be read.
func (t *trader) nothingOpen(ctx context.Context) bool {
	open, err := t.checks.rows.OpenPositions(ctx)
	return err == nil && len(open) == 0
}

// lastWorth is what the account was worth at the last reading of its balance, nil when there was none.
func (t *trader) lastWorth() *float64 {
	seen := t.broker.LastWorth()
	if seen.At.IsZero() {
		return nil
	}
	return &seen.Value
}

// step is a part of a signal's way that is gone through without a signal.
type step struct {
	name string
	run  func(ctx context.Context) error
}

// rehearsal is what an entry runs through before its order leaves: everything that reads the rows or computes, nothing that
// acts, and no request to Saxo. The checks are the trader's own.
func (t *trader) rehearsal(power float64) []step {
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	first := "n/a"
	for name := range t.settings.indices.All() {
		first = name
		break
	}
	signal := func(action string) *pyjson.Object {
		return pyjson.Obj("action", action, "indice", first, "signal_timestamp", now, "alert_timestamp", now,
			"received_timestamp", now, "signal_uuid", "00000000-0000-4000-8000-000000000000")
	}
	// What it would say is said to nobody: a day whose target is reached would be, every 30 seconds.
	e := entryOf(signal(string(turbo.Long)), slog.New(slog.DiscardHandler))
	steps := []step{
		{"the message's form", func(context.Context) error {
			form := schema.TradingAction()
			if err := form.Check(e.signal); err != nil {
				return err
			}
			return form.Check(signal("close-position"))
		}},
		{"the trade's message", func(context.Context) error {
			message.NewTrade(e.signal, e.log)
			return nil
		}},
	}
	for _, one := range t.checks.all() {
		if one.rehearsed {
			steps = append(steps, step{one.name, func(ctx context.Context) error { return one.run(ctx, e) }})
		}
	}
	steps = append(steps, step{"the position's scale", func(context.Context) error {
		t.buyer.scale(e)
		return nil
	}})
	for name, uic := range t.settings.indices.All() {
		for _, direction := range [...]turbo.Direction{turbo.Long, turbo.Short} {
			steps = append(steps, step{fmt.Sprintf("the %s turbo of %s", direction, name), func(ctx context.Context) error {
				return t.buyer.rehearse(ctx, e, uic, direction, power)
			}})
		}
	}
	return steps
}

// rehearse chooses a turbo as the watchlist has it, and sizes an order on it, without sending any.
func (b *buyer) rehearse(ctx context.Context, e *entry, underlying any, direction turbo.Direction, power float64) error {
	found, err := b.watchlist.best(ctx, underlying, direction, e.log)
	if err != nil || found == nil || power == 0 {
		return err
	}
	chosen, err := finder.TurboOf(found)
	if err != nil {
		return err
	}
	with := means{cash: power}
	if with.left, err = b.loss.left(ctx, power); err != nil {
		return err
	}
	_, _, err = b.sized(e.log, chosen, with, 1, 0)
	return err
}

// effort is what a rehearsal took: by the clock, which counts what it waited for, and of the processor, which does not. A
// page read back from the disk is neither.
type effort struct {
	steps         int
	clock, worked time.Duration
	pages         int64
	slowest       string
	longest       time.Duration
}

func (e effort) String() string {
	said := fmt.Sprintf("%.0f ms for %d step(s) (processor %.0f ms, %d page(s) read from the disk", ms(e.clock), e.steps, ms(e.worked), e.pages)
	if e.steps > 0 {
		said += fmt.Sprintf("; slowest: %s, %.0f ms", e.slowest, ms(e.longest))
	}
	return said + ")"
}

func ms(long time.Duration) float64 { return long.Seconds() * 1000 }

// rehearse goes through the steps, each whatever became of the one before: a refusal, or a read that failed, is the next
// signal's to say. It stops once a signal is there.
func rehearse(ctx context.Context, steps []step, busy func() bool) effort {
	var took effort
	began := time.Now()
	worked, pages := usage()
	for _, one := range steps {
		if busy() || ctx.Err() != nil {
			break
		}
		at := time.Now()
		_ = one.run(ctx)
		took.steps++
		if long := time.Since(at); long > took.longest || took.steps == 1 {
			took.slowest, took.longest = one.name, long
		}
	}
	workedSince, pagesSince := usage()
	took.clock, took.worked, took.pages = time.Since(began), workedSince-worked, pagesSince-pages
	return took
}

// usage is what this process has used of the processor, and how many pages it read back from the disk.
func usage() (worked time.Duration, pages int64) {
	var used syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &used); err != nil {
		return 0, 0
	}
	return time.Duration(used.Utime.Nano() + used.Stime.Nano()), used.Majflt
}
