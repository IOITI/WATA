// Package engine is the TA engine: it runs the Pine scripts of the admin's signal rules on the bars that the Capital.com
// feed records, and hands what the live ones raise to the web server, which gives it to the trader.
//
// Every ten seconds, as soon as the feed has written them, the bars are read, each rule makes its own of them, and those
// that are final go to its runner. The alerts they raise are journaled, then sent when the rule is live. A rule begins with
// its history, whose alerts are never sent, and once a day every rule starts again: that bounds the bars it holds.
//
// What protects a signal:
//   - It is journaled before it is sent, under its rule, its bar and its alert: evaluated again, it is not sent again.
//   - It is sent only if its rule is live as rules.json has it now, and alone on its index, which takes the engine's
//     signals; if its bar closed a moment ago; if the feed still records. The journal says why it is not.
//   - The live rules have a runner of their own, and come first in each tick. A shadow rule that fails, hangs or ends its
//     runner makes the shadow rules load again and never a live one, whose alerts of that moment would be lost.
//   - What can wait comes after the signals: the check of a run, the rehearsal of a signal's way, what the engine says of
//     itself. What it measures is written beside the ticks.
//
// One goroutine owns the engine and all it knows. Another one writes the measures.
package engine

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

const (
	// The feed writes the bars of ten seconds just after their end, then the row that says they are written. The engine asks
	// for that row from askFrom after the end, often at first and then less, and begins at settled at the latest.
	askFrom       = 30 * time.Millisecond
	askEvery      = 20 * time.Millisecond
	askOftenFor   = 250 * time.Millisecond
	askLaterEvery = 100 * time.Millisecond
	settled       = 1500 * time.Millisecond
)

// engine is the TA engine. Its goroutine alone touches it, but for its measures.
type engine struct {
	settings pine.EngineSettings
	restart  time.Duration // when every rule starts again, after midnight UTC
	sources  rules.Sources // whose signals each index takes
	version  string
	started  time.Time

	programs     func() (pine.Programs, error) // the rules, as their file has them now
	feed         feed
	journal      journal
	hand         hand
	tell         func(ctx context.Context, text string) error // the operator, on Telegram
	live, shadow *slot
	measured     *monitoring
	log          *slog.Logger

	ticked      bool
	runs        []*ruleRun // in the order the rules came
	refused     []pine.Refused
	contested   map[string]bool // the indices on which more than one rule is live
	recorded    map[string]*recording
	covered     int64            // the feed has written every ten seconds before it; 0 while that is not known
	restarted   time.Time        // the restart time that the rules last started from
	differing   map[ranAs]string // the runs a whole run differed from, and how: whole until the engine starts again
	asking      *ruleRun         // the rule whose script runs, or ran last: what a script asks for is asked by it
	said        map[string]time.Time
	rehearsedAt time.Time

	// pythons is set by one test alone, which plays stories that Python told: the shadow rules' runner is then started before
	// the live rules run, and a rule that ended its runner is run again at the next tick.
	pythons bool
}

// ranAs is a rule with what it runs.
type ranAs struct{ rule, key string }

// newEngine is an engine with these settings, and none of its parts.
func newEngine(settings pine.EngineSettings) (*engine, error) {
	minutes, err := pine.RestartMinute(settings.RestartTime)
	if err != nil {
		return nil, err
	}
	return &engine{
		settings: settings, restart: time.Duration(minutes) * time.Minute, started: pytime.Now(),
		recorded: map[string]*recording{}, differing: map[ranAs]string{}, said: map[string]time.Time{},
	}, nil
}

// run ticks until ctx ends. The tick under way is then finished: no signal is left half sent.
func (e *engine) run(ctx context.Context) {
	working := context.WithoutCancel(ctx)
	for ctx.Err() == nil {
		began := pytime.Now()
		if err := e.tick(working); err != nil {
			e.writeState(working, "error", named(err))
		}
		now := pytime.Now()
		if now.Sub(began) > pine.EngineTick {
			// It took more than its ten seconds: the next one shortly, whatever the boundary.
			_ = pause.For(ctx, settled)
			continue
		}
		e.waitForRows(ctx, now.Truncate(pine.EngineTick).Add(pine.EngineTick))
	}
}

// waitForRows waits until the feed has written the ten seconds that end at a boundary, and no longer than settled after it.
// A feed that was not writing at the last tick is not asked. What the database refuses here, the tick says.
func (e *engine) waitForRows(ctx context.Context, boundary time.Time) {
	if pause.For(ctx, time.Until(boundary.Add(askFrom))) != nil {
		return
	}
	// Once and for all: a clock put back meanwhile holds no tick up.
	now := time.Now()
	often, latest := now.Add(boundary.Add(askOftenFor).Sub(now)), now.Add(boundary.Add(settled).Sub(now))
	asking := e.covered >= boundary.Add(-2*pine.EngineTick).Unix()
	for time.Now().Before(latest) {
		if asking {
			covered, _, err := e.feed.CapitalWrittenUntil(context.WithoutCancel(ctx))
			if err == nil && covered >= boundary.Unix() {
				return
			}
			asking = err == nil
		}
		every := askEvery
		if !time.Now().Before(often) {
			every = askLaterEvery
		}
		if pause.For(ctx, min(every, time.Until(latest))) != nil {
			return
		}
	}
}

