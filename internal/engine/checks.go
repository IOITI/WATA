package engine

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// A rule's new bars continue its run in its runner, where the script allows it: a bar then costs what it adds, and not a run
// over all the rule's bars. That run is compared with a whole one now and then, at the end of a tick that has the time. One
// that differs is run whole at each new bar from then on; so is one that its runner had to let go.

const (
	// checkEvery is how often a continued run is checked, the first time at the rule's first new bar.
	checkEvery = 10 * time.Minute
	// A check waits for a tick that leaves it the time to end this long before the next one, unless it is checkEvery late.
	checkMargin = time.Second
)

// Why the new bars of a rule stopped continuing its run. The admin's Engine monitor reads them (src/admin/ta_monitor.py).
const (
	forHeap       = "heap"     // of its runner: a larger one holds it
	forDifference = "differed" // a whole run gave otherwise, or failed
	forRunner     = "runner"   // which gave no reason
)

// continuing is how the runs of a rule follow each other.
type continuing struct {
	continued bool   // its new bars continue its run
	whole     string // or why each runs the script whole, over all its bars
	// When its new bars stopped continuing its run, and what made it: nothing for those that never did.
	wholeSince time.Time
	wholeFor   string

	checkedAt time.Time // when its run was last known to be a whole one's: at its load, or at a check
	unchecked int       // the bars that continued it since
	checks    int       // that agreed
	wholeTook float64   // the seconds of its last whole run, which are about those of its next check
}

// whyWhole is why the new bars of a rule may not continue its run, "" when they may.
func (e *engine) whyWhole(run *ruleRun, now time.Time) string {
	if found := e.differing[ranAs{run.rule.ID, run.key}]; found != "" {
		return found + ", until the engine starts again"
	}
	if until := run.slot.wholeUntil; now.Before(until) {
		return "its runner ended while it held continued runs, until " + pytime.ISO(until)
	}
	return ""
}

// checkOne checks the continued run whose check is due the longest, a live rule's first: one a tick, when what is left of
// it should hold it, or once it is late.
func (e *engine) checkOne(ctx context.Context, t *tickMark) error {
	var next *ruleRun
	var nextDue time.Time
	for _, run := range e.runs {
		if !run.continued || run.unchecked == 0 || !run.slot.ready {
			continue
		}
		due := run.checkedAt
		if run.checks > 0 {
			due = due.Add(checkEvery)
		}
		if due.After(t.At) {
			continue
		}
		live, nextLive := run.rule.Mode == pine.Live, next != nil && next.rule.Mode == pine.Live
		if next == nil || live && !nextLive || live == nextLive && due.Before(nextDue) {
			next, nextDue = run, due
		}
	}
	if next == nil {
		return nil
	}
	expected := 1.25 * next.wholeTook
	if since(t.At, pytime.Now())+expected > (tickEvery-checkMargin).Seconds() && t.At.Sub(nextDue) < checkEvery {
		return nil
	}
	return e.check(ctx, t, next)
}

func (e *engine) check(ctx context.Context, t *tickMark, run *ruleRun) error {
	mark := &checkMark{rule: run.rule.ID, mode: modeOf(run.rule), runner: run.slot.name, started: pytime.Now(), outcome: ranWell}
	t.checks = append(t.checks, mark)
	e.asking = run
	said, err := run.slot.runner.Check(ctx, run.rule.ID)
	e.asking = nil
	mark.answered(pytime.Now(), said, err)
	if why, is := refusedBy(err); is {
		// Its next bar says the failure again, being run whole.
		e.differed(ctx, t, run, "a whole run of it failed where its continued run went on: "+why, mark)
		return nil
	} else if why, is := gone(err); is {
		e.runnerLost(ctx, t, run, why)
		return nil
	} else if err != nil {
		return err
	}
	if said.Compared > 0 {
		run.wholeTook = since(mark.started, mark.ended)
	}
	if said.Same != nil && !*said.Same {
		difference := "no detail"
		if len(said.Differences) > 0 {
			difference = said.Differences[0]
		}
		e.differed(ctx, t, run, cmp.Or(said.Whole, "a whole run differed from its continued run: "+difference), mark)
		return nil
	}
	run.checkedAt, run.unchecked = t.At, 0
	if said.Same != nil {
		run.checks++
	}
	if !said.Continued {
		e.leaveContinued(t, run, whyLeft(said.Mode), causeOf(said.Mode), mark)
		e.sayWhole(ctx, t, run)
	}
	return nil
}

// whyLeft is why a runner let a run go, and causeOf what made it.
func whyLeft(mode runner.Mode) string { return cmp.Or(mode.Whole, "the runner runs it whole") }

func causeOf(mode runner.Mode) string {
	if mode.ForHeap {
		return forHeap
	}
	return forRunner
}

// leaveContinued notes that a rule's new bars no longer continue its run, on the measure of what made it so.
func (e *engine) leaveContinued(t *tickMark, run *ruleRun, why, cause string, on interface{ leftContinued(why, cause string) }) {
	run.continued, run.whole, run.wholeSince, run.wholeFor = false, why, t.At, cause
	on.leftContinued(why, cause)
	if cause != forDifference {
		e.log.Warn(fmt.Sprintf("Rule %s (%s): each new bar runs it whole from now on: %s.", run.rule.ID, run.rule.Name, why))
	}
}

// differed is a whole run that did not give what the rule's continued run gave: its new bars never continue it again.
func (e *engine) differed(ctx context.Context, t *tickMark, run *ruleRun, why string, mark *checkMark) {
	e.leaveContinued(t, run, why, forDifference, mark)
	e.differing[ranAs{run.rule.ID, run.key}] = why
	e.log.Warn(fmt.Sprintf("Rule %s (%s): %s. Each new bar runs it whole until the engine starts again.", run.rule.ID, run.rule.Name, why))
	e.say(ctx, t, run.rule.ID+":continued", fmt.Sprintf(
		"⚠️ WATA TA engine, rule %s: %s. Each new bar runs its script whole from now on.", pytext.Repr(run.rule.Name), why,
	), everyOf(run))
}

// sayWhole says that a runner let a rule's run go, and what holds it.
func (e *engine) sayWhole(ctx context.Context, t *tickMark, run *ruleRun) {
	remedy := ""
	if run.wholeFor == forHeap {
		remedy = fmt.Sprintf(" A larger heap for its runner holds it: trade.config.ta_engine.%s, %d MB now, read at the engine's start.",
			run.slot.setting, run.slot.heap)
	}
	e.say(ctx, t, run.rule.ID+":continued", fmt.Sprintf(
		"⚠️ WATA TA engine, rule %s: %s. Each new bar runs its script whole over its %s bars from now on, slower as they grow, "+
			"until the daily restart at %s UTC.%s",
		pytext.Repr(run.rule.Name), run.whole, pynum.GroupedInt(int64(run.held)), e.settings.RestartTime, remedy,
	), everyOf(run))
}
