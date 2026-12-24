package enginemonitor

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

const liveRuleID, shadowRuleID = "0123456789ab", "ba9876543210"

func timeRule(name, mode, timeframe string) *pyjson.Object {
	return pyjson.Obj("name", name, "mode", mode, "bars", pyjson.Obj("type", "time", "timeframe", timeframe))
}

func liveWatched(states *pyjson.Object) Watched {
	return Watched{
		Settings: pine.DefaultEngineSettings(), Zone: time.UTC, States: states,
		Rules: pyjson.Obj(liveRuleID, timeRule("Live cross", "live", "1"), shadowRuleID, timeRule("Claude", "shadow", "10S")),
	}
}

func liveRun(rule string, figures ...any) *pyjson.Object {
	row := pyjson.Obj("rule_id", rule, "mode", "live", "runner", "live", "runs", int64(90), "loads", int64(0),
		"append_max_ms", int64(40), "load_max_ms", nil, "ended", int64(0), "age_max_ms", 1500.0)
	for i := 0; i < len(figures); i += 2 {
		row.Set(figures[i].(string), figures[i+1])
	}
	return row
}

// A check fails past half of its limit, never at it.
func TestAChecksLimitItselfStillPasses(t *testing.T) {
	quiet := func() *pyjson.Object {
		return pyjson.Obj("ticks", int64(90), "slow_ticks", int64(0), "feed_lag_max_ms", 11500.0,
			"memory_used_max_mb", 520.0, "memory_limit_mb", 1024.0, "oom_kills", int64(0))
	}
	for _, c := range []struct {
		check, state string
		run          *pyjson.Object
		tick         []any
	}{
		{"age", "pass", liveRun(liveRuleID, "age_max_ms", 30000.0), nil},
		{"age", "fail", liveRun(liveRuleID, "age_max_ms", 30001.0), nil},
		{"runs", "pass", liveRun(liveRuleID, "append_max_ms", int64(15000)), nil},
		{"runs", "fail", liveRun(liveRuleID, "append_max_ms", int64(15001)), nil},
		{"runs", "pass", liveRun(shadowRuleID, "append_max_ms", int64(5000)), nil},
		{"runs", "fail", liveRun(shadowRuleID, "append_max_ms", int64(5001)), nil},
		{"feed", "pass", liveRun(liveRuleID), []any{"feed_lag_max_ms", 45000.0}},
		{"feed", "fail", liveRun(liveRuleID), []any{"feed_lag_max_ms", 45001.0}},
		{"ticks", "pass", liveRun(liveRuleID), []any{"slow_ticks", int64(2)}},
		{"ticks", "fail", liveRun(liveRuleID), []any{"slow_ticks", int64(3)}},
		{"memory", "pass", liveRun(liveRuleID), []any{"memory_used_max_mb", 870.0}},
		{"memory", "fail", liveRun(liveRuleID), []any{"memory_used_max_mb", 871.0}},
	} {
		ticks := quiet()
		for i := 0; i < len(c.tick); i += 2 {
			ticks.Set(c.tick[i].(string), c.tick[i+1])
		}
		checks, err := liveWatched(&pyjson.Object{}).Checks(Recent{Ticks: ticks, Runs: []*pyjson.Object{c.run}})
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range checks {
			if one.Text("id") == c.check && one.Text("state") != c.state {
				t.Errorf("%s: %s, want %s: %s", c.check, one.Text("state"), c.state, one.Text("detail"))
			}
		}
	}
}

// The close of a bar that also raised an entry is not sent by design, and counts among the live signals all the same.
func TestACloseLeftForItsEntryIsNoFailure(t *testing.T) {
	signals := []*pyjson.Object{
		pyjson.Obj("rule_id", liveRuleID, "outcome", "refused", "detail", closeWithEntry, "signals", int64(1)),
		pyjson.Obj("rule_id", liveRuleID, "outcome", "sent", "detail", nil, "signals", int64(2)),
	}
	checks, err := liveWatched(&pyjson.Object{}).Checks(Recent{Ticks: &pyjson.Object{}, Signals: signals})
	if err != nil {
		t.Fatal(err)
	}
	if sent := checks[0]; sent.Text("state") != "pass" || sent.Text("detail") != "3 live signals, none refused." {
		t.Fatal(sent.Text("detail"))
	}
}

// A rule let go to whole runs: a live one fails its check and a shadow one is a note, whichever comes first.
func TestEveryRuleLetGoIsSaid(t *testing.T) {
	whole := func(mode string) *pyjson.Object {
		return pyjson.Obj("mode", mode, "figures", pyjson.Obj(
			"whole_since", "2026-10-22T11:52:51+00:00", "whole", "why", "whole_for", "heap", "runner", mode))
	}
	for _, order := range [][]string{{liveRuleID, shadowRuleID}, {shadowRuleID, liveRuleID}} {
		states := &pyjson.Object{}
		for _, id := range order {
			states.Set(id, whole(map[string]string{liveRuleID: "live", shadowRuleID: "shadow"}[id]))
		}
		w := liveWatched(states)
		recent := Recent{Ticks: &pyjson.Object{}}
		checks, err := w.Checks(recent)
		if err != nil {
			t.Fatal(err)
		}
		if checks[len(checks)-1].Text("state") != "fail" {
			t.Error(order, "the live rule's check did not fail")
		}
		notes, err := w.notes(recent, &pyjson.Object{})
		if err != nil {
			t.Fatal(err)
		}
		if len(notes) != 1 {
			t.Error(order, notes)
		}
	}
}
