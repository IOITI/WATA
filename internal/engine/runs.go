package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The states of a rule as the engine runs it.
const (
	off     = "off"
	loading = "loading"
	waiting = "waiting" // for its bars
	running = "running"
	failing = "error"
)

// What a rule asks of its runner.
const (
	aLoad    = "load"   // to run its script on its history
	anAppend = "append" // to go on with its new bars
)

// A rule whose script failed is left alone for this long, unless it changes meanwhile.
const retryAfter = 5 * time.Minute

// ruleRun is a rule as the engine runs it.
type ruleRun struct {
	rule   *pine.Program
	state  string
	detail string // why it waits or fails, or what its script is warned of

	series  bars.Series // makes its bars; nil until the rows of its epic are there
	key     string      // what the rule ran when they were begun: once that changes, its script is loaded again
	next    int         // the place of the first row of its epic they have not read
	retryAt time.Time   // it failed: not before then
	givenAt time.Time   // the tick that last gave it its bars

	slot   *slot      // the runner it was loaded on, nil until then
	loaded bool       // and held there
	reads  pine.Reads // what the runner was told to keep of its runs, the rest being left out
	mark   *runMark   // its last request
	continuing

	held      int    // the bars its run holds
	took      *int64 // the milliseconds of its last run
	lastBar   time.Time
	lastAlert time.Time
}

// begin begins a rule, or begins it again: nothing is left of what it was.
func (run *ruleRun) begin(rule *pine.Program) {
	*run = ruleRun{rule: rule, state: loading}
	if rule.Mode == pine.Off {
		run.state = off
	}
}

// apply takes the rules as their file has them now.
func (e *engine) apply(ctx context.Context, programs pine.Programs) {
	e.refused, e.contested = programs.Refused, programs.Contested
	wanted := make(map[string]*pine.Program, len(programs.Ready))
	for _, rule := range programs.Ready {
		wanted[rule.ID] = rule
	}
	kept := make([]*ruleRun, 0, len(wanted))
	runs := make(map[string]*ruleRun, len(wanted))
	for _, run := range e.runs {
		if wanted[run.rule.ID] == nil {
			e.unload(ctx, run)
			continue
		}
		kept, runs[run.rule.ID] = append(kept, run), run
	}
	for _, rule := range programs.Ready {
		if runs[rule.ID] == nil {
			run := &ruleRun{}
			run.begin(wanted[rule.ID])
			kept, runs[rule.ID] = append(kept, run), run
			continue
		}
		e.change(ctx, runs[rule.ID], wanted[rule.ID])
	}
	e.runs = kept
}

// change makes a rule what its file says it is now.
func (e *engine) change(ctx context.Context, run *ruleRun, rule *pine.Program) {
	switch {
	case rule.Mode == pine.Off:
		e.unload(ctx, run)
		run.rule, run.state, run.detail = rule, off, ""
	case run.rule.Mode == pine.Off, run.rule.RunKey() != rule.RunKey(), run.slot != nil && run.slot != e.slotFor(rule.Mode),
		run.loaded && readsMore(rule.Reads(false), run.reads), e.pythons && run.key == "":
		// On again, another script, another runner, or an alert that its runs leave out: from its history.
		e.unload(ctx, run)
		run.begin(rule)
	default:
		// Another name, another mode on the same runner, other actions for the alerts it reads: what runs stays, and one that
		// ended its runner is still left alone.
		run.rule = rule
	}
}

// readsMore says whether a rule reads something of its runs now that its runner was told to leave out of them.
func readsMore(now, told pine.Reads) bool {
	return now.Calls && !told.Calls || now.Plots && !told.Plots ||
		slices.ContainsFunc(now.Titles, func(title string) bool { return !slices.Contains(told.Titles, title) })
}

func (e *engine) unload(ctx context.Context, run *ruleRun) {
	if run.loaded && run.slot.runner.Running() {
		if err := run.slot.runner.Unload(ctx, run.rule.ID); err != nil {
			e.log.Warn(fmt.Sprintf("Rule %s could not be unloaded: %v", run.rule.ID, err))
		}
	}
	run.letGo()
}

// letGo leaves a rule without a run. Loaded again, it begins with its history.
func (run *ruleRun) letGo() { run.loaded, run.series, run.continued = false, nil, false }

// advance gives a rule the bars that became final since it last had some.
func (e *engine) advance(ctx context.Context, t *tickMark, run *ruleRun) error {
	epic := run.rule.Asset.Key
	recorded := e.recorded[epic]
	if recorded == nil {
		run.state, run.detail = waiting, "The Capital.com feed has not recorded "+epic
		return nil
	}
	if run.series == nil {
		series, err := run.rule.Bars.Series(run.rule.Side, recorded.decimals())
		if err != nil {
			return err
		}
		// From its own anchor: the rows before are another rule's history.
		run.series, run.key, run.next = series, run.rule.RunKey(), recorded.rows.From(e.anchor(run.rule, t.At))
	}
	fresh := recorded.rows.Slice(run.next, recorded.rows.Len())
	run.next = recorded.rows.Len()
	made := run.series.Add(nil, fresh, e.covered)
	switch {
	case len(made) > 0 && run.loaded:
		return e.append(ctx, t, run, made)
	case len(made) > 0:
		return e.load(ctx, t, run, made)
	case !run.loaded:
		run.state, run.detail = waiting, "No bar of "+epic+" yet"
	}
	return nil
}

