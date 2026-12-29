package tools

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

// causesOfARule are a rule's causes as the Market days give them, a cause noted on that many sessions.
type causesOfARule struct {
	MarketDays
	sessions int
	asked    *marketdays.CausesAsked
	noted    *marketdays.NoteAsked
}

const aRule = "rule:00000000000a"

func (c causesOfARule) head() *pyjson.Object {
	without := []any{}
	for i := range 45 {
		without = append(without, fmt.Sprintf("without %d", i))
	}
	return pyjson.Obj("strategy", pyjson.Obj("strategy", aRule, "kind", "rule", "name", "Cross", "mode", "live"), "linked", nil,
		"asset", "capital/US100", "period", pyjson.Obj("from", nil, "to", nil), "first", "2026-01-05", "last", "2026-03-05",
		"coverage", pyjson.Obj("sessions", 60, "noted", 40, "losing", 50, "losing_noted", 5, "losing_without", without),
		"lockbox", 3, "unread", false, "noted_without_result", []any{}, "unnamed", pyjson.Obj("notes", 39, "days", []any{"2026-01-06"}))
}

func (c causesOfARule) row() *pyjson.Object {
	return pyjson.Obj("cause", "whipsaw", "sessions", c.sessions, "noted", 40, "weeks", 5, "losing", 6, "losing_noted", 30,
		"percent", -21.123456789, "worst", -9.5, "recurring", true, "since", nil, "measured", nil)
}

func (c causesOfARule) Causes(_ context.Context, q marketdays.CausesAsked) (*pyjson.Object, error) {
	*c.asked = q
	return c.head().Set("strategies", []*pyjson.Object{pyjson.Obj("strategy", aRule, "name", "Cross")}).Set("rows", []*pyjson.Object{
		c.row(),
		pyjson.Obj("cause", "streak", "sessions", 0, "noted", 40, "measured", pyjson.Obj("with", 9, "of", 60, "both", 0, "unknown", 0, "said", "Three")),
		pyjson.Obj("cause", "spread", "sessions", 0, "noted", 40, "measured", pyjson.Obj("with", 0, "of", 60)),
		pyjson.Obj("cause", "other", "sessions", 0, "noted", 40, "measured", nil),
	}), nil
}

func (c causesOfARule) Cause(_ context.Context, q marketdays.CausesAsked, cause string) (*pyjson.Object, error) {
	*c.asked = q
	sessions, changes := []*pyjson.Object{}, []*pyjson.Object{}
	for i := range c.sessions {
		sessions = append(sessions, pyjson.Obj("day", fmt.Sprintf("day %d", i), "percent", -1.5, "trades", 3, "noted", true, "linked", nil,
			"notes", []*pyjson.Object{pyjson.Obj("id", "n0000000a", "by", "operator", "causes", []any{cause}, "text", strings.Repeat("é", 1500), "runs", []any{})}))
		changes = append(changes, pyjson.Obj("at", fmt.Sprintf("change %d", i)))
	}
	return c.head().Set("cause", cause).Set("row", c.row()).Set("sessions", sessions).Set("calendar", []any{"not listed"}).
		Set("changes", changes).Set("kinds", pyjson.Obj("shape", pyjson.Obj("range", pyjson.Obj("with", 2, "of", 9), "mixed", pyjson.Obj("with", 0, "of", 0)))).
		Set("tests", []any{}).Set("experiments", []any{}), nil
}

func (c causesOfARule) StrategyName(_ context.Context, asked string) (string, error) {
	if asked != aRule {
		return "", refuse.NotFoundf("No signal rule")
	}
	return "Cross", nil
}

func (c causesOfARule) AddNote(_ context.Context, q marketdays.NoteAsked) (*pyjson.Object, error) {
	*c.noted = q
	return pyjson.Obj("id", "n0000000b", "day", q.Day.String(), "about", q.About, "answers", q.Answers), nil
}

func causing(t *testing.T, sessions int) (*bench, causesOfARule) {
	t.Helper()
	b := newBench(t)
	of := causesOfARule{sessions: sessions, asked: &marketdays.CausesAsked{}, noted: &marketdays.NoteAsked{}}
	b.research.MarketDays = of
	return b, of
}

