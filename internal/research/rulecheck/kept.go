package rulecheck

import (
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// ReadTested reads back a run test as a report keeps it (Tested.Object), to say its findings again of the source as it
// is read now. What it does not hold is left empty.
func ReadTested(kept *pyjson.Object) *Tested {
	text := func(of *pyjson.Object, key string) string {
		value := of.Get(key)
		if !pyjson.Truthy(value) {
			return ""
		}
		return pytext.Str(value)
	}
	number := func(of *pyjson.Object, key string) int {
		value, _ := pyjson.Number(of.Get(key))
		return int(value)
	}
	titles := func(of *pyjson.Object, key string) []string {
		var found []string
		for _, one := range of.List(key) {
			found = append(found, pytext.Str(one))
		}
		return found
	}
	tested := &Tested{Settings: kept.In("settings"), NaPlots: titles(kept, "na_plots"), Spoken: text(kept, "spoken")}
	for _, day := range kept.Objects("days") {
		run := Run{From: text(day, "from"), To: text(day, "to"), Bars: number(day, "bars"), Alerts: number(day, "alerts")}
		if value, is := pyjson.Number(day.Get("milliseconds")); is {
			run.Milliseconds = new(int64(value))
		}
		tested.Days = append(tested.Days, run)
	}
	for _, one := range kept.Objects("alerts") {
		stat := Stat{Title: text(one, "title"), Count: number(one, "count"), Repeats: number(one, "repeats"), Longest: number(one, "longest")}
		if value, is := pyjson.Number(one.Get("share")); is {
			stat.Share = &value
		}
		tested.Alerts = append(tested.Alerts, stat)
	}
	for _, one := range kept.Objects("same_bar") {
		pair := Pair{Bars: number(one, "bars")}
		copy(pair.Titles[:], titles(one, "titles"))
		tested.SameBar = append(tested.SameBar, pair)
	}
	for _, one := range kept.Objects("candidates") {
		tested.Candidates = append(tested.Candidates, Candidate{Title: text(one, "title"), Marked: number(one, "marked")})
	}
	checked := kept.In("checkpoints")
	points := func(key string) []Checkpoint {
		var found []Checkpoint
		for _, one := range checked.Objects(key) {
			found = append(found, Checkpoint{Bar: text(one, "bar_time"), Count: number(one, "count"), Said: text(one, "said")})
		}
		return found
	}
	if checked != nil {
		tested.Checkpoints = Checkpoints{
			Planned: number(checked, "planned"), Run: number(checked, "run"), Skipped: number(checked, "skipped"),
			Stopped: pyjson.Truthy(checked.Get("stopped")), Probed: number(checked, "probed"),
			AtTheBar: points("at_the_bar"), Earlier: points("earlier"),
			PlotsDiffer: titles(checked, "plots_differ"), LiveTitles: titles(checked, "live_titles"),
		}
		// A test made before the count was kept compared at every bar.
		tested.Checkpoints.WithAlerts = tested.Checkpoints.Run
		if checked.Has("with_alerts") {
			tested.Checkpoints.WithAlerts = number(checked, "with_alerts")
		}
	}
	if history := kept.In("history"); history != nil {
		tested.History = &History{Days: number(history, "history_days"), Compared: number(history, "compared"), Differing: number(history, "differing")}
	}
	if failure := kept.In("failure"); pyjson.Truthy(failure) {
		tested.Failure = &Failure{Message: failure.Get("message"), File: failure.Get("file"), Line: failure.Get("line")}
	}
	for _, one := range kept.Objects("runtime_warnings") {
		tested.Warnings = append(tested.Warnings, one.Get("message"))
	}
	if value, is := pyjson.Number(kept.Get("seconds")); is {
		tested.Seconds = &value
	}
	return tested
}
