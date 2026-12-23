package rulecheck

import (
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	found, _ := value.(*pyjson.Object)
	return found
}

func read(text string) []any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		panic(err)
	}
	return value.([]any)
}

func whole(value any) int64 {
	n, _ := pyjson.Whole(value)
	return n
}

// alerts reads [bar open, bar close, id, title, type, message, confidence] rows.
func alerts(rows []any) []Alert {
	found := make([]Alert, len(rows))
	for i, one := range rows {
		row := one.([]any)
		found[i] = Alert{Open: whole(row[0]), Close: whole(row[1]), ID: row[2], Title: row[3], Type: row[4], Message: row[5]}
		if confidence, is := pyjson.Number(row[6]); is {
			found[i].Confidence = &confidence
		}
	}
	return found
}

func set(opens []int64) map[int64]bool {
	found := map[int64]bool{}
	for _, open := range opens {
		found[open] = true
	}
	return found
}

func TestPythonPlansTheSameCheckpoints(t *testing.T) {
	reference.Each(t, "plan", func(c struct {
		Opens, Alerted, Live []int64
		Most                 int
		Want                 []int
	}) error {
		got := Plan(c.Opens, set(c.Alerted), set(c.Live), c.Most)
		if !slices.Equal(got, c.Want) {
			return reference.Different(fmt.Sprint(c), got, c.Want)
		}
		return nil
	})
}

func TestPythonComparesTheSame(t *testing.T) {
	reference.Each(t, "compare", func(c struct {
		Day, Prefix string
		End         int64
		Want        map[string][]string
		Words       []string
	}) error {
		found := CompareAt(alerts(read(c.Day)), alerts(read(c.Prefix)), c.End)
		texts := func(keys []Key) []string {
			said := []string{}
			for _, key := range keys {
				said = append(said, key.text())
			}
			return said
		}
		for name, keys := range map[string][]Key{"live_only": found.LiveOnly, "backtest_only": found.BacktestOnly, "earlier": found.Earlier} {
			if got := texts(keys); !slices.Equal(got, c.Want[name]) {
				return reference.Different(fmt.Sprint(c), got, c.Want[name])
			}
		}
		words := []string{}
		for _, key := range found.LiveOnly {
			words = append(words, Said(key, true))
		}
		for _, key := range found.BacktestOnly {
			words = append(words, Said(key, false))
		}
		if !slices.Equal(words, c.Words) {
			return reference.Different(fmt.Sprint(c), words, c.Words)
		}
		return nil
	})
}

func TestPythonCountsTheSame(t *testing.T) {
	reference.Each(t, "stats", func(c struct{ Days, Stats, Same string }) error {
		var days []Day
		for _, one := range read(c.Days) {
			pair := one.([]any)
			day := Day{Alerts: alerts(pair[1].([]any))}
			for _, open := range pair[0].([]any) {
				day.Bars = append(day.Bars, whole(open))
			}
			days = append(days, day)
		}
		tested := Tested{Alerts: Stats(days), SameBar: SameBar(days)}
		made := tested.Object()
		for name, want := range map[string]string{"alerts": c.Stats, "same_bar": c.Same} {
			if got := string(pyjson.MustMarshal(made.Get(name), pyjson.Style{})); got != want {
				return reference.Different(c.Days, got, want)
			}
		}
		return nil
	})
}

