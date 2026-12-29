package marketdays

import (
	"fmt"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
)

// A day of the market is told with what the rules traded on it: the positions opened from their signals, each once, in the order
// that they were opened in.
func TestTheRulesPositionsOfADay(t *testing.T) {
	server := postgrestest.New(t)
	db := server.Open(t, nil)
	for _, made := range []error{db.CreateTables(t.Context()), db.CreateEngineTables(t.Context())} {
		if made != nil {
			t.Fatal(made)
		}
	}
	if _, err := server.Connect(t).Exec(t.Context(), `SET TIME ZONE 'UTC';
		INSERT INTO turbo_data_position (position_id, position_status, execution_time_open) VALUES ('5', 'Closed', '2026-11-17 12:00'), ('4', 'Open', '2026-11-17 13:00'), ('3', 'Closed', '2026-11-17 00:00'),
			('2', 'Closed', '2026-11-18 00:00'), ('1', 'Closed', '2026-11-16 23:59'), ('6', 'Closed', '2026-11-17 12:00'), ('7', 'Closed', '2026-11-17 12:00');
		INSERT INTO position_worst (position_id, worst_percent, updated_at) VALUES ('3', -3, now()), ('5', -5, now()), ('6', -6, now());
		INSERT INTO signal_journal (signal_uuid, position_id) SELECT 's' || n, n::text FROM generate_series(1, 6) n;
		INSERT INTO signal_journal (signal_uuid, position_id) VALUES ('late', '5'), ('nobody', '7');
		INSERT INTO ta_signal (signal_uuid, rule_id, raised_at, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at, alert_key, indice, mode, outcome)
		SELECT signal, rule, at::timestamptz, 'R', 's', 1, 'capital/US100', 'bid', '1', now(), now(), signal, 'us100', 'live', 'sent' FROM (VALUES
			('late', 'ranges', '2026-11-17 11:30'), ('s1', 'kernel', '2026-11-16'), ('s2', 'kernel', '2026-11-17'), ('s3', 'kernel', '2026-11-17'), ('s4', 'ranges', '2026-11-17'),
			('s5', 'kernel', '2026-11-17 11:00'), ('s6', 'other', '2026-11-17')) raised (signal, rule, at)`); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)
	for _, asked := range []struct {
		rules []string
		want  string
	}{
		{[]string{"kernel", "ranges"}, "kernel 3 -3, kernel 5 -5, ranges 4 <nil>, "}, {[]string{"ranges"}, "ranges 5 -5, ranges 4 <nil>, "}, {[]string{"unknown"}, ""}, {nil, ""},
	} {
		found, err := RulePositions(db)(t.Context(), asked.rules, day, day.AddDate(0, 0, 1))
		said := ""
		for _, one := range found {
			said += fmt.Sprint(one.Get("rule_id"), " ", one.Get("position_id"), " ", one.Get("position_min_performance_percent"), ", ")
		}
		if err != nil || said != asked.want {
			t.Errorf("%v: %v %q, and not %q", asked.rules, err, said, asked.want)
		}
	}
}

func TestTheFirstAndLastPricesOfAnIndex(t *testing.T) {
	server := postgrestest.New(t)
	db := server.Open(t, nil)
	if err := db.CreateCapitalTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Connect(t).Exec(t.Context(), `CREATE TABLE every_bar PARTITION OF capital_bar_10s DEFAULT;
		INSERT INTO capital_instrument (id, epic, label, name, first_seen_at, last_seen_at) VALUES (1, 'US100', 'us100', 'US Tech 100', now(), now()), (2, 'DE40', 'dax', NULL, now(), now()), (3, 'FR40', 'cac', NULL, now(), now());
		INSERT INTO capital_bar_10s (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, updates)
		SELECT id, to_timestamp(at), 1, 1, 1, 1, 1 FROM (VALUES (1, 2000), (1, 1000), (1, 3000), (2, 500), (2, 9000)) bars (id, at)`); err != nil {
		t.Fatal(err)
	}
	for epic, want := range map[string]string{"US100": "1 US100 1000 3000", "DE40": "2 DE40 500 9000", "FR40": "none", "UK100": "none"} {
		found, err := Prices{DB: db}.capital(t.Context(), epic)
		said := "none"
		if found != nil {
			said = fmt.Sprint(found.ID, " ", found.Epic, " ", *found.First, " ", *found.Last)
		}
		if err != nil || said != want {
			t.Errorf("%s: %v %s, and not %s", epic, err, said, want)
		}
	}
}
