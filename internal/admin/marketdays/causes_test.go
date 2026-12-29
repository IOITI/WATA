package marketdays_test

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/causes"
	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

const (
	aRule      = "00000000000a"
	aScript    = "00000000000b"
	aSetup     = "00000000000c"
	otherSetup = "00000000000d"
	theRule    = "rule:" + aRule
	theScript  = "script:" + aScript
	theSetup   = "configuration:" + aSetup
)

// traded is a run that made each of these results of its days, one trade each bought at 15:00 UTC.
func traded(results ...any) *pyjson.Object {
	var days, trades, signals []any
	for i := 0; i < len(results); i += 2 {
		day := results[i].(string)
		days = append(days, pyjson.Obj("day", day, "status", "tested", "trades", 1))
		trades = append(trades, pyjson.Obj("id", i, "day", day, "direction", "long", "performance_percent", results[i+1], "profit_loss", 1.0,
			"entry", pyjson.Obj("filled_at", day+"T15:00:00Z", "selected_ask", 5.0, "selected_bid", 4.95),
			"exit", pyjson.Obj("filled_at", day+"T15:30:00Z", "kind", "stop_loss"), "flags", []any{}))
		signals = append(signals, pyjson.Obj("day", day, "action", "long", "fate", "executed"))
	}
	return pyjson.Obj("days", days, "trades", trades, "signals", signals, "settings", pyjson.Obj("max_day_loss", -20.0))
}

// setup is a configuration of the made-up script, of runs each given as its id, its first and its last day.
func setup(id string, version int, turbos string, runs ...[3]string) *pyjson.Object {
	var lines []any
	for _, run := range runs {
		lines = append(lines, pyjson.Obj("id", run[0], "kind", "run", "state", "done", "from", run[1], "to", run[2], "turbos", turbos,
			"source", pyjson.Obj("script", pyjson.Obj("id", aScript, "version", version))))
	}
	return pyjson.Obj("id", id, "kind", "run", "name", "Setup "+id[11:], "latest", lines[0], "runs", lines)
}

type world struct {
	items     []any
	runs      *pyjson.Object
	paper     *pyjson.Object
	rule      *pyjson.Object
	positions func(context.Context, []string, time.Time, time.Time) ([]*pyjson.Object, error)
	changes   []causes.Change
	box       *experiments.LockBox
	opened    []*experiments.Experiment
}

func (w *world) service(t *testing.T) *marketdays.Service {
	t.Helper()
	clock := at(t, "2026-11-20T21:00:00Z")
	service, _ := kept(t, &clock, func(o *marketdays.Options) {
		o.Runs = runs{w.runs, w.paper}
		o.Configurations = func(context.Context) (*pyjson.Object, error) { return pyjson.Obj("items", w.items), nil }
		o.Rules = func() ([]*pyjson.Object, error) {
			if w.rule == nil {
				return nil, nil
			}
			return []*pyjson.Object{w.rule}, nil
		}
		o.Positions, o.LockBox = w.positions, func() *experiments.LockBox { return w.box }
		o.Kept = marketdays.Kept{
			Changes: func(string) ([]causes.Change, error) { return w.changes, nil },
			Linked:  func(string) string { return aSetup },
			Scripts: func() []*pyjson.Object {
				return []*pyjson.Object{pyjson.Obj("id", aScript, "name", "Cross", "versions", []any{
					pyjson.Obj("number", 1, "saved_at", "2026-10-01T10:00:00Z"), pyjson.Obj("number", 2, "saved_at", "2026-11-03T18:00:00Z"),
				})}
			},
			ConfigurationOf: func(run string) string {
				if strings.HasSuffix(run, "-aaaaaa") {
					return aSetup
				}
				return otherSetup
			},
			Experiments: func() ([]*experiments.Experiment, error) { return w.opened, nil },
		}
	})
	return service
}