// testedFrom reads a test as a report keeps it.
func testedFrom(o *pyjson.Object) *Tested {
	text := func(of *pyjson.Object, key string) string { return of.Text(key) }
	number := func(of *pyjson.Object, key string) int { return int(whole(of.Get(key))) }
	names := func(of *pyjson.Object, key string) []string {
		var found []string
		for _, one := range of.List(key) {
			found = append(found, one.(string))
		}
		return found
	}
	checkpoints := func(of *pyjson.Object, key string) []Checkpoint {
		var found []Checkpoint
		for _, one := range of.Objects(key) {
			found = append(found, Checkpoint{Bar: text(one, "bar_time"), Count: number(one, "count"), Said: text(one, "said")})
		}
		return found
	}
	tested := &Tested{Settings: o.In("settings"), NaPlots: names(o, "na_plots"), Spoken: o.Text("spoken")}
	for _, d := range o.Objects("days") {
		run := Run{From: text(d, "from"), To: text(d, "to"), Bars: number(d, "bars"), Alerts: number(d, "alerts")}
		if d.Get("milliseconds") != nil {
			run.Milliseconds = new(whole(d.Get("milliseconds")))
		}
		tested.Days = append(tested.Days, run)
	}
	for _, a := range o.Objects("alerts") {
		stat := Stat{Title: text(a, "title"), Count: number(a, "count"), Repeats: number(a, "repeats"), Longest: number(a, "longest")}
		if share, is := pyjson.Number(a.Get("share")); is {
			stat.Share = &share
		}
		tested.Alerts = append(tested.Alerts, stat)
	}
	for _, p := range o.Objects("same_bar") {
		titles := p.List("titles")
		tested.SameBar = append(tested.SameBar, Pair{Titles: [2]string{titles[0].(string), titles[1].(string)}, Bars: number(p, "bars")})
	}
	for _, c := range o.Objects("candidates") {
		tested.Candidates = append(tested.Candidates, Candidate{Title: text(c, "title"), Marked: number(c, "marked")})
	}
	c := o.In("checkpoints")
	tested.Checkpoints = Checkpoints{
		Planned: number(c, "planned"), Run: number(c, "run"), Skipped: number(c, "skipped"), Stopped: c.Get("stopped") == true,
		WithAlerts: number(c, "with_alerts"), Probed: number(c, "probed"), AtTheBar: checkpoints(c, "at_the_bar"),
		Earlier: checkpoints(c, "earlier"), PlotsDiffer: names(c, "plots_differ"), LiveTitles: names(c, "live_titles"),
	}
	if h := o.In("history"); h != nil {
		tested.History = &History{Days: number(h, "history_days"), Compared: number(h, "compared"), Differing: number(h, "differing")}
	}
	for _, w := range o.Objects("runtime_warnings") {
		tested.Warnings = append(tested.Warnings, w.Get("message"))
	}
	if f := o.In("failure"); f != nil {
		tested.Failure = &Failure{Message: f.Get("message"), File: f.Get("file"), Line: f.Get("line")}
	}
	if seconds, is := pyjson.Number(o.Get("seconds")); is {
		tested.Seconds = &seconds
	}
	return tested
}

func TestPythonSaysTheSameFindings(t *testing.T) {
	reference.Each(t, "findings", func(c struct {
		Static string
		Tested *string
		Want   string
	}) error {
		check := object(t, c.Static).In("check")
		var tested *Tested
		if c.Tested != nil {
			tested = testedFrom(object(t, *c.Tested))
			// What the test is read as is written back as it was.
			if got, want := string(pyjson.MustMarshal(tested.Object(), pyjson.Style{Unicode: true})), *c.Tested; got != want {
				return reference.Different(c.Static, got, want)
			}
		}
		findings, verdict := Combined(check, tested)
		if got := string(pyjson.MustMarshal(pyjson.Obj("findings", findings, "verdict", verdict), pyjson.Style{})); got != c.Want {
			return reference.Different(fmt.Sprint(c.Static, c.Tested), got, c.Want)
		}
		return nil
	})
}

func TestPythonKeepsAReportUnderTheSameDigest(t *testing.T) {
	reference.Each(t, "digest", func(c struct {
		Source    string
		Libraries []Library
		Want      string
	}) error {
		if got := Digest(c.Source, c.Libraries); got != c.Want {
			return reference.Different(fmt.Sprint(c), got, c.Want)
		}
		return nil
	})
}

func TestPythonSaysTheSameDays(t *testing.T) {
	reference.Each(t, "days", func(c struct {
		Ends         []int64
		Spoken, Text string
		Moment       int64
	}) error {
		if got := SpokenDays(c.Ends); got != c.Spoken {
			return reference.Different(fmt.Sprint(c), got, c.Spoken)
		}
		if got := Moment(c.Moment); got != c.Text {
			return reference.Different(fmt.Sprint(c), got, c.Text)
		}
		return nil
	})
}

func TestPythonMarksTheSameBars(t *testing.T) {
	reference.Each(t, "marked", func(c struct {
		Values string
		Want   int
	}) error {
		if got := Marked(read(c.Values)...); got != c.Want {
			return reference.Different(c.Values, got, c.Want)
		}
		return nil
	})
}