// tick is one turn, with what it measures of itself. The engine goes on after one that fails, whatever made it fail: the
// live rules have their next bars in ten seconds.
func (e *engine) tick(ctx context.Context) (err error) {
	t := &tickMark{EngineTick: postgres.EngineTick{At: pytime.Now()}, first: !e.ticked}
	e.ticked = true
	if err = fault.Try(func() error { return e.turn(ctx, t) }); err != nil {
		t.Error = named(err)
		e.log.Error("TA engine tick failed: " + fault.Told(err))
	}
	// Every signal of the tick is sent.
	t.RunnerStarts, t.ShadowRunnerStarts = new(e.live.runner.Starts()), new(e.shadow.runner.Starts())
	e.measured.add(t.row(pytime.Now(), readMemory(e.live.runner, e.shadow.runner)))
	return err
}

func (e *engine) turn(ctx context.Context, t *tickMark) error {
	programs, err := e.programs()
	if err != nil {
		return err
	}
	e.apply(ctx, programs)
	t.RulesOn = len(e.on())

	reading := pytime.Now()
	covered, _, err := e.feed.CapitalWrittenUntil(ctx)
	if err != nil {
		return err
	}
	t.reading = since(reading, pytime.Now())
	if e.covered = covered; covered != 0 {
		t.CoveredUntil = time.Unix(covered, 0).UTC()
	}
	if last := e.lastRestart(t.At); e.restarted.IsZero() {
		e.restarted = last
	} else if !last.Equal(e.restarted) {
		t.Restarted = true
		e.startAgain(last)
	}

	due := e.due(t)
	if !e.readyRunners(ctx, t, due) {
		t.Skipped = len(due)
		e.writeStates(ctx, t)
		return nil
	}
	slices.SortStableFunc(due, inTurn)
	if err := e.readRows(ctx, t, due); err != nil {
		return err
	}
	if err := e.runAll(ctx, t, due); err != nil {
		return err
	}
	// Every signal of the tick is sent: what is left of it is for the rest.
	if err := e.checkOne(ctx, t); err != nil {
		return err
	}
	e.prepareHand(ctx, t)
	e.rehearse(ctx, t)
	e.writeStates(ctx, t)
	return nil
}

// inTurn orders the rules of a tick. The live ones come first: a shadow rule never holds a signal back. Then comes the shadow
// rule that was given its bars the longest ago: a slow one does not keep the others waiting tick after tick.
func inTurn(a, b *ruleRun) int {
	switch aLive, bLive := a.rule.Mode == pine.Live, b.rule.Mode == pine.Live; {
	case aLive && bLive:
		return 0
	case aLive:
		return -1
	case bLive:
		return 1
	}
	return a.givenAt.Compare(b.givenAt)
}

// runAll gives each rule its new bars. The shadow rules have a share of the tick: past it, one keeps its bars where they
// are and has them at the next tick.
func (e *engine) runAll(ctx context.Context, t *tickMark, due []*ruleRun) error {
	var shadowUntil time.Time
	for _, run := range due {
		at := e.slotOf(run)
		if at == e.shadow {
			e.startShadow(ctx, t)
		}
		if !at.ready {
			t.Skipped++
			continue
		}
		if at == e.shadow {
			now := pytime.Now()
			if shadowUntil.IsZero() {
				shadowUntil = now.Add(e.settings.ShadowTime)
			}
			if !now.Before(shadowUntil) {
				t.Deferred = append(t.Deferred, run.rule.ID)
				continue
			}
		}
		run.givenAt = t.At
		err := e.advance(ctx, t, run)
		if why, is := gone(err); is {
			e.runnerLost(ctx, t, run, why)
		} else if err != nil {
			return err
		}
	}
	return nil
}

// on are the rules that are not off.
func (e *engine) on() []*ruleRun {
	var on []*ruleRun
	for _, run := range e.runs {
		if run.rule.Mode != pine.Off {
			on = append(on, run)
		}
	}
	return on
}

// due are the rules to run in a tick: those that are on, but one that failed a moment ago.
func (e *engine) due(t *tickMark) []*ruleRun {
	return slices.DeleteFunc(e.on(), func(run *ruleRun) bool { return run.retryAt.After(t.At) })
}

// lastRestart is the last restart time, at a moment or before it.
func (e *engine) lastRestart(now time.Time) time.Time {
	last := now.Truncate(24 * time.Hour).Add(e.restart)
	if last.After(now) {
		last = last.AddDate(0, 0, -1)
	}
	return last
}

// startAgain begins every rule again, from its history before a restart time.
func (e *engine) startAgain(at time.Time) {
	e.log.Info(fmt.Sprintf("TA engine: each rule starts again from its history before now (%d day(s) unless it says).", e.settings.HistoryDays))
	e.restarted = at
	clear(e.recorded)
	// A new process gives the memory of the old one back.
	e.live.runner.Stop()
	e.shadow.runner.Stop()
	for _, run := range e.on() {
		run.begin(run.rule)
	}
}
