package rulecheck

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// Format is raised when what the run test keeps or finds changes: a report made before says it was made by an older
// check.
const Format = 1

const (
	// Of an alert that fires again on the next bar this share of the times or more, at least this many times.
	repeatsShare = 0.5
	repeatsLeast = 5
	// Whole runs of an engine day: Claude's shadow rules are refused over 2 s (admin.mcp.shadow_day_ms); the engine
	// evaluates its rules every 10 s.
	slowNote   = 2000 // milliseconds
	slowChange = 8000
	examples   = 3
)

var needsAlerts = []string{"no-alerts", "alert-messages", "strategy"}

// What may repaint that a run ending at a bar shows: timenow and math.random read the test's own clock in both runs.
var seenByTheTest = []string{"bar-state", "bar-end", "other-series", "visible-range", "strategy-state"}

// Run is one engine day a test ran.
type Run struct {
	From, To     string
	Bars, Alerts int
	Milliseconds *int64
}

// Checkpoint is a difference found at a bar a run was ended at.
type Checkpoint struct {
	Bar   string
	Count int // of the alerts at earlier bars that differ; 0 for a difference at the bar itself
	Said  string
}

func (c Checkpoint) object() *pyjson.Object {
	o := pyjson.Obj("bar_time", c.Bar)
	if c.Count > 0 {
		o.Set("count", c.Count)
	}
	return o.Set("said", c.Said)
}

// Checkpoints are the runs ended at chosen bars, and what they found.
type Checkpoints struct {
	Planned, Run, Skipped int
	Stopped               bool // out of time
	WithAlerts, Probed    int
	AtTheBar, Earlier     []Checkpoint
	PlotsDiffer           []string
	LiveTitles            []string // of the alerts only live raised
}

// Candidate is an event the script only draws, and on how many bars.
type Candidate struct {
	Title  string
	Marked int
}

// History is what one more day of history changed.
type History struct{ Days, Compared, Differing int }

// Failure is what stopped the runner: its message and where in the source, as it said them.
type Failure struct{ Message, File, Line any }

// Tested is what a run test found on recorded bars.
type Tested struct {
	Settings    *pyjson.Object // what it was run with
	Days        []Run
	Alerts      []Stat
	SameBar     []Pair
	Candidates  []Candidate
	Checkpoints Checkpoints
	History     *History
	NaPlots     []string
	Warnings    []any // the messages PineTS warned
	Failure     *Failure
	Spoken      string   // the days it covered, "" when the run did not get that far
	Seconds     *float64 // that it took
}

const mostWarnings = 10 // of those the runs were ended with

// Warn keeps what a run was ended with, once however many of the runs say it.
func (t *Tested) Warn(message any) {
	told := slices.ContainsFunc(t.Warnings, func(one any) bool { return pyjson.Equal(one, message) })
	if pyjson.Truthy(message) && !told && len(t.Warnings) < mostWarnings {
		t.Warnings = append(t.Warnings, message)
	}
}

// Object is the test as a report keeps it.
func (t *Tested) Object() *pyjson.Object {
	days := list(t.Days, func(d Run) any {
		return pyjson.Obj("from", d.From, "to", d.To, "bars", d.Bars, "alerts", d.Alerts, "milliseconds", pyjson.OrNull(d.Milliseconds))
	})
	alerts := list(t.Alerts, func(s Stat) any { return s.Object() })
	pairs := list(t.SameBar, func(p Pair) any { return pyjson.Obj("titles", []any{p.Titles[0], p.Titles[1]}, "bars", p.Bars) })
	candidates := list(t.Candidates, func(c Candidate) any { return pyjson.Obj("title", c.Title, "marked", c.Marked) })
	c := &t.Checkpoints
	checkpoints := pyjson.Obj(
		"planned", c.Planned, "run", c.Run, "skipped", c.Skipped, "stopped", c.Stopped, "with_alerts", c.WithAlerts, "probed", c.Probed,
		"at_the_bar", list(c.AtTheBar, func(c Checkpoint) any { return c.object() }),
		"earlier", list(c.Earlier, func(c Checkpoint) any { return c.object() }),
		"plots_differ", texts(c.PlotsDiffer), "live_titles", texts(c.LiveTitles),
	)
	var history, failure any
	if h := t.History; h != nil {
		history = pyjson.Obj("history_days", h.Days, "compared", h.Compared, "differing", h.Differing)
	}
	if f := t.Failure; f != nil {
		failure = pyjson.Obj("message", f.Message, "file", f.File, "line", f.Line)
	}
	o := pyjson.Obj(
		"format", Format, "settings", t.Settings, "days", days, "alerts", alerts, "same_bar", pairs, "candidates", candidates,
		"checkpoints", checkpoints, "history", history, "na_plots", texts(t.NaPlots),
		"runtime_warnings", list(t.Warnings, func(said any) any { return pyjson.Obj("message", said) }), "failure", failure,
	)
	if t.Spoken != "" {
		o.Set("spoken", t.Spoken)
	}
	if t.Seconds != nil {
		o.Set("seconds", *t.Seconds)
	}
	return o
}

