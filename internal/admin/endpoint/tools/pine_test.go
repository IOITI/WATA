package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/pyjson"
)

// A run too large for Claude's context has its plots' points thinned first, the first and the last kept, then the alerts
// listed cut, and says so; what is summarised stays whole.
func TestARunTooLargeForClaudesContextIsThinnedAndSaysSo(t *testing.T) {
	run := func(plots, alerts int) *pyjson.Object {
		points := make([]any, 300)
		for i := range points {
			points[i] = []any{fmt.Sprintf("2026-10-13T%02d:%02d:%02dZ", 7+i/360, i/6%60, i%6*10), 25_000.5 + float64(i)}
		}
		drawn := &pyjson.Object{}
		for i := range plots {
			drawn.Set(fmt.Sprintf("Plot %d", i), pyjson.Obj("bars", int64(16_500), "na_share", 0.0, "min", 24_728.1, "max", 25_273.1, "points", points))
		}
		listed := make([]any, alerts)
		for i := range listed {
			listed[i] = pyjson.Obj("bar_time", "2026-10-13T07:00:00Z", "closed_at", "2026-10-13T07:00:10Z", "type", "alertcondition",
				"title", "Every", "message", `{"action": "long"}`)
		}
		return pyjson.Obj("ok", true, "bars", int64(16_500), "plots", drawn, "alerts_by_title", pyjson.Obj("Every", int64(16_500)),
			"alerts", listed, "alerts_listed_of", int64(16_500), "alerts_total", int64(16_500), "warnings", []any{}, "runtime_warnings", []any{})
	}
	for _, c := range []struct{ plots, alerts, points, listed int }{{2, 100, 255, 100}, {12, 100, 40, 100}, {12, 500, 0, 210}} {
		found := fitted(run(c.plots, c.alerts))
		said := found.In("fitted")
		plot := found.In("plots").In("Plot 0")
		if sized(found) > 32_000 || said.Get("points_per_plot") != c.points || said.Get("alerts_listed") != c.listed ||
			plot.Get("min") != 24_728.1 || found.In("alerts_by_title").Get("Every") != int64(16_500) {
			t.Error(c, sized(found), string(pyjson.MustMarshal(said, pyjson.Style{})))
		}
		if points := plot.List("points"); c.points >= 2 && (points[0].([]any)[1] != 25_000.5 || points[len(points)-1].([]any)[1] != 25_299.5) {
			t.Error(c, "the first and the last")
		}
	}
	if whole := fitted(run(1, 10)); whole.Has("fitted") || len(whole.In("plots").In("Plot 0").List("points")) != 300 {
		t.Error("cut though it fits")
	}
}

// Claude saves its own scripts, keeps a bounded number of them, and changes and removes none of the operator's, nor one a
// rule runs.
func TestClaudeSavesAndRemovesItsOwnScriptsOnly(t *testing.T) {
	b := newBench(t)
	b.research.Limits.Scripts = 2
	theirs := b.research.Scripts.All()[0].ID
	source := func(name string) *pyjson.Object {
		return pyjson.Obj("source", "//@version=6\nindicator(\""+name+"\")\nplot(close)\n", "name", name)
	}
	mine := b.answer("pine_save", source("Mine")).Text("id")
	if again := b.answer("pine_save", source("Mine").Set("source", "//@version=6\nindicator(\"Mine\")\nplot(open)\n").Set("script_id", mine)); again.Get("version") == int64(1) {
		t.Error("no new version")
	}
	if saved, err := b.research.Scripts.Script(mine); err != nil || saved.MadeBy != claude {
		t.Error("not Claude's", err)
	}
	b.refuses("save the change as a new script", "pine_save", source("Cross").Set("script_id", theirs))
	b.refuses("needs a name", "pine_save", source("").Set("name", ""))
	pinned := b.answer("pine_save", pyjson.Obj("source", crossSource, "name", "Claude cross")).Text("id")
	b.refuses("pine_delete one first", "pine_save", source("Third"))
	b.refuses("only its own", "pine_delete", pyjson.Obj("script_id", theirs))
	b.answer("rule_shadow_save", b.newRule("script_id", pinned))
	b.refuses("is used by", "pine_delete", pyjson.Obj("script_id", pinned))
	if answer := b.answer("pine_delete", pyjson.Obj("script_id", mine)); answer.Get("removed") != mine {
		t.Error(answer.Get("removed"))
	}
	if left := b.research.Scripts.All(); len(left) != 2 {
		t.Error(len(left))
	}
}

