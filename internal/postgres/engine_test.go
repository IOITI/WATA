package postgres_test

import (
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestTheEnginesTablesBesidePython(t *testing.T) {
	nothing := func(*beside) {} // of what the engine writes: the admin alone reads it
	setBeside(t, postgrestest.New, (*postgres.DB).CreateEngineTables, nothing, func(b *beside) {
		if len(b.made) == 0 {
			b.countRemovals("ta_rule_run", "ta_engine_tick")
		}
		oneOf(b,
			b.journalSignal, b.journalSignal, b.journalSignal, b.completeSignal, b.completeSignal, b.writeEngineState,
			b.replaceRuleStates, b.replaceRuleStates, b.writeMonitoring, b.writeMonitoring, b.writeMonitoring, b.purgeMonitoring,
		)()
	})
}

// countRemovals keeps how many rows each statement removed from some tables, in one more table on each side: a removal that
// goes a day at a time must on both.
func (b *beside) countRemovals(tables ...string) {
	b.both("CREATE TABLE removal (id serial, name text, rows bigint)")
	b.both(`CREATE FUNCTION count_removal() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN INSERT INTO removal (name, rows) SELECT TG_TABLE_NAME, count(*) FROM gone; RETURN NULL; END $$`)
	for _, table := range tables {
		b.both("CREATE TRIGGER counted AFTER DELETE ON " + table + " REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION count_removal()")
	}
}

const ta = "AsyncDbTaManager."

func (b *beside) rule() string { return oneOf(b, "f13986be5e9b", "0a1b2c3d4e5f", "aaaaaaaaaaaa", "é") }

// tick is one of a few ticks of the last days, ten seconds apart or a day.
func (b *beside) tick() time.Time {
	hour := time.Now().UTC().Truncate(time.Hour)
	return hour.Add(-time.Duration(b.IntN(9))*24*time.Hour - time.Duration(b.IntN(3))*10*time.Second + 34*time.Millisecond)
}

func (b *beside) journalSignal() {
	at := b.tick()
	s := postgres.RaisedSignal{
		RuleID: b.rule(), RuleName: "Kernel “VWAP”", ScriptID: "9f8e7d6c5b4a", ScriptVersion: b.IntN(40), Asset: "capital/US100", Side: oneOf(b, "bid", "ask"),
		Bars: oneOf(b, "R60", "5", "10S"), BarTime: at.Truncate(time.Minute), BarClosedAt: at.Truncate(time.Second), AlertKey: oneOf(b, "alertcondition:Long", "alert:0:Exit"),
		AlertTitle: orNone(b, 3, oneOf(b, "Long", "")), AlertMessage: oneOf(b, "", `{"action": "long"}`, "é\n\t"), Action: oneOf(b, "long", "short", "close-position", ""),
		Index: "us100", Confidence: orNone(b, 2, b.price()), Mode: oneOf(b, "live", "shadow"), RaisedAt: at, Outcome: oneOf(b, "sending", "shadow", "refused"),
		Detail: oneOf(b, "", "", "The message is not JSON"),
	}
	switch b.IntN(40) {
	case 0:
		s.AlertMessage = "a\x00b"
	case 1:
		s.RuleID = strings.Repeat("é", 13)
	}
	python := b.asked(ta+"journal_signal", raised(s))
	id, isNew, err := b.db.JournalSignal(b.t.Context(), s)
	var ours any
	if isNew {
		ours = id
	}
	b.same("a raised signal's id", b.gave(ours, err), python)
	if err != nil {
		b.sameIds("ta_signal")
	}
}

// raised is a signal as the Python's engine gives it.
func raised(s postgres.RaisedSignal) *pyjson.Object {
	return pyjson.Obj(
		"rule_id", s.RuleID, "rule_name", s.RuleName, "script_id", s.ScriptID, "script_version", s.ScriptVersion, "asset", s.Asset, "side", s.Side, "bars", s.Bars,
		"bar_time", s.BarTime, "bar_closed_at", s.BarClosedAt, "alert_key", s.AlertKey, "alert_title", s.AlertTitle, "alert_message", s.AlertMessage,
		"action", null(s.Action), "indice", s.Index, "confidence", s.Confidence, "mode", s.Mode, "raised_at", s.RaisedAt, "outcome", s.Outcome, "detail", null(s.Detail),
	)
}

func (b *beside) completeSignal() {
	id := int64(b.IntN(40))
	s := postgres.SentSignal{Outcome: oneOf(b, "sent", "refused", "failed"), HTTPStatus: orNone(b, 2, 200), UUID: oneOf(b, "", b.id("uuid")), Detail: orNone(b, 2, oneOf(b, "", "Sent again: attempt 2"))}
	if b.IntN(2) == 0 {
		s.At = b.recently()
	}
	by := pyjson.Obj("sent_at", s.At, "http_status", s.HTTPStatus, "signal_uuid", null(s.UUID), "detail", s.Detail)
	b.same("what became of a signal", b.done(b.db.CompleteSignal(b.t.Context(), id, s)), b.asked(ta+"complete_signal", id, s.Outcome, postgrestest.By{Object: by}))
}

func (b *beside) writeEngineState() {
	s := postgres.EngineState{
		UpdatedAt: b.recently(), StartedAt: b.recently(), Version: oneOf(b, "0.114.2", ""), State: oneOf(b, "running", "stale_feed"), Detail: oneOf(b, "1 rule(s) on", ""),
		Figures: b.figures(),
	}
	python := b.asked(ta+"write_state", pyjson.Obj("updated_at", s.UpdatedAt, "started_at", s.StartedAt, "version", null(s.Version), "state", s.State,
		"detail", null(s.Detail), "figures", s.Figures))
	b.same("the engine's state", b.done(b.db.WriteEngineState(b.t.Context(), s)), python)
}

func (b *beside) replaceRuleStates() {
	var states []postgres.RuleState
	rows := []any{}
	for range b.IntN(4) {
		s := postgres.RuleState{
			RuleID: b.rule(), UpdatedAt: b.recently(), State: oneOf(b, "ok", "error", "loading"), Detail: oneOf(b, "", "The script’s error"), Mode: oneOf(b, "live", "shadow", "off"),
			ScriptVersion: orNone(b, 4, b.IntN(30)), Bars: orNone(b, 4, b.IntN(9000)), Figures: b.figures(),
		}
		if b.IntN(3) > 0 {
			s.LastBarTime, s.LastAlertAt = b.recently(), b.recently()
		}
		states = append(states, s)
		rows = append(rows, pyjson.Obj("rule_id", s.RuleID, "updated_at", s.UpdatedAt, "state", s.State, "detail", null(s.Detail), "mode", s.Mode, "script_version", s.ScriptVersion,
			"bars", s.Bars, "last_bar_time", s.LastBarTime, "last_alert_at", s.LastAlertAt, "figures", s.Figures))
	}
	b.same("the rules' states", b.done(b.db.ReplaceRuleStates(b.t.Context(), states)), b.asked(ta+"write_rule_states", rows))
}

// memory is a figure in MB, as the system gives it or not.
func (b *beside) memory() *float64 { return orNone(b, 3, b.price()*137) }

func (b *beside) writeMonitoring() {
	var ticks []postgres.EngineTick
	var runs []postgres.RuleRun
	tickRows, runRows := []any{}, []any{}
	for range b.IntN(3) {
		at := b.tick()
		t := postgres.EngineTick{
			At: at, EndedAt: at.Add(time.Duration(b.IntN(9e6)) * time.Microsecond), Took: b.IntN(9000), Read: b.IntN(900), Wrote: b.IntN(90), RowsRead: b.IntN(9), RulesOn: b.IntN(9),
			Runs: b.IntN(10), Loads: b.IntN(11), Failed: b.IntN(12), Deferred: oneOf(b, nil, []string{b.rule()}, []string{b.rule(), `"a", b`}), Skipped: b.IntN(3),
			Restarted: b.IntN(4) == 0, Error: oneOf(b, "", "TimeoutError"), RunnerStarts: orNone(b, 3, b.IntN(4)), ShadowRunnerStarts: orNone(b, 3, b.IntN(5)),
			LiveRSS: b.memory(), LivePeak: b.memory(), ShadowRSS: b.memory(), ShadowPeak: b.memory(), EngineRSS: b.memory(), MemoryUsed: b.memory(), MemoryLimit: b.memory(),
			OOMKills: orNone(b, 3, b.IntN(2)), Figures: b.figures(),
		}
		if b.IntN(3) > 0 {
			t.CoveredUntil = at.Truncate(10 * time.Second)
		}
		ticks = append(ticks, t)
		deferred := []any{}
		for _, rule := range t.Deferred {
			deferred = append(deferred, rule)
		}
		tickRows = append(tickRows, pyjson.Obj("tick_at", t.At, "ended_at", t.EndedAt, "milliseconds", t.Took, "read_ms", t.Read, "rows_read", t.RowsRead, "write_ms", t.Wrote,
			"covered_until", t.CoveredUntil, "rules_on", t.RulesOn, "runs", t.Runs, "loads", t.Loads, "failed", t.Failed, "deferred_rules", deferred, "skipped", t.Skipped,
			"restarted", t.Restarted, "error", null(t.Error), "runner_starts", t.RunnerStarts, "shadow_runner_starts", t.ShadowRunnerStarts, "live_rss_mb", t.LiveRSS,
			"live_peak_mb", t.LivePeak, "shadow_rss_mb", t.ShadowRSS, "shadow_peak_mb", t.ShadowPeak, "engine_rss_mb", t.EngineRSS, "memory_used_mb", t.MemoryUsed,
			"memory_limit_mb", t.MemoryLimit, "oom_kills", t.OOMKills, "figures", t.Figures))
	}
	for range b.IntN(5) {
		at := b.tick()
		r := postgres.RuleRun{
			RuleID: b.rule(), Tick: at, Mode: oneOf(b, "live", "shadow"), Runner: oneOf(b, "live", "shadow"), Kind: oneOf(b, "load", "append"), StartedAt: at.Add(time.Millisecond),
			EndedAt: at.Add(2 * time.Millisecond), DoneAt: at.Add(time.Duration(3+b.IntN(9)) * time.Millisecond), Took: b.IntN(9000), PineTS: orNone(b, 3, b.IntN(8000)),
			BarsGiven: b.IntN(24000), BarsHeld: orNone(b, 3, b.IntN(25000)), Asks: b.IntN(4), AsksTook: b.IntN(40), Alerts: b.IntN(50), Signals: b.IntN(3),
			Outcome: oneOf(b, "ok", "failed", "ended"), Detail: oneOf(b, "", "Undeclared identifier “x”", `NULL, "x"`), Figures: b.figures(),
		}
		if b.IntN(3) > 0 {
			r.BarClosedAt = at.Truncate(time.Second)
		}
		runs = append(runs, r)
		runRows = append(runRows, pyjson.Obj("rule_id", r.RuleID, "tick_at", r.Tick, "mode", r.Mode, "runner", r.Runner, "kind", r.Kind, "started_at", r.StartedAt, "ended_at", r.EndedAt,
			"done_at", r.DoneAt, "milliseconds", r.Took, "pinets_ms", r.PineTS, "bars_given", r.BarsGiven, "bars_held", r.BarsHeld, "bar_closed_at", r.BarClosedAt, "asks", r.Asks,
			"asks_ms", r.AsksTook, "alerts", r.Alerts, "signals", r.Signals, "outcome", r.Outcome, "detail", null(r.Detail), "figures", r.Figures))
	}
	b.same("what the engine measured", b.done(b.db.WriteMonitoring(b.t.Context(), ticks, runs)), b.asked(ta+"write_monitoring", tickRows, runRows))
}

func (b *beside) purgeMonitoring() {
	before := b.tick()
	python := b.asked(ta+"purge_monitoring", before)
	removed, err := b.db.PurgeMonitoring(b.t.Context(), before)
	b.same("the measures removed", b.gave(removed, err), python)
}
