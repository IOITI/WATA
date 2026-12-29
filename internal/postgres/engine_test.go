package postgres_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestASignalIsJournaledOnceAndCompleted(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateEngineTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 34_000_000, time.UTC)
	signal := postgres.RaisedSignal{
		RuleID: "0a1b2c3d4e5f", RuleName: "A “rule”", ScriptID: "9f8e7d6c5b4a", ScriptVersion: 3, Asset: "capital/US100", Side: "bid", Bars: "R60", BarTime: at.Add(-time.Minute), BarClosedAt: at,
		AlertKey: "alertcondition:Long", AlertTitle: new("Long"), AlertMessage: "é\n", Action: "long", Index: "us100", Confidence: new(0.5), Mode: "live", RaisedAt: at, Outcome: "sending",
	}
	id, isNew, err := db.JournalSignal(ctx, signal)
	if err != nil || !isNew {
		t.Fatalf("a signal raised: %d, new %t, %v", id, isNew, err)
	}
	again := signal
	again.RaisedAt, again.Outcome = at.Add(time.Hour), "shadow"
	if _, isNew, err := db.JournalSignal(ctx, again); err != nil || isNew {
		t.Errorf("the same alert of the same bar is new: %t, %v", isNew, err)
	}
	for _, change := range []func(*postgres.RaisedSignal){
		func(s *postgres.RaisedSignal) { s.RuleID = "another" },
		func(s *postgres.RaisedSignal) { s.BarTime = at },
		func(s *postgres.RaisedSignal) {
			s.AlertKey, s.AlertTitle, s.Action, s.Confidence, s.Detail = "alert:0", nil, "", nil, "No JSON"
		},
	} {
		other := signal
		change(&other)
		if _, isNew, err := db.JournalSignal(ctx, other); err != nil || !isNew {
			t.Errorf("%+v is not new: %v", other, err)
		}
	}
	if _, _, err := db.JournalSignal(ctx, postgres.RaisedSignal{RuleID: "0123456789abcdef", BarTime: at, BarClosedAt: at, RaisedAt: at}); err == nil {
		t.Error("a rule's id that is too long is kept")
	}
	write(t, rows, "DELETE FROM ta_signal WHERE rule_id = 'another' OR bar_time = $1", at)

	done(t, db.CompleteSignal(ctx, id, postgres.SentSignal{Outcome: "sent", At: at.Add(time.Second), HTTPStatus: new(200), UUID: "one", Detail: new("Sent again: attempt 2")}),
		db.CompleteSignal(ctx, id, postgres.SentSignal{Outcome: "sent", At: at.Add(time.Second), HTTPStatus: new(200), UUID: "one"})) // which leaves what is said of it
	write(t, rows, "ALTER TABLE ta_signal DROP COLUMN id")
	const both = `"side": "bid", "asset": "capital/US100", `
	holds(t, rows, "ta_signal",
		`{"bars": "R60", "mode": "live", `+both+`"action": "long", "detail": "Sent again: attempt 2", "indice": "us100", "outcome": "sent", "rule_id": "0a1b2c3d4e5f", "sent_at": "2026-11-18T14:10:01.034Z", `+
			`"bar_time": "2026-11-18T14:09:00.034Z", "alert_key": "alertcondition:Long", "raised_at": "2026-11-18T14:10:00.034Z", "rule_name": "A “rule”", "script_id": "9f8e7d6c5b4a", "confidence": 0.5, `+
			`"alert_title": "Long", "http_status": 200, "signal_uuid": "one", "alert_message": "é\n", "bar_closed_at": "2026-11-18T14:10:00.034Z", "script_version": 3}`,
		`{"bars": "R60", "mode": "live", `+both+`"detail": "No JSON", "indice": "us100", "outcome": "sending", "rule_id": "0a1b2c3d4e5f", `+
			`"bar_time": "2026-11-18T14:09:00.034Z", "alert_key": "alert:0", "raised_at": "2026-11-18T14:10:00.034Z", "rule_name": "A “rule”", "script_id": "9f8e7d6c5b4a", `+
			`"alert_message": "é\n", "bar_closed_at": "2026-11-18T14:10:00.034Z", "script_version": 3}`)
}

