// Package engine is the TA engine: it runs the Pine scripts of the admin's signal rules on the bars that the Capital.com
// feed records, and hands what the live ones raise to the web server, which gives it to the trader.
//
// Every ten seconds, as soon as the feed has written them, the bars are read, each rule makes its own of them, and those
// that are final go to the rule's runner. The alerts they raise are journaled, then sent when the rule is live. A rule
// begins with its history, whose alerts are never sent, and once a day every rule starts again: that bounds the bars it
// holds.
//
// What protects a signal:
//   - It is journaled before it is sent, under its rule, its bar and its alert: one evaluated again is sent once at most.
//   - It is sent only if the rule is live as rules.json has it now, and alone on its index, which takes the engine's
//     signals; if its bar closed a moment ago; if the feed still records. Otherwise the journal says why not.
//   - The live rules have a runner of their own, and come first in each tick. A shadow rule that fails, hangs or ends its
//     runner makes the shadow rules load again and never a live one, whose alerts of that moment would be lost.
//   - What can wait comes after the signals: a check of a run, the rehearsal of a signal's way, what the engine says of
//     itself. What it measures is written beside the ticks.
//
// One goroutine owns the engine and all it knows. Another writes the measures.
package engine

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

const (
	tickEvery = 10 * time.Second
	// The feed writes the bars of ten seconds just after their end, then the row that says they are written. The engine asks
	// for that row from earliest after the end, every askEvery at first, then less often, and begins at settle at the latest.
	earliest      = 30 * time.Millisecond
	askEvery      = 20 * time.Millisecond
	askOftenFor   = 250 * time.Millisecond
	askLaterEvery = 100 * time.Millisecond
	settle        = 1500 * time.Millisecond
)

// journal is where the engine keeps the signals and what it says of itself: a postgres.DB.
type journal interface {
	JournalSignal(ctx context.Context, signal postgres.RaisedSignal) (id int64, isNew bool, err error)
	CompleteSignal(ctx context.Context, id int64, signal postgres.SentSignal) error
	WriteEngineState(ctx context.Context, state postgres.EngineState) error
	ReplaceRuleStates(ctx context.Context, states []postgres.RuleState) error
}

// hand is what takes the signals to the web server: a *sender.
type hand interface {
	prepare(ctx context.Context) error
	send(ctx context.Context, signal *pyjson.Object, key string, patience time.Duration) sent
	warm(ctx context.Context, signal *pyjson.Object)
}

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
	tell         func(ctx context.Context, text string) error // on Telegram
	monitoring   *monitoring
	live, shadow *slot
	log          *slog.Logger

	ticked      bool
	runs        []*ruleRun // in the order they came to the file
	refused     []pine.Refused
	contested   map[string]bool
	rows        map[string]*epicRows
	covered     int64             // the feed has written every ten seconds before it; 0 while that is not known
	restarted   time.Time         // the restart time the rules last started from
	differing   map[ranAs]string  // the runs a whole run differed from, and how: whole until the engine starts again
	asking      *ruleRun          // the rule whose script runs now
	said        map[string]time.Time // when each thing was last said on Telegram
	rehearsedAt time.Time
}

// ranAs is a rule and what it runs.
type ranAs struct{ rule, key string }

// run ticks until ctx ends. The tick under way is then finished: a signal is never left half sent.
func (e *engine) run(ctx context.Context) {
	working := context.WithoutCancel(ctx)
	for ctx.Err() == nil {
		began := pytime.Now()
		if err := e.tick(working); err != nil {
			e.log.Error("TA engine tick failed: " + err.Error())
			e.writeState(working, "error", named(err))
		}
		now := pytime.Now()
		if now.Sub(began) > tickEvery {
			// It took more than its ten seconds: the next one shortly, whatever the boundary.
			pause(ctx, settle)
			continue
		}
		e.waitForRows(ctx, now.Truncate(tickEvery).Add(tickEvery))
	}
}

// waitForRows waits until the feed has written the ten seconds that end at a boundary, and no longer than settle after it.
// A feed that was not writing at the last tick is not asked. What the database refuses here, the tick says.
func (e *engine) waitForRows(ctx context.Context, boundary time.Time) {
	if pause(ctx, time.Until(boundary.Add(earliest))) {
		return
	}
	latest := boundary.Add(settle)
	asking := e.covered >= boundary.Add(-2*tickEvery).Unix()
	for now := time.Now(); now.Before(latest); now = time.Now() {
		if asking {
			covered, there, err := e.feed.CapitalWrittenUntil(context.WithoutCancel(ctx))
			if there && covered >= boundary.Unix() {
				return
			}
			asking = err == nil
		}
		every := askEvery
		if !time.Now().Before(boundary.Add(askOftenFor)) {
			every = askLaterEvery
		}
		if pause(ctx, min(every, time.Until(latest))) {
			return
		}
	}
}

