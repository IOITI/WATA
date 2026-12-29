package calibration

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// listening keeps the rows a database answers each question with, as text.
type listening struct {
	Database
	heard map[string][]string
}

func (l listening) Objects(ctx context.Context, sql string, arguments ...any) ([]*pyjson.Object, error) {
	rows, err := l.Database.Objects(ctx, sql, arguments...)
	for _, row := range rows {
		values := []any{}
		for _, value := range row.All() {
			if at, is := value.(time.Time); is {
				value = at.UTC().Format("01-02 15:04:05.999999")
			}
			values = append(values, value)
		}
		l.heard[sql] = append(l.heard[sql], said(values))
	}
	return rows, err
}

// The services' tables hold a fortnight made up around the edges of what is asked: orders of the first moment and of the
// one after the last, bars at the first and the last seconds an order is measured with, and what is not to be read.
func TestTheRowsAreReadFromTheTables(t *testing.T) {
	place := postgrestest.New(t)
	db := place.Open(t, map[string]string{"default_transaction_read_only": "on"})
	from, until := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	read := func() (*Rows, map[string][]string) {
		t.Helper()
		database := listening{db, map[string][]string{}}
		rows, err := Read(t.Context(), database, from, until)
		if err != nil {
			t.Fatal(err)
		}
		return rows, database.heard
	}
	none, _ := read()
	if got, want := said(none.Measure(paris)), said((&Rows{}).Measure(paris)); got != want {
		t.Errorf("no table is there yet, and WATA's orders are measured as %s, wanted %s", got, want)
	}

	writer := place.Open(t, nil)
	if err := writer.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := writer.CreatePriceTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := place.Connect(t)
	write := func(sql string, values ...any) {
		t.Helper()
		if _, err := c.Exec(t.Context(), sql, values...); err != nil {
			t.Fatal(err)
		}
	}
	write("CREATE TABLE price_bar_10s_all PARTITION OF price_bar_10s DEFAULT")
	// A turbo, then what its UIC is also the name of: another kind of product, and what is no turbo.
	for i, one := range []struct{ kind, role string }{{"MiniFuture", "turbo"}, {"WarrantOpenEndKnockOut", "turbo"}, {"CfdOnIndex", "underlying"}} {
		write(`INSERT INTO price_instrument (id, uic, asset_type, role, first_seen_at, last_seen_at) VALUES ($1, 7, $2, $3, $4, $5)`, i+1, one.kind, one.role, from, until)
	}
	bar := func(instrument int, at time.Time, bid float64, ask any) {
		t.Helper()
		write(`INSERT INTO price_bar_10s (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates)
			VALUES ($1, $2, $3::float8, $3::float8 + 0.5, $3::float8 - 0.5, $3::float8 + 0.25, $4::float8, $4::float8, $4::float8, $4::float8 + 0.25, 1)`, at, instrument, bid, ask)
	}
	order := func(id, purpose, position string, sent time.Time, accepted any) {
		t.Helper()
		write(`INSERT INTO order_execution (order_id, purpose, position_id, sent_at, accepted_at, outcome) VALUES ($1, $2, $3, $4, $5, 'confirmed')`, id, purpose, position, sent, accepted)
	}
	write(`INSERT INTO turbo_data_position (position_id, action, instrument_uic, position_open_price, position_close_price, position_close_reason)
		VALUES ('p', 'long', 7, 5.5, 6.25, 'Explicit Close (All)'), ('unknown', 'long', NULL, NULL, NULL, NULL)`)
	middle := from.Add(100 * time.Hour)
	order("first", "open", "p", from, from.Add(300*time.Millisecond))
	order("middle", "close", "p", middle.Add(time.Second), nil) // never accepted: measured from its sending
	order("last", "close", "unknown", until.Add(-time.Microsecond), until)
	order("before", "open", "p", from.Add(-time.Microsecond), from)
	order("after", "open", "p", until, until)
	order("protective", "stop", "p", middle, middle)
	bar(1, from, 5, 5.25)                     // that begins as the first leaves: its quote
	bar(1, from.Add(10*time.Second), 6, nil)  // the next
	bar(2, from.Add(-40*time.Second), 90, 91) // too early for the first, which was filled 0.3 s after it left
	bar(2, from.Add(140*time.Second), 92, 93) // the last to be read
	bar(2, from.Add(150*time.Second), 94, 95) // too late
	bar(3, from, 99, 99)                      // no turbo's
	bar(1, middle.Add(-30*time.Second), 7, 8) // 31 seconds before the second
	bar(1, middle.Add(20*time.Second), 9, 10) // and no quote within the ten seconds of its sending
	signal := func(id, action string, decided time.Time) {
		t.Helper()
		write(`INSERT INTO signal_journal (signal_uuid, action, signal_timestamp, received_timestamp, decided_at, outcome, position_id) VALUES ($1, $2, $3, $4, $5, 'executed', 'p')`,
			id, action, decided.Add(-2*time.Second), decided.Add(-time.Second), decided)
	}
	signal("a", "short", until.Add(-time.Microsecond))
	signal("b", "long", from)
	signal("c", "close-position", middle)
	signal("d", "long", until)
	signal("e", "long", from.Add(-time.Microsecond))
	request := func(id, operation, outcome string, at time.Time, code any) {
		t.Helper()
		write(`INSERT INTO order_request (request_id, requested_at, operation, purpose, outcome, error_code) VALUES ($1, $2, $3, 'open', $4, $5)`, id, at, operation, outcome, code)
	}
	request("a", "place", "refused", from, "InsufficientFunds")
	request("b", "place", "accepted", until.Add(-time.Microsecond), nil)
	request("c", "cancel", "refused", middle, "NotOwned")
	request("d", "place", "refused", until, "NotOwned")
	request("e", "place", "refused", from.Add(-time.Microsecond), "NotOwned")

	rows, heard := read()
	for name, want := range map[string][]string{
		"signals": {`["10-18 23:59:58","10-18 23:59:59","10-19 00:00:00","executed","p"]`, `["11-01 23:59:57.999999","11-01 23:59:58.999999","11-01 23:59:59.999999","executed","p"]`},
		"orders": {
			`["first","open","p","10-19 00:00:00","10-19 00:00:00.3","confirmed",7,5.5,6.25,"Explicit Close (All)"]`, `["middle","close","p","10-23 04:00:01",null,"confirmed",7,5.5,6.25,"Explicit Close (All)"]`,
			`["last","close","unknown","11-01 23:59:59.999999","11-02 00:00:00","confirmed",null,null,null,null]`,
		},
		"quotes": {`["first",5.0,5.25]`},
		"bars": {
			`["first",1,1792368000,5.0,5.5,4.5,5.25,5.25,5.5]`, `["first",1,1792368010,6.0,6.5,5.5,6.25,null,null]`, `["first",2,1792368140,92.0,92.5,91.5,92.25,93.0,93.25]`,
			`["middle",1,1792727970,7.0,7.5,6.5,7.25,8.0,8.25]`, `["middle",1,1792728020,9.0,9.5,8.5,9.25,10.0,10.25]`,
		},
		"requests": {`["10-19 00:00:00","open","refused","InsufficientFunds"]`, `["11-01 23:59:59.999999","open","accepted",null]`},
	} {
		sql := tables[slices.IndexFunc(tables, func(one table) bool { return one.name == name })].sql
		got := heard[sql]
		if name == "requests" { // PostgreSQL promises no order to those that ask for none
			slices.Sort(got)
		}
		if !slices.Equal(got, want) {
			t.Errorf("the %s: read\n%q, wanted\n%q", name, got, want)
		}
	}
	if len(rows.orders) != 3 || len(rows.signals) != 2 || len(rows.requests) != 2 || len(rows.quotes) != 1 || len(rows.around) != 2 {
		t.Errorf("read as %+v", rows)
	}
}