func TestTheEngineSaysWhatItDoes(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateEngineTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)
	done(t, db.WriteEngineState(ctx, postgres.EngineState{UpdatedAt: at, StartedAt: at, Version: "1.4.0", State: "running", Detail: "1 rule(s) on", Figures: pyjson.Obj("ticks", 3)}),
		db.WriteEngineState(ctx, postgres.EngineState{UpdatedAt: at.Add(time.Minute), StartedAt: at.Add(time.Second), State: "stale_feed", Figures: pyjson.Obj("é", nil)}))
	holds(t, rows, "ta_engine_state", `{"id": 1, "state": "stale_feed", "figures": {}, "started_at": "2026-11-18T14:10:01Z", "updated_at": "2026-11-18T14:11:00Z"}`)
	if err := db.WriteEngineState(ctx, postgres.EngineState{UpdatedAt: at, StartedAt: at, State: "running", Figures: pyjson.Obj("ratio", math.NaN())}); err == nil {
		t.Error("a figure that JSON has no number for is kept")
	}

	first := postgres.RuleState{RuleID: "first", UpdatedAt: at, State: "ok", Mode: "live", ScriptVersion: new(2), Bars: new(900), LastBarTime: at, LastAlertAt: at.Add(-time.Hour), Figures: pyjson.Obj("runs", 1)}
	second := postgres.RuleState{RuleID: "second", UpdatedAt: at, State: "error", Detail: "Undeclared “x”", Mode: "shadow"}
	done(t, db.ReplaceRuleStates(ctx, []postgres.RuleState{first, second}))
	const firsts = `{"bars": 900, "mode": "live", "state": "ok", "figures": {"runs": 1}, "rule_id": "first", "updated_at": "2026-11-18T14:10:00Z", "last_alert_at": "2026-11-18T13:10:00Z", ` +
		`"last_bar_time": "2026-11-18T14:10:00Z", "script_version": 2}`
	holds(t, rows, "ta_rule_state", firsts, `{"mode": "shadow", "state": "error", "detail": "Undeclared “x”", "figures": {}, "rule_id": "second", "updated_at": "2026-11-18T14:10:00Z"}`)
	was := first
	first = postgres.RuleState{RuleID: "first", UpdatedAt: at.Add(time.Minute), State: "error", Detail: "Undeclared", Mode: "off"}
	second = was
	second.RuleID = "second"
	done(t, db.ReplaceRuleStates(ctx, []postgres.RuleState{first, second})) // each as the other was
	holds(t, rows, "ta_rule_state", strings.Replace(firsts, "first", "second", 1), `{"mode": "off", "state": "error", "detail": "Undeclared", "figures": {}, "rule_id": "first", "updated_at": "2026-11-18T14:11:00Z"}`)
	done(t, db.ReplaceRuleStates(ctx, []postgres.RuleState{first}))
	holds(t, rows, "ta_rule_state", `{"mode": "off", "state": "error", "detail": "Undeclared", "figures": {}, "rule_id": "first", "updated_at": "2026-11-18T14:11:00Z"}`)
	done(t, db.ReplaceRuleStates(ctx, nil))
	holds(t, rows, "ta_rule_state")
}