// tick is one turn, and what it measures of itself. An engine must go on after one that fails, whatever the failure: the
// live rules have their next bars in ten seconds.
func (e *engine) tick(ctx context.Context) (err error) {
	t := &tickMark{EngineTick: postgres.EngineTick{At: pytime.Now()}, first: !e.ticked}
	e.ticked = true
	defer func() {
		if fault := recover(); fault != nil {
			err = fmt.Errorf("%v", fault)
			e.log.Error(fmt.Sprintf("TA engine: %v\n%s", fault, debug.Stack()))
		}
		if err != nil {
			t.Error = named(err)
		}
		// Every signal of the tick is sent.
		t.RunnerStarts, t.ShadowRunnerStarts = new(e.live.runner.Starts()), new(e.shadow.runner.Starts())
		e.monitoring.add(t.row(pytime.Now(), e.held()))
	}()
	return e.turn(ctx, t)
}

func (e *engine) turn(ctx context.Context, t *tickMark) error {
	read, err := e.programs()
	if err != nil {
		return err
	}
	e.apply(ctx, read)
	for range e.on() {
		t.RulesOn++
	}
	reading := pytime.Now()
	if e.covered, _, err = e.feed.CapitalWrittenUntil(ctx); err != nil {
		return err
	}
	t.reading += since(reading, pytime.Now())
	if e.covered != 0 {
		t.CoveredUntil = time.Unix(e.covered, 0).UTC()
	}
	switch last := e.lastRestart(t.At); {
	case e.restarted.IsZero():
		e.restarted = last
	case !e.restarted.Equal(last):
		t.Restarted = true
		e.startAgain(last)
	}

	active := e.due(t.At)
	if !e.readyRunners(ctx, t, active) {
		t.Skipped = len(active)
		e.writeStates(ctx, t)
		return nil
	}
	// Once more: a runner started just now holds none of the rules it had, which were made anew.
	active = e.due(t.At)
	// The live rules first: a shadow rule never holds a signal back. Then the shadow rule that was given its bars the longest
	// ago: a slow one never keeps the others waiting tick after tick.
	slices.SortStableFunc(active, func(a, b *ruleRun) int {
		switch aLive, bLive := a.rule.Mode == pine.Live, b.rule.Mode == pine.Live; {
		case aLive && bLive:
			return 0
		case aLive:
			return -1
		case bLive:
			return 1
		}
		return a.givenAt.Compare(b.givenAt)
	})
	if err := e.readRows(ctx, t, active); err != nil {
		return err
	}
	if err := e.runDue(ctx, t, active); err != nil {
		return err
	}
	// Every signal of the tick is sent: what is left of it is for the rest.
	e.checkOne(ctx, t)
	e.prepareHand(ctx, t)
	e.rehearse(ctx, t)
	e.writeStates(ctx, t)
	return nil
}

// runDue gives each rule its new bars. The shadow rules have a share of the tick: past it, one keeps its bars where they
// are and has them at the next tick.
func (e *engine) runDue(ctx context.Context, t *tickMark, active []*ruleRun) error {
	var shadowUntil time.Time
	for _, run := range active {
		at := e.slotOf(run)
		if !at.ready {
			t.Skipped++
			continue
		}
		if at == e.shadow {
			now := pytime.Now()
			if shadowUntil.IsZero() {
				shadowUntil = now.Add(e.settings.ShadowTime)
			} else if !now.Before(shadowUntil) {
				t.Deferred = append(t.Deferred, run.rule.ID)
				continue
			}
		}
		run.givenAt = t.At
		err := e.advance(ctx, t, run)
		if down, is := gone(err); is {
			e.runnerLost(ctx, t, at, run, down)
		} else if err != nil {
			return err
		}
	}
	return nil
}

// on are the rules that are not off.
func (e *engine) on() []*ruleRun {
	return slices.DeleteFunc(slices.Clone(e.runs), func(run *ruleRun) bool { return run.rule.Mode == pine.Off })
}

// due are the rules to run now: those that are on, but one that failed a moment ago.
func (e *engine) due(now time.Time) []*ruleRun {
	return slices.DeleteFunc(e.on(), func(run *ruleRun) bool { return run.retryAt.After(now) })
}

// lastRestart is the last restart time at a moment, or before it.
func (e *engine) lastRestart(now time.Time) time.Time {
	at := now.Truncate(24 * time.Hour).Add(e.restart)
	if at.After(now) {
		at = at.AddDate(0, 0, -1)
	}
	return at
}

// startAgain makes every rule start again from its history, which bounds the bars it holds.
func (e *engine) startAgain(at time.Time) {
	e.log.Info(fmt.Sprintf("TA engine: each rule starts again from its history before now (%d day(s) unless it says).", e.settings.HistoryDays))
	e.restarted = at
	clear(e.rows)
	for _, one := range e.slots() {
		one.runner.Stop() // a new process gives the memory of the old one back
	}
	for _, run := range e.on() {
		run.startOver(run.rule)
	}
}

var _ = runner.Ask{}
