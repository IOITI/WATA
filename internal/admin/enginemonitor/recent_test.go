package enginemonitor

import (
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// The last minutes are told rule by rule and runner by runner, from their first moment on: how many loads and how long, the last
// thing that went wrong, what became of the live signals.
func TestTheRunsAndSignalsOfTheLastMinutes(t *testing.T) {
	server := postgrestest.New(t)
	db := server.Open(t, map[string]string{"timezone": "UTC"})
	if err := db.CreateEngineTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Connect(t).Exec(t.Context(), `SET TIME ZONE 'UTC';
		INSERT INTO ta_rule_run (rule_id, tick_at, runner, kind, milliseconds, outcome, detail, mode, started_at, ended_at, done_at, bars_given, bar_closed_at, alerts, signals)
		SELECT rule, at::timestamptz, runner, kind, ms, outcome, detail, 'live', at::timestamptz, at::timestamptz, at::timestamptz + interval '2 seconds', 1, at::timestamptz - interval '1 second', 0, 0 FROM (VALUES
			('b', '2026-11-18 14:20', 'live', 'load', 300, 'failed', 'the first'), ('b', '2026-11-18 14:22', 'live', 'load', 900, 'ended', 'the last'), ('b', '2026-11-18 14:21', 'live', 'load', 100, 'failed', 'between'),
			('b', '2026-11-18 14:23', 'live', 'append', 20, 'ok', NULL), ('b', '2026-11-18 14:24', 'live', 'append', 50, 'ok', NULL), ('b', '2026-11-18 14:25', 'shadow', 'append', 7, 'ok', NULL),
			('a', '2026-11-18 14:15', 'live', 'append', 5, 'ok', NULL), ('a', '2026-11-18 14:14:59', 'live', 'load', 8000, 'failed', 'before')) runs (rule, at, runner, kind, ms, outcome, detail);
		INSERT INTO ta_signal (rule_id, raised_at, outcome, detail, mode, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at, alert_key, indice)
		SELECT rule, at::timestamptz, outcome, detail, mode, 'R', 's', 1, 'capital/US100', 'bid', '1', at::timestamptz, now(), at || rule, 'us100' FROM (VALUES
			('b', '2026-11-18 14:20', 'sent', 'at the second attempt', 'live'), ('b', '2026-11-18 14:21', 'refused', 'y', 'live'), ('b', '2026-11-18 14:22', 'refused', 'x', 'live'), ('b', '2026-11-18 14:23', 'refused', 'y', 'live'),
			('a', '2026-11-18 14:15', 'failed', 'z', 'live'), ('a', '2026-11-18 14:14:59', 'failed', 'z', 'live'), ('a', '2026-11-18 14:20', 'shadow', NULL, 'shadow')) raised (rule, at, outcome, detail, mode)`); err != nil {
		t.Fatal(err)
	}
	found, err := Records{DB: db, Zone: time.UTC}.Recent(t.Context(), time.Date(2026, 11, 18, 14, 15, 0, 0, time.UTC), 10_000)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		what string
		rows []*pyjson.Object
		want string
	}{
		{"the runs", found.Runs, `{"rule_id": "a", "mode": "live", "runner": "live", "runs": 1, "loads": 0, "append_max_ms": 5, "load_max_ms": null, "failed": 0, "ended": 0, "last_failure": null, "age_max_ms": 1000.0, "delay_max_ms": 3000.0}
{"rule_id": "b", "mode": "live", "runner": "live", "runs": 5, "loads": 3, "append_max_ms": 50, "load_max_ms": 900, "failed": 2, "ended": 1, "last_failure": "the last", "age_max_ms": 1000.0, "delay_max_ms": 3000.0}
{"rule_id": "b", "mode": "live", "runner": "shadow", "runs": 1, "loads": 0, "append_max_ms": 7, "load_max_ms": null, "failed": 0, "ended": 0, "last_failure": null, "age_max_ms": 1000.0, "delay_max_ms": 3000.0}`},
		{"the signals", found.Signals, `{"rule_id": "a", "outcome": "failed", "detail": "z", "signals": 1}
{"rule_id": "b", "outcome": "refused", "detail": "x", "signals": 1}
{"rule_id": "b", "outcome": "refused", "detail": "y", "signals": 2}
{"rule_id": "b", "outcome": "sent", "detail": null, "signals": 1}`},
	} {
		said := make([]string, len(one.rows))
		for i, row := range one.rows {
			said[i] = string(pyjson.MustMarshal(row, pyjson.Style{}))
		}
		if all := strings.Join(said, "\n"); all != one.want {
			t.Errorf("%s:\n%s\nand not\n%s", one.what, all, one.want)
		}
	}
}
