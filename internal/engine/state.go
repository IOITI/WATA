package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// The same trouble is said again on Telegram after this long, and that of a shadow rule that an agent made once a day.
	sayEvery      = 10 * time.Minute
	sayAgentEvery = 24 * time.Hour
	tellWithin    = 5 * time.Second
)

// everyOf is how often the troubles of a rule are said.
func everyOf(run *ruleRun) time.Duration {
	if run.rule.Mode != pine.Live && run.rule.MadeBy != "" {
		return sayAgentEvery
	}
	return sayEvery
}

// say tells the operator of something, unless it was said a moment ago of the same.
func (e *engine) say(ctx context.Context, t *tickMark, about, message string, every time.Duration) {
	if last, was := e.said[about]; was && t.At.Sub(last) < every {
		return
	}
	e.said[about] = t.At
	telling, end := context.WithTimeout(ctx, tellWithin)
	defer end()
	if err := e.tell(telling, message); err != nil {
		why := err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			why = ""
		}
		e.log.Warn("The TA engine's message could not be sent to Telegram: " + why)
	}
}

// writeStates writes what the engine is doing, and each of its rules.
func (e *engine) writeStates(ctx context.Context, t *tickMark) {
	began := pytime.Now()
	state, detail := e.state(t.At)
	e.writeState(ctx, state, detail)
	if err := e.journal.ReplaceRuleStates(ctx, e.ruleStates(t.At)); err != nil {
		e.log.Warn("The rules' state could not be written: " + err.Error())
	}
	t.writing += since(began, pytime.Now())
}

// state is what the engine is doing, in a word and in a sentence.
func (e *engine) state(now time.Time) (state, detail string) {
	if e.live.failure != "" {
		return "runner_down", e.live.failure
	}
	if i := slices.IndexFunc(e.refused, func(one pine.Refused) bool { return one.ID == wholeFile }); i >= 0 {
		return "error", e.refused[i].Why
	}
	on := e.on()
	if len(on) == 0 {
		return "idle", "No rule is on"
	}
	if e.stale(now) {
		return "stale_feed", "The Capital.com feed is not recording: nothing is sent"
	}
	detail = fmt.Sprintf("%d rule(s) on", len(on))
	if failed := count(on, func(run *ruleRun) bool { return run.state == failing }); failed > 0 {
		detail += fmt.Sprintf(", %d failing", failed)
	}
	if e.shadow.failure != "" {
		detail += "; " + e.shadow.failure
	}
	return "running", detail
}

// wholeFile is what is refused for all the rules at once, their file being unreadable.
const wholeFile = "*"

func count(runs []*ruleRun, is func(*ruleRun) bool) int {
	n := 0
	for _, run := range runs {
		if is(run) {
			n++
		}
	}
	return n
}

func (e *engine) writeState(ctx context.Context, state, detail string) {
	on := e.on()
	var covered any
	if e.covered != 0 {
		covered = e.covered
	}
	err := e.journal.WriteEngineState(ctx, postgres.EngineState{
		UpdatedAt: pytime.Now(), StartedAt: e.started, Version: e.version, State: state, Detail: detail,
		Figures: pyjson.Obj(
			"rules", len(e.runs),
			"live", count(on, func(run *ruleRun) bool { return run.rule.Mode == pine.Live }),
			"shadow", count(on, func(run *ruleRun) bool { return run.rule.Mode == pine.Shadow }),
			"failing", count(on, func(run *ruleRun) bool { return run.state == failing }),
			"covered_until", covered,
			"runner", e.live.runner.Versions().Object(),
			"runner_starts", e.live.runner.Starts(),
			"shadow_runner_starts", e.shadow.runner.Starts(),
			"monitoring", e.measured.figures(),
		),
	})
	if err != nil {
		e.log.Warn("The TA engine's state could not be written: " + err.Error())
	}
}

// ruleStates are the rules as the engine runs them, and those it cannot run.
func (e *engine) ruleStates(now time.Time) []postgres.RuleState {
	states := make([]postgres.RuleState, 0, len(e.runs)+len(e.refused))
	for _, run := range e.runs {
		var whole, wholeSince, wholeFor any
		if run.loaded {
			whole, wholeFor = pyjson.TextOrNull(run.whole), pyjson.TextOrNull(run.wholeFor)
			if !run.wholeSince.IsZero() {
				wholeSince = pytime.ISO(run.wholeSince)
			}
		}
		states = append(states, postgres.RuleState{
			RuleID: run.rule.ID, UpdatedAt: now, State: run.state, Detail: run.detail, Mode: string(run.rule.Mode),
			ScriptVersion: &run.rule.Script.Version, Bars: &run.held, LastBarTime: run.lastBar, LastAlertAt: run.lastAlert,
			Figures: pyjson.Obj(
				"milliseconds", pyjson.OrNull(run.took), "continued", run.continued, "whole", whole, "checks", run.checks,
				"whole_since", wholeSince, "whole_for", wholeFor, "runner", e.slotOf(run).name,
			),
		})
	}
	for _, one := range e.refused {
		if one.ID == wholeFile || slices.ContainsFunc(e.runs, func(run *ruleRun) bool { return run.rule.ID == one.ID }) {
			continue
		}
		states = append(states, postgres.RuleState{
			RuleID: one.ID, UpdatedAt: now, State: failing, Detail: one.Why, Mode: string(pine.Off), Figures: &pyjson.Object{},
		})
	}
	return states
}

// named is a failure with the name of its kind, as the engine's state and its measures have always said one. Python's name
// for a wait that was too long has no words after it.
func named(err error) string {
	kind, words := postgres.Kind(err), err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return kind + ": "
	case kind == words, strings.Contains(kind, " "): // its words, for want of a name
		return words
	}
	return kind + ": " + words
}