func TestWhatTheEngineMeasuredIsKeptForAWhile(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateEngineTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 34_000_000, time.UTC)
	if removed, err := db.PurgeMonitoring(ctx, at); err != nil || removed != 0 {
		t.Errorf("of nothing, %d rows are removed: %v", removed, err)
	}
	tick := postgres.EngineTick{
		At: at, EndedAt: at.Add(time.Second), Took: 1, Read: 2, Wrote: 3, RowsRead: 4, CoveredUntil: at.Truncate(time.Second), RulesOn: 5, Runs: 6, Loads: 7, Failed: 8, Deferred: []string{"x", `"a", b`},
		Skipped: 9, Restarted: true, Error: "TimeoutError", RunnerStarts: new(10), ShadowRunnerStarts: new(11), LiveRSS: new(12.5), LivePeak: new(13.5), ShadowRSS: new(14.5), ShadowPeak: new(15.5),
		EngineRSS: new(16.5), MemoryUsed: new(17.5), MemoryLimit: new(18.5), OOMKills: new(19), Figures: pyjson.Obj("first", true),
	}
	run := postgres.RuleRun{
		RuleID: "0a1b2c3d4e5f", Tick: at, Mode: "live", Runner: "shadow", Kind: "append", StartedAt: at.Add(1e6), EndedAt: at.Add(2e6), DoneAt: at.Add(3e6), Took: 1, PineTS: new(2), BarsGiven: 3, BarsHeld: new(4),
		BarClosedAt: at.Truncate(time.Second), Asks: 5, AsksTook: 6, Alerts: 7, Signals: 8, Outcome: "ok", Detail: `NULL, "x"`, Figures: pyjson.Obj("continued", true),
	}
	same, bare := run, postgres.RuleRun{RuleID: "another", Tick: at, StartedAt: at, EndedAt: at, DoneAt: at, Mode: "shadow", Runner: "shadow", Kind: "load", Outcome: "failed"}
	same.Took = 99
	twice := tick
	twice.Took = 99
	done(t, db.WriteMonitoring(ctx, []postgres.EngineTick{tick, twice}, []postgres.RuleRun{run, bare}), db.WriteMonitoring(ctx, nil, []postgres.RuleRun{same}), db.WriteMonitoring(ctx, nil, nil))
	holds(t, rows, "ta_engine_tick", `{"runs": 6, "error": "TimeoutError", "loads": 7, "failed": 8, "figures": {"first": true}, "read_ms": 2, "skipped": 9, "tick_at": "2026-11-18T14:10:00.034Z", `+
		`"ended_at": "2026-11-18T14:10:01.034Z", "rules_on": 5, "write_ms": 3, "oom_kills": 19, "restarted": true, "rows_read": 4, "live_rss_mb": 12.5, "live_peak_mb": 13.5, "milliseconds": 1, `+
		`"covered_until": "2026-11-18T14:10:00Z", "engine_rss_mb": 16.5, "runner_starts": 10, "shadow_rss_mb": 14.5, "deferred_rules": ["x", "\"a\", b"], "memory_used_mb": 17.5, "shadow_peak_mb": 15.5, `+
		`"memory_limit_mb": 18.5, "shadow_runner_starts": 11}`)
	holds(t, rows, "ta_rule_run",
		`{"asks": 5, "kind": "append", "mode": "live", "alerts": 7, "detail": "NULL, \"x\"", "runner": "shadow", "asks_ms": 6, "done_at": "2026-11-18T14:10:00.037Z", "figures": {"continued": true}, "outcome": "ok", `+
			`"rule_id": "0a1b2c3d4e5f", "signals": 8, "tick_at": "2026-11-18T14:10:00.034Z", "ended_at": "2026-11-18T14:10:00.036Z", "bars_held": 4, "pinets_ms": 2, "bars_given": 3, `+
			`"started_at": "2026-11-18T14:10:00.035Z", "milliseconds": 1, "bar_closed_at": "2026-11-18T14:10:00Z"}`,
		`{"asks": 0, "kind": "load", "mode": "shadow", "alerts": 0, "runner": "shadow", "asks_ms": 0, "done_at": "2026-11-18T14:10:00.034Z", "figures": {}, "outcome": "failed", "rule_id": "another", "signals": 0, `+
			`"tick_at": "2026-11-18T14:10:00.034Z", "ended_at": "2026-11-18T14:10:00.034Z", "bars_given": 0, "started_at": "2026-11-18T14:10:00.034Z", "milliseconds": 0}`)

	// Four more ticks, a day apart. What is measured at the moment itself stays; and a day goes at a time.
	for days := range 4 {
		older, its := postgres.EngineTick{At: at.AddDate(0, 0, -1-days), EndedAt: at}, bare
		its.Tick = older.At
		done(t, db.WriteMonitoring(ctx, []postgres.EngineTick{older}, []postgres.RuleRun{its}))
	}
	write(t, rows, "CREATE TABLE removal (rows bigint)")
	write(t, rows, `CREATE FUNCTION count_removal() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO removal SELECT count(*) FROM gone; RETURN NULL; END $$`)
	write(t, rows, "CREATE TRIGGER counted AFTER DELETE ON ta_rule_run REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION count_removal()")
	if removed, err := db.PurgeMonitoring(ctx, at.AddDate(0, 0, -1)); err != nil || removed != 6 {
		t.Errorf("%d rows of three days are removed: %v", removed, err)
	}
	if left := texts(t, rows, "SELECT count(*) || ' ' || (SELECT count(*) FROM ta_rule_run) FROM ta_engine_tick"); left[0] != "2 3" {
		t.Errorf("%s ticks and runs are left", left)
	}
	if most := texts(t, rows, "SELECT max(rows) || ' of ' || count(*) FROM removal"); most[0] != "1 of 3" {
		t.Errorf("a removal took %s", most)
	}
}