// Whatever the notes, an answer holds those that fit, one at least, and pages the rest; a day's are its newest, in the
// order written, with how many there are.
func TestTheNotesOfAnAnswerFitAndTheRestIsPaged(t *testing.T) {
	notes := []*pyjson.Object{}
	for i := range 30 {
		notes = append(notes, pyjson.Obj("id", fmt.Sprintf("n%02d", i), "text", strings.Repeat("x", 2_000)))
	}
	page := notesPage(pyjson.Obj("notes", notes, "offset", int64(0), "total", int64(30)))
	listed := len(page.List("notes"))
	if listed < 1 || listed >= 30 || sized(page) > endpoint.ContextChars || page.Get("next_offset") != listed {
		t.Error(listed, sized(page), page.Get("next_offset"))
	}
	if long := fitting([]*pyjson.Object{pyjson.Obj("text", strings.Repeat("x", 100))}, 10); len(long) != 1 {
		t.Error("none listed")
	}
	day := notesOfDay(&pyjson.Object{}, notes, 30)
	newest := day.List("notes")
	if len(newest) >= 30 || newest[len(newest)-1].(*pyjson.Object).Get("id") != "n29" || newest[0].(*pyjson.Object).Text("id") >= "n29" ||
		day.Get("notes_total") != 30 {
		t.Error(len(newest), day.Get("notes_total"))
	}
}

// pagedNotes are a day's notes, more than one reading gives.
type pagedNotes struct {
	MarketDays
	count int
}

func (p pagedNotes) DayNotes(q daynotes.Query) (*pyjson.Object, error) {
	notes := []*pyjson.Object{}
	for i := q.Offset; i < min(p.count, q.Offset+q.Limit); i++ {
		notes = append(notes, pyjson.Obj("text", fmt.Sprintf("note %d", i)))
	}
	var next any
	if q.Offset+q.Limit < p.count {
		next = int64(q.Offset + q.Limit)
	}
	return pyjson.Obj("notes", notes, "total", int64(p.count), "next_offset", next), nil
}

func TestADayOfMoreNotesThanAReadingGivesItsNewest(t *testing.T) {
	notes, total, err := newestNotes(pagedNotes{count: 120}, "2026-11-05")
	if err != nil || total != 120 || len(notes) != daynotes.MostListed || notes[len(notes)-1].Text("text") != "note 119" {
		t.Error(len(notes), total, err)
	}
}

// What a study or a reading is refused before anything is read, and what a check is of.
func TestStudiesAndReadingsRefused(t *testing.T) {
	b, _, _ := writing(t)
	script := b.research.Scripts.All()[0].ID
	b.call("pine_check", pyjson.Obj("source", "s", "name", "Simple"))
	b.call("pine_check", pyjson.Obj("script_id", script, "version", int64(1)))
	if len(b.studied) != 2 || b.studied[0].Get("source") != "s" || b.studied[0].Has("script") ||
		b.studied[1].In("script").Get("id") != script || b.studied[1].Has("source") {
		t.Error(b.studied)
	}
	b.refuses("one of them", "pine_check", pyjson.Obj())
	b.refuses("one of them", "pine_check", pyjson.Obj("source", "s", "script_id", script))
	week := pyjson.Obj("asset", "capital/US100", "start_day", "2026-10-13", "end_day", "2026-10-20", "interval_seconds", int64(10), "format", "csv")
	b.refuses("7 days at most", "data_bars", week)
	b.refuses("seconds", "data_bars", pyjson.Obj("asset", "capital/US100", "start_day", "2026-10-13", "interval_seconds", int64(5)))
	b.research.Studies = nil
	b.refuses("not available", "pine_check", pyjson.Obj("source", "s"))
	b.research.Backtests = nil
	b.refuses("admin.backtests_enabled", "backtest_list", pyjson.Obj())
}

