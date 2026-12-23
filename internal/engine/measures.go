package engine

import (
	"os"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// What the engine measures of itself, for the admin's Engine monitor: each tick, each run of a rule's script, each run
// that is checked. They are plain values set as the tick goes, by the goroutine that runs it, and made rows once every
// signal of the tick is sent.

// How a run ended.
const (
	ranWell    = "ok"
	ranRefused = "failed" // by the runner, which goes on: the script's own failure
	ranOut     = "ended"  // with the runner, which ended or took too long
)

func outcomeOf(err error) string {
	if _, is := gone(err); is {
		return ranOut
	}
	return ranRefused
}

// detailCharacters are those kept of what a run or a tick failed for.
const detailCharacters = 1000

// milliseconds are those of a duration in seconds, and never under none: the clock is the system's, which may step back.
func milliseconds(seconds float64) int { return int(max(0, pynum.RoundInt(seconds*1000))) }

// since is how many seconds went by from one moment to another.
func since(from, to time.Time) float64 { return pytime.Timestamp(to) - pytime.Timestamp(from) }

// runMark is a request of a rule to its runner: its history loaded, or its new bars.
type runMark struct {
	postgres.RuleRun
	asking float64 // the seconds that the series its script asked for took
}

// answered notes what the runner said of the bars given.
func (m *runMark) answered(at time.Time, answer *runner.Answer, given []bars.Candle) {
	m.EndedAt = at
	m.PineTS, m.BarsHeld = new(int(answer.Milliseconds)), new(int(answer.Bars))
	opened := byOpening(given)
	for _, alert := range answer.Alerts {
		if _, is := opened[alert.Time]; is {
			m.Alerts++
		}
	}
	if answer.Continued {
		m.Figures.Set("continued", true)
	}
}

func (m *runMark) failed(at time.Time, err error) {
	m.EndedAt, m.Outcome, m.Detail = at, outcomeOf(err), pytext.Head(err.Error(), detailCharacters)
}

// leftContinued marks where the new bars of its rule stopped continuing its run: why, and what made it.
func (m *runMark) leftContinued(why, cause string) {
	m.Figures.Set("left_continued", pytext.Head(why, detailCharacters)).Set("cause", cause)
}

// row is its row, once its tick is done. A run without a signal was done as it ended.
func (m *runMark) row() postgres.RuleRun {
	row := m.RuleRun
	if row.EndedAt.IsZero() {
		row.EndedAt = row.StartedAt
	}
	if row.DoneAt.Before(row.EndedAt) {
		row.DoneAt = row.EndedAt
	}
	row.Took, row.AsksTook = milliseconds(since(row.StartedAt, row.EndedAt)), milliseconds(m.asking)
	return row
}

// checkMark is a rule's continued run run whole and compared: an entry of its tick's figures.
type checkMark struct {
	rule, mode, runner string
	started, ended     time.Time
	said               *runner.Checked // nil when the runner did not answer
	outcome, detail    string
	left, cause        string // why the new bars of its rule stopped continuing its run there, and what made it
}

func (m *checkMark) answered(at time.Time, said *runner.Checked, err error) {
	m.ended, m.said = at, said
	if err != nil {
		m.outcome, m.detail = outcomeOf(err), pytext.Head(err.Error(), detailCharacters)
	}
}

func (m *checkMark) leftContinued(why, cause string) {
	m.left, m.cause = pytext.Head(why, detailCharacters), cause
}

func (m *checkMark) figure() *pyjson.Object {
	figure := pyjson.Obj(
		"rule_id", m.rule, "mode", m.mode, "runner", m.runner, "ms", milliseconds(since(m.started, m.ended)),
		"pinets_ms", nil, "bars", nil, "compared", 0, "same", nil, "differences", []string(nil), "outcome", m.outcome,
		"detail", orNull(m.detail),
	)
	if m.said != nil {
		differences := make([]string, min(3, len(m.said.Differences)))
		for i := range differences {
			differences[i] = pytext.Head(m.said.Differences[i], detailCharacters)
		}
		figure.Set("pinets_ms", m.said.Milliseconds).Set("bars", m.said.Bars).Set("compared", m.said.Compared).
			Set("same", pyjson.OrNull(m.said.Same)).Set("differences", differences)
	}
	if m.left != "" {
		figure.Set("left_continued", m.left).Set("cause", m.cause)
	}
	return figure
}

// tickMark is one tick of the engine as it goes.
type tickMark struct {
	postgres.EngineTick
	first            bool    // since the engine started: the feed it read may have stopped with it, at a deploy
	reading, writing float64 // the seconds spent reading the feed's bars, and writing the states
	runs             []*runMark
	checks           []*checkMark
}

// row is its row once it is done, with the rows of its runs.
func (t *tickMark) row(at time.Time, held memory) (postgres.EngineTick, []postgres.RuleRun) {
	row, runs := t.EngineTick, make([]postgres.RuleRun, len(t.runs))
	for i, run := range t.runs {
		runs[i] = run.row()
		if run.Kind == aLoad {
			row.Loads++
		}
		if run.Outcome != ranWell {
			row.Failed++
		}
	}
	row.Runs = len(runs)
	row.EndedAt = at
	if at.Before(row.At) {
		row.EndedAt = row.At
	}
	row.Took = milliseconds(since(row.At, at))
	row.Read, row.Wrote = milliseconds(t.reading), milliseconds(t.writing)
	row.Error = pytext.Head(row.Error, detailCharacters)
	row.Figures = &pyjson.Object{}
	if t.first {
		row.Figures.Set("first", true)
	}
	if len(t.checks) > 0 {
		checks := make([]*pyjson.Object, len(t.checks))
		for i, check := range t.checks {
			checks[i] = check.figure()
		}
		row.Figures.Set("checks", checks)
	}
	held.in(&row)
	return row, runs
}

// memory is what the runners, the engine and its container hold as a tick ends. What the system does not say is not known.
type memory struct {
	live, shadow, engine *process.Memory
	container            *process.Usage
	kills                *int // the programs of the container that the kernel stopped for memory
}

func readMemory(live, shadow scripts) memory {
	kernel := process.Kernel{}
	return memory{
		live: known(live.Memory()), shadow: known(shadow.Memory()), engine: known(kernel.Memory(os.Getpid())),
		container: known(kernel.ContainerMemory()), kills: known(kernel.Kills()),
	}
}

func known[T any](value T, is bool) *T {
	if !is {
		return nil
	}
	return &value
}

func (m memory) in(row *postgres.EngineTick) {
	if m.live != nil {
		row.LiveRSS, row.LivePeak = &m.live.Held, &m.live.Most
	}
	if m.shadow != nil {
		row.ShadowRSS, row.ShadowPeak = &m.shadow.Held, &m.shadow.Most
	}
	if m.engine != nil {
		row.EngineRSS = &m.engine.Held
	}
	if m.container != nil {
		row.MemoryUsed, row.MemoryLimit = new(inMB(m.container.Used)), new(inMB(m.container.Limit))
	}
	row.OOMKills = m.kills
}

func inMB(bytes int64) float64 { return pynum.Round(float64(bytes)/(1<<20), 1) }

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// modeOf is how a rule is said to run in what is measured and journaled: live, or shadow.
func modeOf(rule *pine.Program) string {
	if rule.Mode == pine.Live {
		return string(pine.Live)
	}
	return string(pine.Shadow)
}
