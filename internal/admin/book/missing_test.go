package book

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// The trading services make the tables that link an order as they first start with the version that writes them: until
// then orders and positions are read alone, and the rest reads as empty.
func TestBeforeTheTablesThatLinkAnOrder(t *testing.T) {
	server := postgrestest.New(t)
	db := server.Open(t, nil)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	conn := server.Connect(t)
	for _, sql := range []string{
		"DROP TABLE IF EXISTS order_execution, order_request, signal_journal, signal_alert_time, ta_signal CASCADE",
		"INSERT INTO turbo_data_order (order_id, order_time, position_id) VALUES ('7001', now(), '5001')",
		"INSERT INTO turbo_data_position (position_id, order_id, position_status, execution_time_open) VALUES ('5001', '7001', 'Open', now())",
	} {
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(sql, err)
		}
	}
	b := &Book{DB: db, Zone: time.UTC}
	ctx := t.Context()

	orders, total, refused, err := b.Orders(ctx, Days{}, 50)
	if err != nil || total != 1 || len(orders) != 1 || len(refused) != 0 {
		t.Fatal(orders, total, refused, err)
	}
	for _, name := range []string{"sent_at", "position", "signal"} {
		if value := orders[0].Get(name); !orders[0].Has(name) || value != nil {
			t.Error(name, value)
		}
	}
	held, err := b.Position(ctx, "5001")
	if err != nil || len(held.Orders) != 1 || len(held.Requests) != 0 || held.SoldFor != nil {
		t.Fatal(held, err)
	}
	if open, err := b.OpenPositions(ctx); err != nil || len(open) != 1 || open[0].Get("sell_refusals") != nil {
		t.Error(open, err)
	}
	if stops, err := b.StopsAtSaxo(ctx, []*pyjson.Object{held.Row}); err != nil || len(stops) != 0 {
		t.Error(stops, err)
	}
	journal, err := b.Journal(ctx, Days{}, 50)
	decided, err2 := b.Decided(ctx, Days{})
	received, err3 := b.Received(ctx, Days{})
	if err != nil || err2 != nil || err3 != nil || len(journal)+len(received) != 0 || decided != 0 {
		t.Error(journal, decided, received, err, err2, err3)
	}
}