// load runs a rule's script on its history, whose alerts are no signals.
func (e *engine) load(ctx context.Context, t *tickMark, run *ruleRun, history []bars.Candle) error {
	run.state, run.detail, run.slot = loading, "", e.slotFor(run.rule.Mode)
	reads, refusal := run.rule.Reads(false), e.whyWhole(run, t.At)
	asked := refusal == ""
	answer, err := e.request(t, run, aLoad, history, func(at scripts) (*runner.Answer, error) {
		return at.Load(ctx, &runner.Load{Rule: run.rule.ID, Program: run.rule, Bars: history, Continued: &asked, Reads: &reads})
	})
	if why, is := refusedBy(err); is {
		e.failed(ctx, t, run, "The script does not run: "+why)
		return nil
	} else if err != nil {
		return err
	}
	run.loaded, run.state, run.reads = true, running, reads
	run.detail = strings.Join(answer.Warnings, "; ")
	run.continuing = continuing{continued: answer.Continued, checkedAt: t.At, wholeTook: since(run.mark.StartedAt, run.mark.EndedAt)}
	how := "its new bars continue its run"
	if !run.continued {
		run.whole = cmp.Or(answer.Whole, refusal)
		how = "each new bar runs it whole: " + run.whole
	}
	run.answered(answer, history)
	e.log.Info(fmt.Sprintf("Rule %s (%s) loaded on %d bars in %d ms; %s.", run.rule.ID, run.rule.Name, answer.Bars, answer.Milliseconds, how))
	if asked && answer.ForHeap {
		// Its runner had no room for its run beside the others.
		e.leaveContinued(t, run, run.whole, pine.ForHeap, run.mark)
		e.sayWhole(ctx, t, run)
	}
	return nil
}

// append gives a rule's script its new bars. The alerts they raise are signals.
func (e *engine) append(ctx context.Context, t *tickMark, run *ruleRun, made []bars.Candle) error {
	answer, err := e.request(t, run, anAppend, made, func(at scripts) (*runner.Answer, error) {
		return at.Append(ctx, run.rule.ID, made)
	})
	if why, is := refusedBy(err); is {
		e.failed(ctx, t, run, "The script failed on a new bar: "+why)
		return nil
	} else if err != nil {
		return err
	}
	left := run.continued && !answer.Continued
	if left {
		// Its runner let its run go, for its heap: another rule was loaded, or checked.
		e.leaveContinued(t, run, whyLeft(answer.Mode), causeOf(answer.Mode), run.mark)
	}
	if run.continued = answer.Continued; run.continued {
		run.unchecked += len(made)
	}
	run.answered(answer, made)
	if err := e.signals(ctx, t, run, answer, made); err != nil {
		return err
	}
	run.mark.DoneAt = pytime.Now()
	if left {
		// Once its signals are sent: none of them waits for Telegram.
		e.sayWhole(ctx, t, run)
	}
	return nil
}

func (run *ruleRun) answered(answer *runner.Answer, given []bars.Candle) {
	run.held, run.took, run.lastBar = int(answer.Bars), &answer.Milliseconds, openingOf(given[len(given)-1])
}

// request asks a rule's runner to run its script on some bars, and measures it.
func (e *engine) request(t *tickMark, run *ruleRun, kind string, given []bars.Candle, ask func(scripts) (*runner.Answer, error)) (*runner.Answer, error) {
	run.mark = &runMark{RuleRun: postgres.RuleRun{
		RuleID: run.rule.ID, Tick: t.At, Mode: modeOf(run.rule), Runner: run.slot.name, Kind: kind, StartedAt: pytime.Now(),
		BarsGiven: len(given), BarClosedAt: closeOf(given[len(given)-1]), Outcome: ranWell, Figures: &pyjson.Object{},
	}}
	t.runs = append(t.runs, run.mark)
	e.asking = run
	answer, err := ask(run.slot.runner)
	if err != nil {
		run.mark.failed(pytime.Now(), err)
		return nil, err
	}
	run.mark.answered(pytime.Now(), answer, given)
	return answer, nil
}

// failed leaves a rule alone for a while: its script failed.
func (e *engine) failed(ctx context.Context, t *tickMark, run *ruleRun, why string) {
	e.log.Warn(fmt.Sprintf("Rule %s (%s): %s", run.rule.ID, run.rule.Name, why))
	run.state, run.detail, run.retryAt = failing, why, t.At.Add(retryAfter)
	run.letGo()
	e.say(ctx, t, run.rule.ID, fmt.Sprintf("⚠️ WATA TA engine, rule %s: %s", pytext.Repr(run.rule.Name), why), everyOf(run))
}

// refusedBy is why a runner refused a request, and goes on: the script's own failure.
func refusedBy(err error) (why string, is bool) {
	refused, is := errors.AsType[*runner.Failed](err)
	if !is {
		return "", false
	}
	return refused.Error(), true
}

// gone is why a runner is not there any more.
func gone(err error) (why string, is bool) {
	down, is := errors.AsType[*runner.Down](err)
	if !is {
		return "", false
	}
	return down.Why, true
}

func openingOf(bar bars.Candle) time.Time { return time.UnixMilli(bar.OpenTime).UTC() }
func closeOf(bar bars.Candle) time.Time   { return time.UnixMilli(bar.CloseTime).UTC() }
