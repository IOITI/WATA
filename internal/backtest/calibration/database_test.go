package calibration

import (
	"context"
	"fmt"
	"math/rand/v2"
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
		l.heard[sql] = append(l.heard[sql], said(postgrestest.Plain(row)))
	}
	return rows, err
}

// The services' tables hold a fortnight made up around the edges of what is asked: orders of the first moment and of the
// one after the last, bars at the first and the last seconds an order is measured with, and what is not to be read.
func TestTheRowsAreReadFromTheTablesAsPythonReadsThem(t *testing.T) {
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
	draw := rand.New(rand.NewPCG(20261223, 1))
	some := func(value any) any { // now and then a column holds nothing
		if draw.IntN(8) == 0 {
			return nil
		}
		return value
	}
	for number := range 60 {
		sent := from.Add(time.Duration(draw.Int64N(int64(until.Sub(from)))) / time.Microsecond * time.Microsecond)
		switch number {
		case 0:
			sent = from
		case 1:
			sent = until.Add(-time.Microsecond)
		case 2:
			sent = until
		case 3:
			sent = from.Add(-time.Microsecond)
		case 4:
			sent = from.Add(30 * time.Second) // on a bar's own moment
		}
		accepted := sent.Add(time.Duration(draw.IntN(40_000)) * time.Millisecond)
		id, position := fmt.Sprint(9000+number), fmt.Sprint("p", number)
		purpose := []string{purchase, purchase, sale, sale, sale, "stop"}[draw.IntN(6)]
		write(`INSERT INTO order_execution (order_id, purpose, position_id, sent_at, accepted_at, outcome) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, purpose, some(position), sent, some(accepted), []string{"confirmed", "confirmed", "confirmed", "gave_up"}[draw.IntN(4)])
		if draw.IntN(10) > 0 {
			write(`INSERT INTO turbo_data_position (position_id, action, instrument_uic, position_open_price, position_close_price, position_close_reason) VALUES ($1, 'long', $2, $3, $4, $5)`,
				position, some(7), some(5+float64(draw.IntN(20))/100), some(5+float64(draw.IntN(20))/100), some([]string{"Explicit Close (All)", "Performance (Stoploss (-7%) hit at -7.3%)"}[draw.IntN(2)]))
		}
		write(`INSERT INTO signal_journal (signal_uuid, action, signal_timestamp, received_timestamp, decided_at, outcome, position_id) VALUES ($1, $2, $3, $4, $5, 'executed', $6)`,
			fmt.Sprint("s-", number), []string{"long", "short", "close-position"}[draw.IntN(3)], some(sent.Add(-2*time.Second)), some(sent.Add(-time.Second)), sent, some(position))
		outcome := []string{"accepted", "refused", "no_answer"}[draw.IntN(3)]
		write(`INSERT INTO order_request (request_id, requested_at, operation, purpose, outcome, error_code) VALUES ($1, $2, $3, $4, $5, $6)`,
			fmt.Sprint("r-", number), sent, []string{"place", "place", "place", "cancel"}[draw.IntN(4)], purpose, outcome, some([]string{"InsufficientFunds", "NotOwned"}[draw.IntN(2)]))
		// The bars of a little more than what is read around it, but for a few. Two orders may share one.
		for at := sent.Truncate(10 * time.Second).Add(-60 * time.Second); at.Before(accepted.Add(170 * time.Second)); at = at.Add(10 * time.Second) {
			for instrument := range 3 {
				if draw.IntN(12) == 0 || instrument > 0 && draw.IntN(3) > 0 {
					continue
				}
				open, end := 5+float64(draw.IntN(30))/100, 5+float64(draw.IntN(30))/100
				write(`INSERT INTO price_bar_10s (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $7, $8, 1) ON CONFLICT DO NOTHING`, at, instrument+1, open, max(open, end), min(open, end), end, some(open+0.01), some(end+0.01))
			}
		}
	}
	rows, heard := read()
	samples := rows.Samples()
	for _, name := range kept {
		if len(samples[name]) == 0 {
			t.Errorf("nothing of %s is measured on 60 orders", name)
		}
	}

	period := postgrestest.Of{Object: pyjson.Obj("timezone", "Europe/Paris")}
	answered, err := place.Python(t).Ask("src.admin.queries:AdminQueries.execution_rows", period, from, until)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range tables {
		var theirs []string
		for _, row := range answered.(*pyjson.Object).Get(one.name).([]any) {
			theirs = append(theirs, said(row))
		}
		// PostgreSQL promises no order to those that ask for none.
		ours := slices.Sorted(slices.Values(heard[one.sql]))
		slices.Sort(theirs)
		if len(ours) == 0 || !slices.Equal(ours, theirs) {
			t.Errorf("the %s: read %d rows\n%.2000v\nPython %d\n%.2000v", one.name, len(ours), ours, len(theirs), theirs)
		}
	}
}