func day(t *testing.T, text string) pytime.Date {
	t.Helper()
	found, err := pytime.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func write(t *testing.T, s *marketdays.Service, on string, note daynotes.Note) string {
	t.Helper()
	note.Day, note.Text = day(t, on), "made up"
	if !note.Operator {
		note.By = "claude:mac"
	}
	written, err := s.AddNote(t.Context(), marketdays.NoteAsked{Note: note})
	if err != nil {
		t.Fatalf("%s: %v", on, err)
	}
	return written.Text("id")
}

func theCauses(t *testing.T, s *marketdays.Service, strategy string) *pyjson.Object {
	t.Helper()
	found, err := s.Causes(t.Context(), marketdays.CausesAsked{Strategy: strategy})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func theCause(t *testing.T, s *marketdays.Service, strategy, cause string) *pyjson.Object {
	t.Helper()
	found, err := s.Cause(t.Context(), marketdays.CausesAsked{Strategy: strategy}, cause)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func rowOf(t *testing.T, found *pyjson.Object, cause string) *pyjson.Object {
	t.Helper()
	rows := listedIn(found, "rows")
	i := slices.IndexFunc(rows, func(r *pyjson.Object) bool { return r.Get("cause") == cause })
	if i < 0 {
		t.Fatalf("no row of %s", cause)
	}
	return rows[i]
}

// Of the days that two runs tested, the newest run's result is the one read, and its version with it.
func scripted() *world {
	return &world{
		runs: pyjson.Obj(
			"20261110-080000-aaaaaa", traded("2026-11-04", -8.0, "2026-11-05", 3.0, "2026-11-06", -2.0),
			"20261103-080000-aaaaaa", traded("2026-11-02", -5.0, "2026-11-04", 9.0),
			"20261112-080000-bbbbbb", traded("2026-11-09", -4.0),
			"20261113-080000-cccccc", traded("2026-11-10", 50.0),
		),
		paper: &pyjson.Object{},
		items: []any{
			setup(aSetup, 1, "recorded", [3]string{"20261110-080000-aaaaaa", "2026-11-04", "2026-11-06"},
				[3]string{"20261103-080000-aaaaaa", "2026-11-02", "2026-11-04"}),
			setup(otherSetup, 2, "recorded", [3]string{"20261112-080000-bbbbbb", "2026-11-09", "2026-11-09"}),
			setup("00000000000e", 2, "modelled", [3]string{"20261113-080000-cccccc", "2026-11-10", "2026-11-10"}),
		},
	}
}

func TestTheCausesOfAConfigurationAndOfItsScript(t *testing.T) {
	w := scripted()
	s := w.service(t)
	write(t, s, "2026-11-04", daynotes.Note{Causes: []string{"whipsaw"}, Runs: []string{"20261110-080000-aaaaaa"}})
	write(t, s, "2026-11-02", daynotes.Note{Causes: []string{"whipsaw"}, Runs: []string{"20261110-080000-aaaaaa", "20261112-080000-bbbbbb"}})
	write(t, s, "2026-11-09", daynotes.Note{Operator: true, Causes: []string{"whipsaw", "gap"}, About: theScript})
	write(t, s, "2026-11-11", daynotes.Note{Operator: true, Causes: []string{"gap"}, About: theScript}) // no run tested it

	found := theCauses(t, s, theSetup)
	cover := found.In("coverage")
	if cover.Get("sessions") != 4 || cover.Get("losing") != 3 || cover.Get("noted") != 1 || cover.Get("losing_noted") != 1 {
		t.Errorf("the coverage says %v", said(cover))
	}
	if got := said(cover.Get("losing_without")); got != `["2026-11-06", "2026-11-02"]` {
		t.Errorf("without a note: %s", got)
	}
	// The note on two configurations' runs explains neither.
	if of := found.In("unnamed"); of.Get("notes") != 1 || said(of.Get("days")) != `["2026-11-02"]` {
		t.Errorf("%v name none", said(of))
	}
	if row := rowOf(t, found, "whipsaw"); row.Get("sessions") != 1 || row.Get("percent") != -8.0 || row.Get("since") != nil {
		t.Errorf("%s", said(row))
	}

	found = theCauses(t, s, theScript)
	if found.In("coverage").Get("sessions") != 5 || said(found.Get("noted_without_result")) != `["2026-11-11"]` {
		t.Errorf("the script's sessions, a made-up turbo's among them or one lost: %s", said(found.Get("coverage")))
	}
	// Version 2 was saved on the 3rd in the evening: of the noted sessions, only the 9th came after it.
	since := rowOf(t, found, "whipsaw").In("since")
	if since.Get("version") != 2 || said(since.Get("after")) != `{"with": 1, "of": 1}` || since.Get("verdict") != causes.TooEarly {
		t.Errorf("%s", said(since))
	}

	w.opened = []*experiments.Experiment{
		{ID: "e00001", Title: "Another cause", Cause: "gap"},
		{ID: "e00002", Title: "Another strategy", Cause: "whipsaw", About: theRule},
		{ID: "e00003", Title: "Any strategy", Cause: "whipsaw"},
		{ID: "e00004", Title: "This one", Cause: "whipsaw", About: theScript, Verdict: "kept", ConcludedAt: "2026-11-06T18:00:00Z",
			Candidate: "20261112-080000-bbbbbb"},
	}
	page := theCause(t, s, theScript, "whipsaw")
	tried := listedIn(page, "experiments")
	if len(tried) != 2 || tried[0].Get("id") != "e00004" || said(tried[0].Get("noted_since")) != `{"with": 1, "of": 1}` || tried[1].Get("noted_since") != nil ||
		tried[0].Get("candidate") != "20261112-080000-bbbbbb" || tried[1].Get("candidate") != nil {
		t.Errorf("%s", said(tried))
	}
	// A test starts from the newest run of the strategy, never from one on made-up turbos.
	if base := page.Get("base"); base != "20261112-080000-bbbbbb" {
		t.Errorf("from %v", base)
	}
	sessions := listedIn(page, "sessions")
	if len(sessions) != 1 || sessions[0].Get("version") != 2 || sessions[0].Get("run") != "20261112-080000-bbbbbb" ||
		len(listedIn(sessions[0], "notes")) != 1 || len(listedIn(page, "calendar")) != 5 {
		t.Errorf("%s", said(sessions))
	}
	// The first version of a script changed nothing.
	if changes := listedIn(page, "changes"); len(changes) != 1 || changes[0].Get("version") != 2 {
		t.Errorf("%s", said(changes))
	}
	// Read from a run of version 1, the session after version 2 was saved says nothing of it.
	w = scripted()
	w.items = []any{setup(otherSetup, 1, "recorded", [3]string{"20261112-080000-bbbbbb", "2026-11-02", "2026-11-09"})}
	s = w.service(t)
	write(t, s, "2026-11-09", daynotes.Note{Operator: true, Causes: []string{"whipsaw"}, About: theScript})
	since = rowOf(t, theCauses(t, s, theScript), "whipsaw").In("since")
	if said(since.Get("after")) != `{"with": 0, "of": 0}` || since.Get("older") != 1 {
		t.Errorf("%s", said(since))
	}
}

// Every run here bought up: its losing trades are against the trend of the sessions typed as going down, and of no other.
func TestALossAgainstTheWayTheSessionWent(t *testing.T) {
	w := scripted()
	overview, err := w.service(t).Overview(t.Context(), marketdays.Asked{})
	if err != nil {
		t.Fatal(err)
	}
	lost := []any{}
	var days []string
	down, trends := 0, 0
	for _, session := range listedIn(overview, "sessions") {
		if shape := session.Text("shape"); strings.HasPrefix(shape, "trend_") {
			trends++
			if shape == "trend_down" {
				down++
			}
			days = append(days, session.Text("day"))
			lost = append(lost, session.Get("day"), -1.0)
		}
	}
	if down == 0 || down == trends {
		t.Fatalf("%d trends of which %d down: the made-up index does not tell them apart", trends, down)
	}
	w.runs = pyjson.Obj("20261110-080000-aaaaaa", traded(lost...))
	w.items = []any{setup(aSetup, 1, "recorded", [3]string{"20261110-080000-aaaaaa", days[0], days[len(days)-1]})}
	if of := rowOf(t, theCauses(t, w.service(t), theSetup), "against_trend").In("measured"); of.Get("with") != down || of.Get("of") != trends {
		t.Errorf("%d down of %d trends: %s", down, trends, said(of))
	}
}

// A lock-box day is neither noted nor counted, and only their number is said.
func TestTheLockBoxIsNeverCounted(t *testing.T) {
	w := scripted()
	s := w.service(t)
	write(t, s, "2026-11-04", daynotes.Note{Operator: true, Causes: []string{"whipsaw"}, About: theSetup})
	w.box = &experiments.LockBox{From: day(t, "2026-11-04")}
	found := theCauses(t, s, theSetup)
	if found.Get("lockbox") != 3 || found.In("coverage").Get("sessions") != 1 || rowOf(t, found, "whipsaw").Get("sessions") != 0 ||
		len(found.List("noted_without_result")) != 0 {
		t.Errorf("%s", said(found))
	}
	_, err := s.AddNote(t.Context(), marketdays.NoteAsked{Note: daynotes.Note{
		Operator: true, Day: day(t, "2026-11-05"), Causes: []string{"gap"}, Text: "made up", About: theSetup,
	}})
	if !refuse.Is(err, refuse.NotPossible) {
		t.Errorf("the operator's note of a day of the lock box: %v", err)
	}
}

func TestANoteNamesAStrategyThatExists(t *testing.T) {
	s := scripted().service(t)
	for _, c := range []struct{ about, said string }{
		{"rule:0000000000ff", "No signal rule 0000000000ff"}, {"script:0000000000ff", "No script 0000000000ff"},
		{"configuration:0000000000ff", "No backtest configuration 0000000000ff"},
	} {
		_, err := s.AddNote(t.Context(), marketdays.NoteAsked{Note: daynotes.Note{
			Operator: true, Day: day(t, "2026-11-05"), Causes: []string{"gap"}, Text: "made up", About: c.about,
		}})
		if !refuse.Is(err, refuse.NotFound) || err.Error() != c.said {
			t.Errorf("%s: %v", c.about, err)
		}
	}
	noted, err := s.Noted()
	if err != nil || noted.Len() != 0 {
		t.Errorf("%v, %v", noted, err)
	}
	first := write(t, s, "2026-11-05", daynotes.Note{Operator: true, Causes: []string{"gap"}, About: theSetup})
	write(t, s, "2026-11-05", daynotes.Note{Operator: true, Causes: []string{"streak"}, Answers: first})
	write(t, s, "2026-11-05", daynotes.Note{Causes: []string{"streak", "worked"}})
	if noted, _ = s.Noted(); said(noted) != `{"2026-11-05": {"notes": 2, "causes": ["streak", "worked"]}}` {
		t.Errorf("%s", said(noted))
	}
	if found := theCauses(t, s, theSetup); rowOf(t, found, "gap").Get("sessions") != 0 || rowOf(t, found, "streak").Get("sessions") != 1 {
		t.Error("an answered note still counts")
	}
}

// ruled is a rule live from the 4th in the evening, its days on paper before and after, and what it was linked with.
func ruled(t *testing.T) *world {
	t.Helper()
	w := scripted()
	w.rule = pyjson.Obj("id", aRule, "name", "Cross", "mode", "live", "mode_changed_at", "2026-11-04T22:00:00Z", "indice", "us100")
	on := func(date, run, state string) any {
		return pyjson.Obj("day", date, "run_id", pyjson.TextOrNull(run), "state", state)
	}
	for _, date := range []string{"2026-11-03", "2026-11-05", "2026-11-09"} {
		w.runs.Set("20261115-080000-"+date[8:]+"0000", traded(date, -7.0))
	}
	w.paper = pyjson.Obj(aRule, []any{on("2026-11-03", "20261115-080000-030000", "done"), on("2026-11-04", "", "no_entry"),
		on("2026-11-05", "20261115-080000-050000", "done"), on("2026-11-09", "20261115-080000-090000", "done")})
	position := func(id, opened, action, reason, status string, percent any) *pyjson.Object {
		return pyjson.Obj("position_id", id, "action", action, "position_status", status, "execution_time_open", opened,
			"execution_time_close", opened, "position_total_performance_percent", percent, "position_close_reason", reason)
	}
	w.positions = func(_ context.Context, rules []string, from, to time.Time) ([]*pyjson.Object, error) {
		if !slices.Equal(rules, []string{aRule}) || from.Before(at(t, "2026-11-04T22:00:00Z")) || to.After(at(t, "2026-11-20T21:00:00Z")) {
			t.Errorf("the positions of %v from %v to %v", rules, from, to)
		}
		return []*pyjson.Object{
			position("1", "2026-11-05T15:00:00Z", "short", "SaxoAPI", "Closed", -10.0),
			position("2", "2026-11-05T16:00:00Z", "short", "Take-profit", "Closed", 2.0),
			position("3", "2026-11-10T15:00:00Z", "long", "", "Open", nil),
		}, nil
	}
	return w
}

func TestARulesSessionsAreReadAsTheyHappened(t *testing.T) {
	w := ruled(t)
	w.changes = []causes.Change{{At: pytime.Timestamp(at(t, "2026-11-04T22:00:00Z")), Kind: causes.WentLive, Said: &pyjson.Object{}, Aside: true}}
	s := w.service(t)
	for _, date := range []string{"2026-11-03", "2026-11-05"} {
		write(t, s, date, daynotes.Note{Operator: true, Causes: []string{"streak"}, About: theRule})
	}
	found := theCauses(t, s, "") // the live rule, when none is asked
	if found.In("strategy").Get("strategy") != theRule || found.In("linked").Get("strategy") != theSetup || found.Get("unread") != false {
		t.Errorf("%s", said(found.Get("strategy")))
	}
	page := theCause(t, s, theRule, "streak")
	got := map[any]string{}
	for _, one := range listedIn(page, "sessions") {
		got[one.Get("day")] = said(pyjson.Obj("percent", one.Get("percent"), "trades", one.Get("trades"), "source", one.Get("source"), "linked", one.Get("linked")))
	}
	// 0.9 × 1.02 is what the account traded on the 5th; its day on paper made another result, which is not read.
	for date, want := range map[string]string{
		"2026-11-03": `{"percent": -7.0, "trades": 1, "source": "paper", "linked": null}`,
		"2026-11-05": `{"percent": -8.2, "trades": 2, "source": "real", "linked": {"percent": 3.0, "trades": 1, "run": "20261110-080000-aaaaaa"}}`,
	} {
		if got[date] != want {
			t.Errorf("%s is %s, not %s", date, got[date], want)
		}
	}
	days := map[any]any{}
	for _, one := range listedIn(page, "calendar") {
		days[one.Get("day")] = one.Get("trades")
	}
	// Live and without a trade: nothing traded, whatever paper made of it. The 10th holds a position that is not over.
	if days["2026-11-09"] != 0 || days["2026-11-04"] != 0 || days["2026-11-10"] != nil || days["2026-11-20"] != 0 {
		t.Errorf("%v", days)
	}
	if row := rowOf(t, found, "streak"); row.Get("since") != nil {
		t.Error("going live counts as a correction")
	}
	// Closed at Saxo is a knock-out, or somebody's hand; the signals of a real day are those of its day on paper.
	if of := rowOf(t, found, "knock_out").In("measured"); of.Get("with") != 1 {
		t.Errorf("%s", said(of))
	}
	if of := rowOf(t, found, "no_signal").In("measured"); of.Get("with") != 1 || of.Get("of") != 4 {
		t.Errorf("%s", said(of))
	}
}

func TestARuleOutOfLiveGoesOnOnPaper(t *testing.T) {
	w := ruled(t)
	w.rule.Set("mode", "shadow").Set("mode_changed_at", "2026-11-06T22:00:00Z")
	switched := func(moment, kind string) causes.Change {
		return causes.Change{At: pytime.Timestamp(at(t, moment)), Kind: kind, Said: &pyjson.Object{}, Aside: true}
	}
	w.changes = []causes.Change{switched("2026-11-04T22:00:00Z", causes.WentLive), switched("2026-11-06T22:00:00Z", causes.LeftLive)}
	found := map[any]any{}
	for _, one := range listedIn(theCause(t, w.service(t), theRule, "worked"), "calendar") {
		found[one.Get("day")] = one.Get("percent")
	}
	want := map[any]any{"2026-11-03": -7.0, "2026-11-04": 0.0, "2026-11-05": -8.2, "2026-11-06": 0.0, "2026-11-09": -7.0}
	for date, percent := range want {
		if found[date] != percent {
			t.Errorf("%s made %v, not %v", date, found[date], percent)
		}
	}
	if len(found) != len(want) {
		t.Errorf("%v", found)
	}
}

// While the database is down nothing stands for what the account traded: the day on paper made another result.
func TestRealTradesThatCannotBeReadAreSaid(t *testing.T) {
	db, err := postgres.Open("postgresql://nobody@127.0.0.1:1/nothing", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, down := db.RiskState(t.Context())
	w := ruled(t)
	w.positions = func(context.Context, []string, time.Time, time.Time) ([]*pyjson.Object, error) { return nil, down }
	found := theCauses(t, w.service(t), theRule)
	if found.Get("unread") != true || found.In("coverage").Get("sessions") != 2 {
		t.Errorf("%s", said(found))
	}
}

func TestWhatIsAskedOfTheCausesIsChecked(t *testing.T) {
	s := scripted().service(t)
	later, earlier := day(t, "2026-11-05"), day(t, "2026-11-04")
	for _, c := range []struct {
		q    marketdays.CausesAsked
		kind refuse.Kind
	}{
		{marketdays.CausesAsked{Strategy: "somebody"}, refuse.Invalid}, {marketdays.CausesAsked{Strategy: theRule}, refuse.NotFound},
		{marketdays.CausesAsked{First: &later, Last: &earlier}, refuse.Invalid},
	} {
		if _, err := s.Causes(t.Context(), c.q); !refuse.Is(err, c.kind) {
			t.Errorf("%+v: %v", c.q, err)
		}
	}
	if _, err := s.Cause(t.Context(), marketdays.CausesAsked{}, "luck"); !refuse.Is(err, refuse.Invalid) {
		t.Errorf("a cause that is none: %v", err)
	}
	found, err := s.Causes(t.Context(), marketdays.CausesAsked{First: &later})
	if err != nil || found.In("strategy").Get("strategy") != theSetup || found.In("coverage").Get("sessions") != 2 {
		t.Errorf("%v, %v", said(found), err)
	}
	empty := &world{runs: &pyjson.Object{}, paper: &pyjson.Object{}}
	if found = theCauses(t, empty.service(t), ""); found.Get("strategy") != nil || len(listedIn(found, "rows")) != len(daynotes.Causes) {
		t.Errorf("%s", said(found))
	}
}