// Without the Market days page its tools say so, and a part about one day asks for it before anything is read.
func TestTheMarketToolsRefused(t *testing.T) {
	b := newBench(t)
	for _, tool := range []string{"market_days", "day_map"} {
		b.research.MarketDays = nil
		b.refuses("not available", tool, pyjson.Obj())
		b.research.MarketDays = pagedNotes{}
		b.refuses("part is one of", tool, pyjson.Obj("part", "nothing"))
	}
	b.refuses("part session needs the day", "market_days", pyjson.Obj("part", "session"))
	b.refuses("part day needs the day", "day_map", pyjson.Obj("part", "day"))
	b.refuses("part similar needs the day", "day_map", pyjson.Obj("part", "similar"))
}

// A run is asked of the study with the trading timezone and its days, a source not saved named Draft.
func TestARunIsStudiedInTheTradingTimezone(t *testing.T) {
	b, _, _ := writing(t)
	b.call("pine_run", pyjson.Obj("asset", "capital/US100", "start_day", "2026-10-13", "end_day", "2026-10-14", "source", "s",
		"bars", "45S", "inputs", pyjson.Obj("in_0", int64(9)), "points", int64(50)))
	if len(b.studied) != 1 {
		t.Fatal(b.studied)
	}
	asked := b.studied[0]
	for key, want := range map[string]any{"mode": "run", "from": "2026-10-13", "to": "2026-10-14", "timezone": "Europe/Paris",
		"bars": "45S", "points": int64(50), "name": "Draft"} {
		if got := asked.Get(key); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Error(key, got)
		}
	}
	if asked.In("inputs").Get("in_0") != int64(9) {
		t.Error(asked.Get("inputs"))
	}
}

// drawnRun is one finished run as chart_view reads it: its folder, its trades, signals and days.
type drawnRun struct {
	Backtests
	folder               string
	trades, signals, day []*pyjson.Object
}

func (d drawnRun) FolderOf(string) (string, error)          { return d.folder, nil }
func (d drawnRun) Trades(string) ([]*pyjson.Object, error)  { return d.trades, nil }
func (d drawnRun) Signals(string) ([]*pyjson.Object, error) { return d.signals, nil }
func (d drawnRun) Days(string) ([]*pyjson.Object, error)    { return d.day, nil }

