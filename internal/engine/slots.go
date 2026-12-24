package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// startPauses follow the times that a runner would not start, the last one for as long as it does not.
var startPauses = []time.Duration{5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute}

// scripts runs the scripts of some rules, in a process of its own: a *runner.Runner.
type scripts interface {
	Start(ctx context.Context) (runner.Versions, error)
	Stop()
	Running() bool
	Load(ctx context.Context, load *runner.Load) (*runner.Answer, error)
	Append(ctx context.Context, rule string, made []bars.Candle) (*runner.Answer, error)
	Check(ctx context.Context, rule string) (*runner.Checked, error)
	Unload(ctx context.Context, rule string) error
	Versions() runner.Versions
	Starts() int
	Memory() (process.Memory, bool)
}

// slot is a runner and how it fares: that of the live rules, or that of the shadow rules.
type slot struct {
	name    string // live or shadow
	called  string // what it is called when it does not start
	setting string // the one of its heap
	heap    int    // in MB
	runner  scripts

	ready      bool // in this tick: it runs, or is to be started at the turn of its first rule, and has not ended since
	failures   int  // to start, one after the other
	retryAt    time.Time
	failure    string    // why it does not start, "" once it has
	wholeUntil time.Time // it ended while it held continued runs: its rules run whole until then
}

func (e *engine) slotFor(mode pine.Mode) *slot {
	if mode == pine.Shadow {
		return e.shadow
	}
	return e.live
}

// slotOf is the runner a rule was loaded on, or the one it is to be loaded on.
func (e *engine) slotOf(run *ruleRun) *slot { return cmp.Or(run.slot, e.slotFor(run.rule.Mode)) }

// readyRunners has the runners of a tick ready, and says whether there is one: the live rules' always, the shadow rules'
// only while one of them is to run. Otherwise its memory goes back. The shadow rules' is started once the live rules have
// run (startShadow): it takes a tenth of a second, which would hold their signals up.
func (e *engine) readyRunners(ctx context.Context, t *tickMark, due []*ruleRun) bool {
	needed := slices.ContainsFunc(due, func(run *ruleRun) bool { return run.rule.Mode == pine.Shadow })
	if !needed && e.shadow.runner.Running() {
		e.shadow.runner.Stop()
	}
	e.live.ready = e.start(ctx, t, e.live)
	e.shadow.ready = needed && (e.live.ready && !e.pythons || e.start(ctx, t, e.shadow))
	return e.live.ready || e.shadow.ready
}

// startShadow has the shadow rules' runner run, at the turn of each of them.
func (e *engine) startShadow(ctx context.Context, t *tickMark) {
	if e.shadow.ready && !e.shadow.runner.Running() && !e.pythons {
		e.shadow.ready = e.start(ctx, t, e.shadow)
	}
}

// start starts a runner that does not run, but not right after it would not. It says whether it runs.
func (e *engine) start(ctx context.Context, t *tickMark, at *slot) bool {
	if at.runner.Running() {
		return true
	}
	if t.At.Before(at.retryAt) {
		return false
	}
	if _, err := at.runner.Start(ctx); err != nil {
		wait := startPauses[min(at.failures, len(startPauses)-1)]
		at.failures++
		at.retryAt = t.At.Add(wait)
		at.failure = fmt.Sprintf("The %s does not start: %v", at.called, err)
		e.log.Error(fmt.Sprintf("%s (again in %d s)", at.failure, wait/time.Second))
		e.say(ctx, t, "runner:"+at.name, "⚠️ WATA TA engine: "+at.failure, sayEvery)
		return false
	}
	at.failures, at.failure = 0, ""
	// It ended between two ticks when it had rules: the kernel stops the shadow rules' first once memory runs short.
	e.heldRunsLost(t, at)
	for _, run := range e.runs {
		if run.loaded && run.slot == at {
			run.begin(run.rule)
		}
	}
	return true
}

// heldRunsLost has the rules of a runner that ended run whole until the next restart time, if it held continued runs: they
// may be what it ran short of memory for.
func (e *engine) heldRunsLost(t *tickMark, at *slot) {
	if !slices.ContainsFunc(e.runs, func(run *ruleRun) bool { return run.continued && run.slot == at }) {
		return
	}
	at.wholeUntil = e.lastRestart(t.At).AddDate(0, 0, 1)
	e.log.Warn(fmt.Sprintf(
		"TA engine: the %s runner ended while it held continued runs: its rules run whole at each new bar until %s.",
		at.name, pytime.ISO(at.wholeUntil),
	))
}

// runnerLost is a runner that ended while it ran a rule, or was ended for taking too long. Its rules begin again. Those of
// the other runner are untouched.
func (e *engine) runnerLost(ctx context.Context, t *tickMark, culprit *ruleRun, why string) {
	at := culprit.slot
	at.ready = false
	e.log.Error(fmt.Sprintf("TA engine: %s (rule %s)", why, culprit.rule.ID))
	e.heldRunsLost(t, at)
	for _, run := range e.runs {
		if e.slotFor(run.rule.Mode) == at {
			run.begin(run.rule)
		}
	}
	culprit.state, culprit.detail, culprit.retryAt = failing, why, t.At.Add(retryAfter)
	e.say(ctx, t, culprit.rule.ID,
		fmt.Sprintf("⚠️ WATA TA engine: %s, while running %s.", why, pytext.Repr(culprit.rule.Name)), everyOf(culprit))
}
