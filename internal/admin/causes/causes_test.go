package causes

import (
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Every session here is made up: one a weekday from Monday 5 January 2026.
var firstDay = pytime.NewDate(2026, time.January, 5)

func opens(day pytime.Date) float64 { return pytime.Timestamp(day.At(7, 0, 0, time.UTC)) }

// made are sessions of consecutive weekdays that made these results.
func made(results ...float64) []Session {
	var found []Session
	for day := firstDay; len(found) < len(results); day = day.Add(1) {
		if day.Weekend() {
			continue
		}
		found = append(found, Session{Day: day, Opens: opens(day), Percent: results[len(found)], Trades: 1, Shape: "range", Size: "normal"})
	}
	return found
}

func note(sessions []Session, cause string, places ...int) {
	for _, i := range places {
		sessions[i].Notes = append(sessions[i].Notes, pyjson.Obj("causes", []any{cause}))
	}
}

func rowOf(t *testing.T, sessions []Session, cause string, changes ...Change) *Row {
	t.Helper()
	rows := Rows(sessions, changes)
	if len(rows) != len(daynotes.Causes) {
		t.Fatalf("%d rows for %d causes", len(rows), len(daynotes.Causes))
	}
	return rows[slices.IndexFunc(rows, func(r *Row) bool { return r.Cause == cause })]
}

func TestARowSaysWhatItsSessionsMadeAndOutOfHowMany(t *testing.T) {
	sessions := made(-10, 5, -20, 0, 3, -1)
	note(sessions, "whipsaw", 0, 2, 4)
	note(sessions, "gap", 2)    // a session with two causes is in the row of each
	note(sessions, "worked", 1) // looked at, without the cause
	row := rowOf(t, sessions, "whipsaw")
	// 0.9 × 0.8 × 1.03 = 0.7416
	if row.Sessions != (Counted{3, 4}) || row.Percent != -25.84 || row.Worst != -20 || row.WorstDay != "2026-01-07" {
		t.Errorf("%+v", row)
	}
	// Of the three losing sessions two were noted, both with it: the third is nobody's.
	if row.Losing != (Counted{2, 2}) || row.First != "2026-01-05" || row.Last != "2026-01-09" {
		t.Errorf("%+v", row)
	}
	if gap := rowOf(t, sessions, "gap"); gap.Sessions != (Counted{1, 4}) || gap.Percent != -20 {
		t.Errorf("%+v", gap)
	}
	if rows := Rows(sessions, nil); rows[0].Cause != "whipsaw" {
		t.Errorf("%s is first", rows[0].Cause)
	}
	never := rowOf(t, sessions, "spread").Object()
	if never.Get("percent") != nil || never.Get("first") != nil || never.Get("sessions") != 0 {
		t.Errorf("a cause never noted says %v", never)
	}
}

func TestCoverageSaysWhatNobodyLookedAt(t *testing.T) {
	sessions := made(-10, 5, -20, 0.05, -0.05, -1)
	sessions[3].Trades = 0
	note(sessions, "other", 0, 1)
	found := Cover(sessions)
	want := Coverage{Sessions: 6, Noted: 2, Losing: 3, LosingNoted: 1, Winning: 1, WonNoted: 1, Flat: 2, Untraded: 1}
	if !slices.Equal(found.Without, []string{"2026-01-12", "2026-01-07"}) {
		t.Errorf("without a note: %v", found.Without)
	}
	if found.Without = nil; found.Object().Get("losing") != want.Losing || !same(found, want) {
		t.Errorf("%+v", found)
	}
}

func same(a, b Coverage) bool {
	a.Without, b.Without = nil, nil
	return pyjson.Equal(a.Object(), b.Object())
}

// Four sessions in three weeks recur; four in two weeks, or three in three, do not, nor what names no failure.
func TestACauseRecursOverSeveralWeeks(t *testing.T) {
	for _, c := range []struct {
		cause  string
		places []int
		want   bool
	}{
		{"whipsaw", []int{0, 1, 6, 11}, true},
		{"whipsaw", []int{0, 1, 6, 7}, false},
		{"whipsaw", []int{0, 6, 11}, false},
		{"worked", []int{0, 1, 6, 11}, false},
		{"other", []int{0, 1, 6, 11}, false},
	} {
		sessions := made(make([]float64, 15)...)
		note(sessions, c.cause, c.places...)
		if row := rowOf(t, sessions, c.cause); row.Recurring != c.want {
			t.Errorf("%s on %v: recurring is %v (%d weeks)", c.cause, c.places, row.Recurring, row.Weeks)
		}
	}
}

func TestWhatCameSinceTheLastChange(t *testing.T) {
	at := func(sessions []Session, i int) Change {
		return Change{At: sessions[i].Opens, Kind: "script", Said: pyjson.Obj("version", 2)}
	}
	for _, c := range []struct {
		name          string
		from          int
		since         []int // the sessions noted with the cause after the change
		before, after Counted
		verdict       string
	}{
		{"four sessions noted since", 16, nil, Counted{4, 16}, Counted{0, 4}, TooEarly},
		{"five, none with it", 15, nil, Counted{4, 15}, Counted{0, 5}, NotSeen},
		{"five, one with it", 15, []int{17}, Counted{4, 15}, Counted{1, 5}, NotSeen},
		{"five, two with it", 15, []int{17, 19}, Counted{4, 15}, Counted{2, 5}, Still},
	} {
		sessions := made(make([]float64, 20)...)
		note(sessions, "whipsaw", append([]int{0, 1, 6, 11}, c.since...)...)
		for i := range sessions {
			if len(sessions[i].Notes) == 0 {
				note(sessions, "worked", i)
			}
		}
		earlier, later := at(sessions, 3), at(sessions, c.from)
		aside := at(sessions, 19)
		aside.Aside = true
		found := rowOf(t, sessions, "whipsaw", earlier, later, aside).Since
		if found.Before != c.before || found.After != c.after || found.Verdict != c.verdict || found.Change.At != later.At {
			t.Errorf("%s: %+v", c.name, found)
		}
		if line := Line(sessions, "whipsaw", []Change{earlier, later, aside}); len(line) != 3 ||
			line[1].Get("verdict") != c.verdict || line[2].Get("correction") != false || line[0].Get("version") != 2 {
			t.Errorf("%s: %v", c.name, line)
		}
		if after := After(sessions, "whipsaw", later.At); after != c.after {
			t.Errorf("%s: %+v after it", c.name, after)
		}
	}
	// A change made while a session was open came after it: that one was opened without it.
	sessions := made(make([]float64, 2)...)
	note(sessions, "gap", 0, 1)
	if found := rowOf(t, sessions, "gap", Change{At: sessions[0].Opens + 1}).Since; found.Before.Of != 1 || found.After.Of != 1 {
		t.Errorf("%+v", found)
	}
	if rowOf(t, sessions, "gap").Since != nil {
		t.Error("something came since no change at all")
	}
	// A new version of the script says nothing of the sessions that the version before it went on trading.
	sessions = made(make([]float64, 12)...)
	for i := range sessions {
		note(sessions, "whipsaw", i)
		sessions[i].Version = 1
	}
	saved := Change{At: sessions[5].Opens, Version: 2}
	if found := rowOf(t, sessions, "whipsaw", saved).Since; found.Before != (Counted{5, 5}) || found.After.Of != 0 || found.Older != 7 || found.Verdict != TooEarly {
		t.Errorf("%+v", found)
	}
	for i := range sessions[6:] {
		sessions[6+i].Version = 2 + i%2
	}
	if found := rowOf(t, sessions, "whipsaw", saved).Since; found.After != (Counted{6, 6}) || found.Older != 1 || found.Verdict != Still {
		t.Errorf("%+v", found)
	}
}

func TestWhichNotesCountForAStrategy(t *testing.T) {
	written := func(id string, more ...any) *pyjson.Object {
		return pyjson.Obj(append([]any{"id", id, "day", "2026-01-05", "causes", []any{"gap"}}, more...)...)
	}
	of := map[string]string{"run-a": "a", "run-a2": "a", "run-b": "b"}
	notes := []*pyjson.Object{
		written("named", "about", "rule:r"),
		written("answered", "about", "rule:r"),
		written("answer", "about", "rule:r", "answers", "answered"),
		written("one configuration", "runs", []any{"run-a", "run-a2"}),
		written("two configurations", "runs", []any{"run-a", "run-b"}),
		written("a run that is gone", "runs", []any{"run-a", "run-gone"}),
		written("silent"),
		written("replaced", "runs", []any{"run-b"}),
		written("replaces it", "answers", "replaced"),
	}
	for strategy, want := range map[string][]string{
		"rule:r": {"named", "answer"}, "configuration:a": {"one configuration"}, "configuration:b": {"replaces it"}, "script:s": nil,
	} {
		byDay, unnamed := Counting(notes, strategy, func(run string) string { return of[run] })
		if got := ids(byDay["2026-01-05"]); !slices.Equal(got, want) {
			t.Errorf("%s counts %q, not %q", strategy, got, want)
		}
		if got := ids(unnamed); !slices.Equal(got, []string{"two configurations", "a run that is gone", "silent"}) {
			t.Errorf("%s: %q name none", strategy, got)
		}
	}
}

func ids(notes []*pyjson.Object) []string {
	var found []string
	for _, note := range notes {
		found = append(found, note.Text("id"))
	}
	return found
}

func TestWhatMeasuresACause(t *testing.T) {
	limit := -20.0
	facts := func(change func(*Session)) *Session {
		sessions := made(-3)
		sessions[0].Facts = Facts{LossLimit: &limit, KnockedOut: new(0), SoldBeforeRelease: new(0), Spreads: []float64{1}, Entries: new(2), Unquoted: new(0)}
		sessions[0].Trades, sessions[0].Gap = 2, "flat"
		change(&sessions[0])
		return &sessions[0]
	}
	u := usual{trades: 2, spread: 0.5}
	for _, c := range []struct {
		cause      string
		meets, not func(*Session)
	}{
		{"streak", func(s *Session) { s.Facts.LosingStreak = 3 }, func(s *Session) { s.Facts.LosingStreak = 2 }},
		{"deep_drawdown", func(s *Session) { s.Facts.Drawdown = -10 }, func(s *Session) { s.Facts.Drawdown = -9.99 }},
		{"one_trade", func(s *Session) { s.Facts.OneTrade = true }, func(*Session) {}},
		{"knock_out", func(s *Session) { s.Facts.KnockedOut = new(1) }, func(*Session) {}},
		{"release", func(s *Session) { s.Release = true }, func(*Session) {}},
		{"spread", func(s *Session) { s.Facts.Spreads = []float64{0.4, 1.01} }, func(*Session) {}},
		{"overtrading", func(s *Session) { s.Trades = 5 }, func(s *Session) { s.Trades = 4 }},
		{"unpriced", func(s *Session) { s.Facts.Unquoted = new(1) }, func(*Session) {}},
		{"no_signal", func(s *Session) { s.Facts.Entries = new(0) }, func(*Session) {}},
		{"gap", func(s *Session) { s.Gap = "gap_down" }, func(*Session) {}},
		{"against_trend", func(s *Session) { s.Facts.AgainstTrend = new(1) }, func(s *Session) { s.Facts.AgainstTrend = new(0) }},
		{"worked", func(s *Session) { s.Percent = 0.06 }, func(s *Session) { s.Percent = 0.05 }},
	} {
		if met, known := measures[c.cause].of(facts(c.meets), u); !met || !known {
			t.Errorf("%s is not met (%v, %v)", c.cause, met, known)
		}
		if met, known := measures[c.cause].of(facts(c.not), u); met || !known {
			t.Errorf("%s is met (%v, %v)", c.cause, met, known)
		}
	}
	// What nothing says is not known: no session is counted as if it had none.
	for _, cause := range []string{"deep_drawdown", "knock_out", "spread", "unpriced", "no_signal", "gap", "against_trend"} {
		if _, known := measures[cause].of(&Session{}, u); known {
			t.Errorf("%s is known of a session that says nothing", cause)
		}
	}
	// Twice few trades is not many.
	if met, _ := measures["overtrading"].of(&Session{Trades: 3}, usual{trades: 1}); met {
		t.Error("three trades are too many")
	}
	if len(measures) != 12 {
		t.Errorf("%d causes are measured", len(measures))
	}
	for cause := range measures {
		if !slices.Contains(daynotes.Causes, cause) {
			t.Errorf("%s is no cause", cause)
		}
	}
}

func TestAMeasureCountsEverySessionNotedOrNot(t *testing.T) {
	sessions := made(-1, -1, 2, 2)
	for i, n := range []int{3, 0, 4, 0} {
		sessions[i].Facts.LosingStreak = n
		sessions[i].Facts.SoldBeforeRelease = new(i)
	}
	sessions[1].Facts.KnockedOut = new(1)
	note(sessions, "streak", 0, 1)
	found := rowOf(t, sessions, "streak").Measured
	if found.Met != (Counted{2, 4}) || found.Both != 1 || found.Unknown != 0 || found.SoldBefore != nil {
		t.Errorf("%+v", found)
	}
	if found := rowOf(t, sessions, "knock_out").Measured; found.Met != (Counted{1, 1}) || found.Unknown != 3 {
		t.Errorf("%+v", found)
	}
	if found := rowOf(t, sessions, "release").Measured; *found.SoldBefore != 3 {
		t.Errorf("%d sold before a release", *found.SoldBefore)
	}
	if rowOf(t, sessions, "stop_tight").Measured != nil {
		t.Error("a judgement is measured")
	}
	for cause, want := range map[string][]any{
		"streak": {true, false, true, false}, "knock_out": {nil, true, nil, nil}, "other": {nil, nil, nil, nil},
	} {
		if got := Met(cause, sessions); !slices.Equal(got, want) {
			t.Errorf("%s is met by %v, not %v", cause, got, want)
		}
	}
}

func TestTheTestsThatFitAreOfCausesThatExist(t *testing.T) {
	for cause := range fitting {
		if !slices.Contains(daynotes.Causes, cause) {
			t.Errorf("%s is no cause", cause)
		}
	}
	for _, cause := range daynotes.Causes {
		if says := len(Fitting(cause)) == 0; says != slices.Contains(neverRecurring, cause) {
			t.Errorf("%s has %d tests", cause, len(Fitting(cause)))
		}
	}
}

func TestKindsAreCountsOutOfTheNotedSessions(t *testing.T) {
	sessions := made(0, 0, 0, 0)
	sessions[0].Shape, sessions[3].Shape, sessions[1].Size = "trend_up", "trend_up", "quiet"
	note(sessions, "whipsaw", 0, 1)
	note(sessions, "worked", 2)
	found := Kinds(sessions, "whipsaw", []string{"trend_up", "range"}, []string{"quiet", "normal"})
	want := pyjson.Obj("shape", pyjson.Obj("trend_up", Counted{1, 1}.Object(), "range", Counted{1, 2}.Object()),
		"size", pyjson.Obj("quiet", Counted{1, 1}.Object(), "normal", Counted{1, 2}.Object()))
	if !pyjson.Equal(found, want) {
		t.Errorf("%s", pyjson.MustMarshal(found, pyjson.Style{}))
	}
}