func TestTheCausesOfAStrategyForClaude(t *testing.T) {
	b, of := causing(t, 7)
	found := b.answer("day_map", pyjson.Obj("part", "causes", "about", aRule, "start_day", "2026-01-05"))
	if of.asked.Strategy != aRule || of.asked.First == nil || of.asked.First.String() != "2026-01-05" || of.asked.Last != nil {
		t.Errorf("%+v", of.asked)
	}
	rows := found.Objects("rows")
	if len(rows) != 2 || rows[0].Get("cause") != "whipsaw" || rows[1].Get("cause") != "streak" {
		t.Fatalf("what is neither noted nor measured is listed: %v", rows)
	}
	// The counts keep what they are out of, and a figure is cut to what a tool gives.
	for key, want := range map[string]string{"sessions": "7", "noted": "40", "percent": "-21.1235"} {
		if got := fmt.Sprint(rows[0].Get(key)); got != want {
			t.Errorf("%s is %s, not %s", key, got, want)
		}
	}
	if of := rows[1].In("measured"); fmt.Sprint(of.Get("with"), of.Get("of"), of.Get("both")) != "9 60 0" {
		t.Errorf("%v", of)
	}
	if n := len(found.In("coverage").List("losing_without")); n != causesListed {
		t.Errorf("%d days without a note", n)
	}
	if found.Has("real_trades_unread") || fmt.Sprint(found.Get("lockbox_sessions"), found.Get("notes_naming_no_strategy")) != "3 39" {
		t.Errorf("%v", found)
	}
}

func TestACauseHoldsInWhatAToolAnswers(t *testing.T) {
	b, _ := causing(t, 60)
	found := b.answer("day_map", pyjson.Obj("part", "causes", "about", aRule, "cause", "whipsaw"))
	sessions := found.Objects("sessions")
	left, _ := pyjson.Whole(found.Get("sessions_left_out"))
	if len(sessions) == 0 || len(sessions) >= 60 || int(left) != 60-len(sessions) || sessions[0].Get("day") != "day 0" {
		t.Errorf("%d sessions, %d left out", len(sessions), left)
	}
	if long := utf8.RuneCount(pyjson.MustMarshal(found, pyjson.Style{Unicode: true})); long > 32_000 {
		t.Errorf("%d characters", long)
	}
	// The newest changes, which come last, and the kinds of session that somebody noted one of.
	changes := found.Objects("changes")
	if len(changes) != causesListed || changes[causesListed-1].Get("at") != "change 59" || fmt.Sprint(found.Get("changes_before")) != "40" {
		t.Errorf("%v", changes)
	}
	if kinds := found.In("kinds").In("shape"); !kinds.Has("range") || kinds.Has("mixed") {
		t.Errorf("%v", kinds)
	}
	if found.Has("calendar") {
		t.Error("the page's calendar is given")
	}
}

func TestANoteAndAnExperimentNameTheirStrategy(t *testing.T) {
	b, of := causing(t, 1)
	b.call("day_map_note", pyjson.Obj("day", "2026-01-05", "causes", []any{"whipsaw"}, "text", "seen", "about", aRule, "answers", "n0000000a"))
	if of.noted.About != aRule || of.noted.Answers != "n0000000a" || of.noted.Operator || of.noted.By == "operator" {
		t.Errorf("%+v", of.noted)
	}
	folder := t.TempDir()
	b.research.Journal = experiments.Open(filepath.Join(folder, "experiments.jsonl"), filepath.Join(folder, "lockbox.json"), nil)
	idea := func(more ...any) *pyjson.Object {
		return pyjson.Obj(append([]any{"title", "Slower bars", "hypothesis", "They whipsaw less", "family", "bar sizes"}, more...)...)
	}
	opened := b.answer("exp_new", idea("cause", "whipsaw", "about", aRule))
	kept := b.answer("exp_get", pyjson.Obj("experiment_id", opened.Get("id")))
	if kept.Get("cause") != "whipsaw" || kept.Get("about") != aRule {
		t.Errorf("%v", kept)
	}
	b.refuses("cause is one of", "exp_new", idea("cause", "luck"))
	b.refuses("No signal rule", "exp_new", idea("cause", "whipsaw", "about", "rule:00000000000b"))
	b.refuses("name the cause too", "exp_new", idea("about", aRule))
}
