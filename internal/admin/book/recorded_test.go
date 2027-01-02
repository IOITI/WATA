package book

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Paris counts the days of these tests: the 17th of November 2026 begins there on the 16th, at 23:00 UTC.
var (
	theDay  = pytime.NewDate(2026, time.November, 17)
	theNext = theDay.Add(1)
)

func inParis(t *testing.T, rows string, made ...func(*postgres.DB, context.Context) error) *Book {
	t.Helper()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	database := postgrestest.New(t)
	db := database.Open(t, map[string]string{"timezone": "UTC"})
	for _, tables := range made {
		if err := tables(db, t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Connect(t).Exec(t.Context(), "SET TIME ZONE 'UTC';"+rows); err != nil {
		t.Fatal(err)
	}
	return &Book{DB: db, Zone: paris}
}

// gives holds what a call gave to what it must give, each as fmt prints it.
func gives(t *testing.T, what string, got any, err error, want string) {
	t.Helper()
	if text := fmt.Sprint(got); err != nil || text != want {
		t.Errorf("%s: %v\n%s, and not\n%s", what, err, text, want)
	}
}

// named are the values of a column, in the order of the rows.
func named(rows []*pyjson.Object, column string) string {
	all := make([]string, len(rows))
	for i, row := range rows {
		all[i] = fmt.Sprint(row.Get(column))
	}
	return strings.Join(all, " ")
}

// The form of a backtest says on which days there are turbos to trade: those of the index with a level and a side, on the days
// that they were followed on and quoted.
func TestTheTurbosOfADayAreCounted(t *testing.T) {
	b := inParis(t, `
		INSERT INTO price_instrument (id, uic, asset_type, role, indice, direction, barrier, first_seen_at, last_seen_at) VALUES
			(1, 1, 'T', 'turbo', 'us100', 'long', 1, '2026-11-01', '2026-11-30'), (2, 2, 'T', 'turbo', 'us100', 'long', 1, '2026-11-01', '2026-11-30'),
			(3, 3, 'T', 'turbo', 'us100', 'short', 1, '2026-11-01', '2026-11-30'), (4, 4, 'T', 'turbo', 'dax', 'long', 1, '2026-11-01', '2026-11-30'),
			(5, 5, 'T', 'underlying', 'us100', 'long', 1, '2026-11-01', '2026-11-30'), (6, 6, 'T', 'turbo', 'us100', 'long', NULL, '2026-11-01', '2026-11-30'),
			(7, 7, 'T', 'turbo', 'us100', 'up', 1, '2026-11-01', '2026-11-30'), (8, 8, 'T', 'turbo', 'us100', 'long', 1, '2026-11-17 23:00', '2026-11-30'),
			(9, 9, 'T', 'turbo', 'us100', 'short', 1, '2026-11-01', '2026-11-16 23:00'), (10, 10, 'T', 'turbo', 'us100', 'short', 1, '2026-11-01', '2026-11-16 22:59:50'),
			(11, 11, 'T', 'turbo', 'us100', 'short', 1, '2026-11-01', '2026-11-30');
		CREATE TABLE every_bar PARTITION OF price_bar_10s DEFAULT;
		INSERT INTO price_bar_10s (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, updates)
		SELECT id, at::timestamptz, 1, 1, 1, 1, 1 FROM (VALUES
			(1, '2026-11-17 12:00'), (1, '2026-11-16 23:00'), (1, '2026-11-17 22:59:50'), (1, '2026-11-17 23:00'), (1, '2026-11-18 22:59:50'), (1, '2026-11-18 23:00'), (1, '2026-11-16 22:59:50'),
			(2, '2026-11-17 13:00'), (2, '2026-11-17 14:00'), (3, '2026-11-17 15:00'), (3, '2026-11-17 16:00'),
			(4, '2026-11-17 12:00'), (5, '2026-11-17 12:00'), (6, '2026-11-17 12:00'), (7, '2026-11-17 12:00'),
			(8, '2026-11-17 12:00'), (8, '2026-11-18 12:00'), (9, '2026-11-18 08:00'), (9, '2026-11-18 09:00'), (10, '2026-11-18 08:00'), (11, '2026-11-18 23:00')) bars (id, at)`,
		(*postgres.DB).CreatePriceTables)
	found, err := b.TurboDays(t.Context(), "us100", theDay, theNext.Add(1))
	var days []string
	for _, one := range found {
		days = append(days, fmt.Sprint(one.Day, " ", one.Direction, " ", one.Turbos, " ", one.First.UTC().Format("02T15:04:05"), " ", one.Last.UTC().Format("02T15:04:05")))
	}
	gives(t, "the turbos", strings.Join(days, "\n"), err, `2026-11-17 long 2 16T23:00:00 17T22:59:50
2026-11-17 short 1 17T15:00:00 17T16:00:00
2026-11-18 long 2 17T23:00:00 18T22:59:50
2026-11-18 short 1 18T08:00:00 18T09:00:00
2026-11-19 long 1 18T23:00:00 18T23:00:00
2026-11-19 short 1 18T23:00:00 18T23:00:00`)
}

func TestWhatWasRecordedIsCountedByDay(t *testing.T) {
	b := inParis(t, `
		INSERT INTO price_recorder_coverage (ts, feed_ok, instruments, bars) VALUES ('2026-11-16 22:59:50', true, 1, 1), ('2026-11-16 23:00', true, 1, 1), ('2026-11-17 12:00', false, 1, 1),
			('2026-11-17 22:59:50', true, 1, 1), ('2026-11-17 23:00', true, 1, 1), ('2026-11-18 12:00', false, 1, 1), ('2026-11-18 23:00', true, 1, 1);
		CREATE TABLE every_bar PARTITION OF price_bar_10s DEFAULT; CREATE TABLE every_other PARTITION OF capital_bar_10s DEFAULT;
		INSERT INTO capital_instrument (id, epic, label, first_seen_at, last_seen_at) VALUES (1, 'US100', 'us100', now(), now()), (2, 'DE40', 'dax', now(), now());
		INSERT INTO price_bar_10s (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, updates)
		SELECT id, at::timestamptz, 1, 1, 1, 1, 1 FROM (VALUES (1, '2026-11-16 23:00'), (1, '2026-11-17 12:00'), (1, '2026-11-17 23:00'), (1, '2026-11-18 23:00'), (2, '2026-11-17 12:00')) bars (id, at);
		INSERT INTO capital_bar_10s (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, updates) SELECT instrument_id, ts, 1, 1, 1, 1, 1 FROM price_bar_10s`,
		(*postgres.DB).CreatePriceTables, (*postgres.DB).CreateCapitalTables)
	listened, err := b.Listened(t.Context(), theDay, theNext)
	gives(t, "what the recorder listened to", listened, err, "map[2026-11-17:2 2026-11-18:1]")
	bars, err := b.RecorderBars(t.Context(), 1, theDay, theNext)
	gives(t, "an instrument's bars", bars, err, "map[2026-11-17:2 2026-11-18:1]")
	bars, err = b.FeedBars(t.Context(), "US100", theDay, theNext)
	gives(t, "an epic's bars", bars, err, "map[2026-11-17:2 2026-11-18:1]")
}

// What a backtest trades again comes in the order that it happened in, and by its id where two moments are the same.
func TestWhatABacktestTradesAgainComesInOrder(t *testing.T) {
	b := inParis(t, `
		INSERT INTO signal_journal (signal_uuid, action, decided_at) VALUES ('d', 'long', NULL), ('c', 'long', '2026-11-17 12:00'), ('b', 'long', '2026-11-17 12:00'), ('a', 'long', '2026-11-17 13:00'), ('e', 'long', '2026-11-17 11:00');
		INSERT INTO turbo_data_position (position_id, position_status, execution_time_open, execution_time_close) VALUES ('4', 'Closed', '2026-11-17 13:00', '2026-11-17 14:00'),
			('3', 'Closed', '2026-11-17 12:00', '2026-11-17 14:00'), ('2', 'Closed', '2026-11-17 12:00', '2026-11-17 15:00'), ('5', 'Closed', '2026-11-17 11:00', '2026-11-20 14:00'),
			('6', 'Open', '2026-11-17 12:00', NULL), ('7', 'Closed', NULL, '2026-11-17 12:00'), ('8', 'Closed', '2026-11-17 12:00', NULL), ('9', 'Open', '2026-11-17 12:00', '2026-11-17 13:00');
		INSERT INTO ta_signal (id, rule_id, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at, alert_key, action, indice, mode, raised_at, outcome)
		SELECT id, rule, 'R', 's', 1, 'capital/US100', 'bid', '1', now(), now(), id::text, action, 'us100', 'live', at::timestamptz, 'sent'
		FROM (VALUES (1, 'r', 'long', '2026-11-17 12:00'), (2, 'r', 'short', '2026-11-17 12:00'), (3, 'r', NULL, '2026-11-17 12:00'), (4, 'other', 'long', '2026-11-17 12:00'), (5, 'r', 'long', '2026-11-17 11:00')) raised (id, rule, action, at)`,
		(*postgres.DB).CreateTables, (*postgres.DB).CreateEngineTables)
	received, err := b.Received(t.Context(), Days{})
	gives(t, "every signal", named(received, "signal_uuid"), err, "e b c a d")
	closed, err := b.ClosedPositions(t.Context(), Days{From: &theDay, To: &theDay})
	gives(t, "the positions", named(closed, "position_id"), err, "5 2 3 4")
	raised, err := b.RaisedBy(t.Context(), "r", Days{From: &theDay, To: &theDay}, 10)
	gives(t, "a rule's signals", named(raised, "id"), err, "5 1 2")
	raised, err = b.RaisedBy(t.Context(), "r", Days{}, 2)
	gives(t, "its newest two", named(raised, "id"), err, "1 2")
}

func TestTheAccountsValueBeforeADay(t *testing.T) {
	b := inParis(t, `INSERT INTO account_balance_history (date_day, total_value, recorded_at) VALUES ('2026-11-17', 30, now()), ('2026-11-14', 10, now()), ('2026-11-15', 20, now()), ('2026-11-16', NULL, now())`,
		(*postgres.DB).CreateTables)
	for day, want := range map[pytime.Date]string{theNext: "30 true", theDay: "20 true", theDay.Add(-2): "10 true", theDay.Add(-3): "0 false"} {
		value, is, err := b.BalanceBefore(t.Context(), day)
		gives(t, "before "+day.String(), fmt.Sprint(value, is), err, want)
	}
	all, err := b.Balances(t.Context())
	if days := strings.Fields(named(all, "date_day")); err != nil || len(all) != 4 || !slices.IsSorted(days) {
		t.Error(days, err)
	}
}

// The stop that rests at Saxo under a position is the last one it took, and none once it took it back: every sale cancels it
// first, with what else rests on the position.
func TestTheStopThatRestsAtSaxoUnderAPosition(t *testing.T) {
	b := inParis(t, `
		INSERT INTO order_request (request_id, requested_at, operation, purpose, position_id, order_id, price_seen, outcome) VALUES
			('1', '2026-11-17 12:00', 'place', 'stop', 'p1', '701', 8.1, 'accepted'), ('2', '2026-11-17 12:05', 'place', 'stop', 'p1', '702', 8.2, 'accepted'),
			('3', '2026-11-17 12:06', 'place', 'stop', 'p1', NULL, 8.3, 'refused'),
			('4', '2026-11-17 12:00', 'place', 'stop', 'p2', '703', 7.1, 'accepted'), ('5', '2026-11-17 12:10', 'cancel', 'close', 'p2', '700,703', NULL, 'accepted'),
			('6', '2026-11-17 12:00', 'place', 'stop', 'p3', '704', 6.1, 'accepted'), ('7', '2026-11-17 12:10', 'cancel', 'close', 'p3', '704', NULL, 'refused'),
			('8', '2026-11-17 12:00', 'place', 'open', 'p4', '705', 9.1, 'accepted'), ('9', '2026-11-17 12:00', 'place', 'stop', 'p5', '706', 5.1, 'accepted')`,
		(*postgres.DB).CreateTables)
	held := []*pyjson.Object{pyjson.Obj("position_id", "p1"), pyjson.Obj("position_id", "p2"), pyjson.Obj("position_id", "p3"), pyjson.Obj("position_id", "p4")}
	stops, err := b.StopsAtSaxo(t.Context(), held)
	gives(t, "the stops", stops, err, "map[p1:8.2 p3:6.1]")
}