// list is a slice as JSON writes it: never null.
func list[T any](items []T, each func(T) any) []any {
	made := make([]any, len(items))
	for i, item := range items {
		made[i] = each(item)
	}
	return made
}

func texts(items []string) []any {
	return list(items, func(s string) any { return s })
}

// listed says names once each: a, b and c.
func listed(names []string) string {
	var unique []string
	for _, name := range names {
		if !slices.Contains(unique, name) {
			unique = append(unique, name)
		}
	}
	if len(unique) <= 1 {
		return strings.Join(unique, "")
	}
	return strings.Join(unique[:len(unique)-1], ", ") + " and " + unique[len(unique)-1]
}

func quoted(names []string) string {
	said := make([]string, len(names))
	for i, name := range names {
		said[i] = "“" + name + "”"
	}
	return listed(said)
}

// Plural is a count of things: 1 bar, 1,200 bars.
func Plural(count int, one string) string {
	if count != 1 {
		one += "s"
	}
	return pynum.GroupedInt(int64(count)) + " " + one
}

func finding(id, area, level, message string, fix any) *pyjson.Object {
	return pyjson.Obj("id", id, "area", area, "level", level, "message", message, "fix", fix,
		"places", []any{}, "count", 1, "excerpt", nil, "through", nil)
}

const decideWithout = "Find what its alerts read that a run gives otherwise at its last bar (the findings above), and decide without it."

// Findings say what a run test found of a source that check, its static check, read.
func Findings(tested *Tested, check *pyjson.Object) []*pyjson.Object {
	var found []*pyjson.Object
	add := func(id, area, level, message string, fix any) *pyjson.Object {
		one := finding(id, area, level, message, fix)
		found = append(found, one)
		return one
	}
	if failure := tested.Failure; failure != nil {
		where := ""
		if pyjson.Truthy(failure.Line) && (failure.File == nil || failure.File == "script") {
			where = " (line " + pytext.Str(failure.Line) + ")"
		}
		add("fails-on-bars", "wata", "blocks", "It fails on WATA's bars: "+pytext.Str(failure.Message)+where+".", nil)
		return found
	}
	bars := 0
	for _, day := range tested.Days {
		bars += day.Bars
	}
	if bars == 0 {
		add("no-bars", "wata", "note", "No recorded bars on those days: nothing was run.", nil)
		return found
	}
	spoken := tested.Spoken
	if spoken == "" {
		spoken = "those days"
	}
	checked := &tested.Checkpoints
	if checked.Run != 0 {
		tried := Plural(checked.Run, "bar")
		if at := checked.AtTheBar; len(at) > 0 {
			said := make([]string, 0, examples)
			for _, one := range at[:min(len(at), examples)] {
				said = append(said, one.Said)
			}
			add("repaints-at-the-bar", "repaint", "repaints", fmt.Sprintf(
				"At %d of the %s tested, a run ending there, as live has it, raised other alerts than the day's run, as a backtest has it: %s.",
				len(at), tried, strings.Join(said, "; ")), decideWithout).
				Set("examples", list(at[:min(len(at), examples)], func(c Checkpoint) any { return c.object() }))
		}
		if earlier := checked.Earlier; len(earlier) > 0 {
			add("repaints-earlier", "repaint", "repaints", fmt.Sprintf(
				"At %d of the %s tested, its alerts at earlier bars changed once later bars came: a backtest of the day shows other signals than live had. %s.",
				len(earlier), tried, earlier[0].Said), decideWithout).
				Set("examples", list(earlier[:min(len(earlier), examples)], func(c Checkpoint) any { return c.object() }))
		}
		if same := len(checked.AtTheBar) == 0 && len(checked.Earlier) == 0; same && checked.WithAlerts != 0 {
			add("same-live-and-backtest", "repaint", "note",
				"At the "+tried+" tested on "+spoken+", its alerts were the same live and in a backtest.", nil)
		} else if same {
			add("no-alert-compared", "repaint", "note",
				"At the "+tried+" tested on "+spoken+", no alert came, live or in a backtest: "+
					"the test could not compare them, and what may repaint stays as its source reads.",
				"Test it on other days, or on bars where it alerts more often.")
		}
		if len(checked.PlotsDiffer) > 0 {
			add("plots-differ", "repaint", "note", "Its plots "+quoted(checked.PlotsDiffer)+
				" read otherwise at the last bar of a run than in the day's run: what it draws there repaints.", nil)
		}
	}
	var declared []string
	for _, alert := range check.Objects("alerts") {
		if title := alert.Get("title"); pyjson.Truthy(title) {
			declared = append(declared, pytext.Str(title))
		}
	}
	for _, entry := range tested.Alerts {
		if entry.Count >= repeatsLeast && float64(entry.Repeats) >= repeatsShare*float64(entry.Count) {
			add("fires-every-bar", "alerts", "change", fmt.Sprintf(
				"“%s” fires at every bar while its condition holds: %s on %s, %s of them on the bar after another, up to %s in a row. "+
					"A rule refuses a second entry while one is open, but enters again at the next bar after each exit.",
				entry.Title, Plural(entry.Count, "time"), spoken, pynum.GroupedInt(int64(entry.Repeats)), pynum.GroupedInt(int64(entry.Longest))),
				"Fire on the change: `cond and not cond[1]`, or keep a `var` state.").Set("title", entry.Title)
		}
	}
	// An alert raised only live fired too: never firing in the days' runs is then its repainting, said above.
	var silent []string
	for _, title := range declared {
		fired := slices.ContainsFunc(tested.Alerts, func(s Stat) bool { return s.Title == title }) || slices.Contains(checked.LiveTitles, title)
		if !fired {
			silent = append(silent, title)
		}
	}
	if len(silent) > 0 {
		add("never-fires", "alerts", "change", quoted(silent)+" never fired on "+spoken+": check its inputs, or the bars it is run on.", nil)
	}
	if len(tested.SameBar) > 0 {
		pair := tested.SameBar[0]
		add("same-bar", "alerts", "note", quoted(pair.Titles[:])+" fired on the same bar "+Plural(pair.Bars, "time")+
			": a rule sends an entry before a close of the same bar, and both of two entries.", nil).
			Set("titles", []any{pair.Titles[0], pair.Titles[1]})
	}
	if len(tested.Candidates) > 0 {
		said := make([]string, len(tested.Candidates))
		for i, one := range tested.Candidates {
			said[i] = "“" + one.Title + "” " + Plural(one.Marked, "time")
		}
		add("candidates-marked", "alerts", "note", "As alerts, the events it draws would have fired: "+listed(said)+", on "+spoken+".", nil)
	}
	if len(tested.NaPlots) > 0 {
		add("na-plots", "wata", "note", "Its plots "+quoted(tested.NaPlots)+" have no value on any bar of the days tested: they draw nothing there, "+
			"by design (a candle with no colour of its own) or because something they read has none on WATA.", nil)
	}
	if h := tested.History; h != nil && h.Differing != 0 {
		add("history-sensitive", "wata", "note", fmt.Sprintf(
			"With %s of history instead of %d, %s of its %s on %s change: it needs more warm-up, and TradingView, with years of history, may show others.",
			Plural(h.Days, "day"), h.Days-1, pynum.GroupedInt(int64(h.Differing)), Plural(h.Compared, "alert"), spoken),
			fmt.Sprintf("Give the rule %d days of history or more.", h.Days))
	}
	whole := check.Get("wholeBecause")
	slowest, longest := int64(0), 0
	for _, day := range tested.Days {
		if day.Milliseconds != nil {
			slowest = max(slowest, *day.Milliseconds)
		}
		longest = max(longest, day.Bars)
	}
	seconds := pynum.Grouped(float64(slowest)/1000, 1)
	if pyjson.Truthy(whole) && slowest > slowChange {
		add("slow", "wata", "change", "Each new bar runs it whole, "+seconds+" s for an engine day of "+Plural(longest, "bar")+
			": near the engine's ten seconds, its signals would come late.", "Leave out what makes it run whole (the findings above), or give it fewer days of history.")
	} else if pyjson.Truthy(whole) && slowest > slowNote {
		add("slow", "wata", "note", "Each new bar runs it whole, "+seconds+" s for an engine day: Claude's shadow rules are refused over 2 s.", nil)
	}
	for _, said := range tested.Warnings[:min(len(tested.Warnings), examples)] {
		add("runtime-warning", "wata", "note", "PineTS warned: "+pytext.Str(said), nil)
	}
	return found
}

