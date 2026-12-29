package edgeguard

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// Edge Watch judges the trades since a moment, each once: a rule's own against its reference, the others against that of the
// signals received.
func TestTheTradesThatAreJudged(t *testing.T) {
	server := postgrestest.New(t)
	db, rows := server.Open(t, nil), server.Connect(t)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	write := func(sql string) {
		t.Helper()
		if _, err := rows.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	since := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	read := Database{Reader: db}
	is := func(what string, found []*pyjson.Object, err error, want string) {
		t.Helper()
		var all []string
		for _, one := range found {
			said := fmt.Sprint(one.Get("position_id"), " ", one.Get("position_total_performance_percent"))
			if one.Has("rule_id") {
				said = fmt.Sprint(one.Get("rule_id"), " ", said)
			}
			all = append(all, said)
		}
		if got := strings.Join(all, ", "); err != nil || got != want {
			t.Errorf("%s: %v\n%s, and not\n%s", what, err, got, want)
		}
	}
	write(`SET TIME ZONE 'UTC'; INSERT INTO turbo_data_position (position_id, position_status, execution_time_close, position_total_performance_percent) VALUES
		('6', 'Closed', '2026-11-17 12:00', 6), ('5', 'Closed', '2026-11-17 11:00', 5), ('4', 'Closed', '2026-11-17 11:00', 4), ('9', 'Closed', '2026-11-17 09:00', 9),
		('3', 'Closed', '2026-11-17 08:59:59', 3), ('2', 'Closed', '2026-11-17 11:00', NULL), ('1', 'Open', '2026-11-17 11:00', 1), ('7', 'Closed', NULL, 7)`)

	found, err := read.ClosedSince(t.Context(), since, []string{"kernel"})
	is("before the engine ever ran", found, err, "9 9, 4 4, 5 5, 6 6")
	if err := db.CreateEngineTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Position 5 has two signals, a rule's and then another's: it is the first one's.
	write(`INSERT INTO signal_journal (signal_uuid, position_id) VALUES ('s9', '9'), ('s5', '5'), ('late', '5'), ('s6', '6'), ('s3', '3'), ('s2', '2'), ('s1', '1'), ('nobody', '4');
		INSERT INTO ta_signal (signal_uuid, rule_id, raised_at, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at, alert_key, indice, mode, outcome)
		SELECT signal, rule, at::timestamptz, 'R', 's', 1, 'capital/US100', 'bid', '1', now(), now(), signal, 'us100', 'live', 'sent' FROM (VALUES
			('late', 'ranges', '2026-11-17 10:30'), ('s9', 'kernel', '2026-11-17 08:00'), ('s5', 'kernel', '2026-11-17 10:00'), ('s6', 'ranges', '2026-11-17 10:00'),
			('s3', 'kernel', '2026-11-17 08:00'), ('s2', 'kernel', '2026-11-17 08:00'), ('s1', 'kernel', '2026-11-17 08:00')) raised (signal, rule, at)`)

	found, err = read.ClosedSince(t.Context(), since, nil)
	is("all of them", found, err, "9 9, 4 4, 5 5, 6 6")
	found, err = read.ClosedSince(t.Context(), since, []string{"kernel"})
	is("but a rule's", found, err, "4 4, 6 6")
	found, err = read.ClosedSince(t.Context(), since, []string{"unknown"})
	is("but an unknown one's", found, err, "9 9, 4 4, 5 5, 6 6")
	found, err = read.RulesClosedSince(t.Context(), []string{"ranges", "kernel"}, since)
	is("the two rules'", found, err, "kernel 9 9, kernel 5 5, ranges 6 6")
	found, err = read.RulesClosedSince(t.Context(), []string{"ranges"}, since)
	is("one rule's", found, err, "ranges 5 5, ranges 6 6")
	found, err = read.RulesClosedSince(t.Context(), nil, since)
	is("no rule's", found, err, "")
}