// A run's day is viewed with what the run ran: its script, libraries and inputs (one changed), on its bars, in its engine
// day, with the day's trades and the signals that made none. Another script on other bars keeps the run's trades.
func TestARunsDayIsViewedWithWhatItRan(t *testing.T) {
	b, _, _ := writing(t)
	folder := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(folder, "sources"), 0o700); err != nil {
		t.Fatal(err)
	}
	write("sources/s1-v2.pine", "the script")
	write("sources/l1-v1.pine", "the library")
	write("status.json", `{"state": "done"}`)
	write("days.json", `[{"day": "2026-10-14"}]`)
	write("settings.json", `{"settings": {"timezone": "Europe/Paris", "restart_time": "20:15", "trading_end_hour": 24}}`)
	write("request.json", `{"kind": "run", "from": "2026-10-13", "to": "2026-10-14", "source": {"kind": "pine", "rule": {
		"name": "Cross", "script": {"id": "s1", "version": 2}, "libraries": [{"id": "l1", "version": 1, "name": "Maths"}],
		"inputs": [{"id": "in_0", "value": 12}], "asset": {"provider": "dukascopy", "key": "us100"}, "side": "bid",
		"bars": {"type": "range", "ticks": 60}, "alerts": [{"title": "Enter Long", "action": "long"}]}}}`)
	b.research.Backtests = drawnRun{folder: folder,
		trades: []*pyjson.Object{pyjson.Obj("id", int64(1), "day", "2026-10-13"), pyjson.Obj("id", int64(2), "day", "2026-10-14")},
		signals: []*pyjson.Object{
			pyjson.Obj("day", "2026-10-14", "fate", "executed", "action", "short", "decided_at", "2026-10-14T13:00:02Z"),
			pyjson.Obj("day", "2026-10-14", "fate", "refused", "action", "long", "rule", "day_profit", "reason", "Daily target met",
				"decided_at", "2026-10-14T14:00:02Z"),
			pyjson.Obj("day", "2026-10-14", "fate", "unpriced", "action", "long", "arrived_at", "2026-10-14T15:00:00Z"),
			pyjson.Obj("day", "2026-10-13", "fate", "refused", "action", "long", "decided_at", "2026-10-13T08:00:00Z")},
		day: []*pyjson.Object{pyjson.Obj("day", "2026-10-14", "regime", pyjson.Obj("day_type", "Mixed"))}}
	view := func(given *pyjson.Object) *pyjson.Object {
		t.Helper()
		b.studied = nil
		text, _ := b.call("chart_view", given)
		if len(b.studied) != 1 {
			t.Fatal("not studied: ", text)
		}
		return b.studied[0]
	}
	said := func(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Compact: true})) }
	on := func() *pyjson.Object { return pyjson.Obj("day", "2026-10-14", "run_id", "20261019-200000-abcdef") }

	asked := view(on().Set("inputs", pyjson.Obj("in_0", int64(20), "in_1", true)))
	paris := time.FixedZone("", 2*3600)
	for key, want := range map[string]any{
		"parts.script.source": "the script",
		"parts.libraries":     `[{"name":"Maths","id":"l1","version":1,"source":"the library"}]`,
		"parts.inputs":        `[{"id":"in_0","value":20},{"id":"in_1","value":true}]`,
		"parts.chart":         `{"asset":{"provider":"dukascopy","key":"us100"},"side":"bid","bars":{"type":"range","ticks":60}}`,
		"engine":              said([]any{time.Date(2026, 10, 13, 20, 15, 0, 0, time.UTC).Unix(), time.Date(2026, 10, 14, 20, 15, 0, 0, time.UTC).Unix()}),
		"view":                said([]any{time.Date(2026, 10, 14, 8, 0, 0, 0, paris).Unix(), time.Date(2026, 10, 15, 0, 0, 0, 0, paris).Unix()}),
		"history_days":        "1",
		"alerts":              `{"Enter Long":"long"}`,
		"trades":              `[{"id":2,"day":"2026-10-14"}]`,
		"signals_by_fate":     `{"executed":1,"refused":1,"unpriced":1}`,
		"regime":              `{"day_type":"Mixed"}`,
		"signals": `[{"at":"2026-10-14T14:00:02Z","action":"long","fate":"refused","rule":"day_profit","reason":"Daily target met"},` +
			`{"at":"2026-10-14T15:00:00Z","action":"long","fate":"unpriced","rule":null,"reason":null}]`,
	} {
		var got any = asked
		for _, part := range strings.Split(key, ".") {
			got = got.(*pyjson.Object).Get(part)
		}
		if text, is := got.(string); is {
			if text != want {
				t.Error(key, text)
			}
		} else if said(got) != want {
			t.Error(key, said(got))
		}
	}

	another := view(on().Set("bars", "5").Set("source", "s").Set("history_days", int64(3)))
	if another.Has("parts") || another.Get("source") != "s" || another.Get("bars") != "5" || another.Get("asset") != "dukascopy/us100" ||
		another.Get("side") != "bid" || another.Get("history_days") != int64(3) || len(another.List("trades")) != 1 {
		t.Error(said(another))
	}
	b.refuses("not one of its days", "chart_view", on().Set("day", "2026-10-20"))

	// The hours asked are the trading timezone's, and a day without a run needs its asset.
	zoomed := view(pyjson.Obj("day", "2026-10-14", "asset", "capital/US100", "start", "15:30", "end", "16:15"))
	if want := said([]any{time.Date(2026, 10, 14, 15, 30, 0, 0, paris).Unix(), time.Date(2026, 10, 14, 16, 15, 0, 0, paris).Unix()}); said(zoomed.Get("view")) != want ||
		zoomed.Get("side") != "bid" || zoomed.Get("bars") != "1" || zoomed.Has("script") || zoomed.Has("source") {
		t.Error(said(zoomed))
	}
	b.refuses("HH:MM", "chart_view", pyjson.Obj("day", "2026-10-14", "asset", "capital/US100", "start", "9h"))
	b.refuses("end comes after start", "chart_view", pyjson.Obj("day", "2026-10-14", "asset", "capital/US100", "start", "12:00", "end", "12:00"))
	b.refuses("Name the asset", "chart_view", pyjson.Obj("day", "2026-10-14"))
	b.refuses("not both", "chart_view", pyjson.Obj("day", "2026-10-14", "asset", "capital/US100", "source", "s", "script_id", "s1"))
}