// Combined is the report of a source: its static findings, those a run test answered set down to notes when it found its
// alerts the same live and in a backtest, then the run test's, and the verdict of them all. tested is nil without one.
func Combined(check *pyjson.Object, tested *Tested) (findings []any, verdict string) {
	var found []*pyjson.Object
	for _, one := range check.Objects("findings") {
		found = append(found, one.Clone())
	}
	if tested != nil {
		ran := Findings(tested, check)
		same := slices.ContainsFunc(ran, func(f *pyjson.Object) bool { return f.Text("id") == "same-live-and-backtest" })
		for _, one := range found {
			if same && one.Text("level") == "risk" && slices.Contains(seenByTheTest, one.Text("id")) {
				one.Set("level", "note").Set("tested", true)
			}
		}
		found = append(found, ran...)
	}
	return list(found, func(f *pyjson.Object) any { return f }), Verdict(found)
}

// Verdict is as ruleCheck.ts's verdictOf: what a rule cannot be, what repaints, may repaint, is to change, worst first.
func Verdict(findings []*pyjson.Object) string {
	blocked, alertsAlone := false, true
	for _, one := range findings {
		if one.Text("level") == "blocks" {
			blocked, alertsAlone = true, alertsAlone && slices.Contains(needsAlerts, one.Text("id"))
		}
	}
	switch {
	case blocked && alertsAlone:
		return "needs_alerts"
	case blocked:
		return "blocked"
	}
	for _, level := range [][2]string{{"repaints", "repaints"}, {"risk", "may_repaint"}, {"change", "to_change"}} {
		if slices.ContainsFunc(findings, func(f *pyjson.Object) bool { return f.Text("level") == level[0] }) {
			return level[1]
		}
	}
	return "ready"
}
