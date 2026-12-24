package book

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	orderColumns = `action, buy_sell, order_id, order_amount, order_type, order_kind, order_time, related_order_id, position_id, instrument_name,
    instrument_symbol, instrument_uic, instrument_price, instrument_currency, order_cost`

	// executionColumns are what became of an order. There is none for those placed before it was kept.
	executionColumns = "purpose, sent_at, accepted_at, confirmed_at, gave_up_at, lookups, outcome, cancel_accepted, detail, recorded_by"
	// placeColumns are the position an order gave, or closed.
	placeColumns = "position_id, position_status, position_amount, position_open_price, position_close_price, position_profit_loss, " +
		"position_total_performance_percent, execution_time_open, execution_time_close, position_close_reason"
	// cameColumns are the signal an order came from, as the trader's journal keeps it.
	cameColumns = "signal_uuid, signal_timestamp, received_timestamp, decided_at"
	// raisedColumns are the same signal as the TA engine keeps it.
	raisedColumns = "id, rule_id, rule_name, mode, bar_time, bar_closed_at, raised_at, sent_at, detail"

	attemptColumns = "request_id, requested_at, answered_at, recorded_by, operation, purpose, position_id, signal_uuid, action, reason, " +
		"instrument_uic, asset_type, instrument_name, instrument_symbol, instrument_currency, buy_sell, amount, order_type, price_seen, outcome, " +
		"order_id, http_status, error_code, error_message"
	// requestColumns are the request and Saxo's answer whole besides, which name the account.
	requestColumns = attemptColumns + ", request_body, response_body"
)

// linked asks for orders with what became of each, its position and its signal. What a sale does not say of its instrument
// is read from the position it closed.
var linked = `SELECT COALESCE(o.action, p.action) AS action,
    o.buy_sell, o.order_id, o.order_amount, o.order_type, o.order_kind, o.order_time, o.related_order_id, o.position_id,
    COALESCE(o.instrument_name, p.instrument_name) AS instrument_name,
    COALESCE(o.instrument_symbol, p.instrument_symbol) AS instrument_symbol,
    COALESCE(o.instrument_uic, p.instrument_uic) AS instrument_uic,
    o.instrument_price,
    COALESCE(o.instrument_currency, p.instrument_currency) AS instrument_currency,
    o.order_cost, ` + columns("e.", executionColumns) + ", " + under("position", "p", placeColumns) + ", " + under("signal", "j", cameColumns) + `
FROM turbo_data_order o
LEFT JOIN order_execution e ON e.order_id = o.order_id
LEFT JOIN turbo_data_position p ON p.position_id = o.position_id
LEFT JOIN (
    SELECT DISTINCT ON (order_id) order_id, ` + cameColumns + `
    FROM signal_journal
    WHERE order_id IS NOT NULL
    ORDER BY order_id, decided_at
) j ON j.order_id = o.order_id `

// under names each column after what it says something of: position__position_id, which apart puts in its place.
func under(what, table, names string) string {
	var named []string
	for name := range strings.SplitSeq(names, ", ") {
		named = append(named, table+"."+name+" AS "+what+"__"+name)
	}
	return strings.Join(named, ", ")
}

// apart takes out of a row what it says of its position and of its signal, null when it has none.
func apart(row *pyjson.Object) *pyjson.Object {
	order, others := &pyjson.Object{}, map[string]*pyjson.Object{"position": {}, "signal": {}}
	known := map[string]bool{}
	for key, value := range row.All() {
		if what, name, is := strings.Cut(key, "__"); is {
			others[what].Set(name, value)
			known[what] = known[what] || value != nil
		} else {
			order.Set(key, value)
		}
	}
	for _, what := range []string{"position", "signal"} {
		if known[what] {
			order.Set(what, others[what])
		} else {
			order.Set(what, nil)
		}
	}
	return order
}

// orders reads those that which selects, o being the table's name, each with all it is linked to. The tables that say so
// are made by the trading services as they first start with the version that writes them: before, orders are read alone.
func (b *Book) orders(ctx context.Context, which string, given ...any) ([]*pyjson.Object, error) {
	rows, err := b.DB.StrictObjects(ctx, linked+which, given...)
	if postgres.NotMade(err) {
		if rows, err = b.DB.StrictObjects(ctx, "SELECT "+orderColumns+" FROM turbo_data_order o "+which, given...); err != nil {
			return nil, err
		}
		for _, row := range rows {
			for name := range strings.SplitSeq(executionColumns, ", ") {
				row.Set(name, nil)
			}
			row.Set("position", nil).Set("signal", nil)
		}
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		rows[i] = apart(row)
	}
	return rows, b.raised(ctx, rows)
}

// raised adds to the signal of each order what the TA engine kept of it, null for one it did not raise, and when its alert
// fired. They are read apart: the engine makes its table as it first runs, and orders have their links without it.
func (b *Book) raised(ctx context.Context, orders []*pyjson.Object) error {
	var signals []*pyjson.Object
	var ids []string
	for _, order := range orders {
		if signal, is := order.Get("signal").(*pyjson.Object); is {
			signals, ids = append(signals, signal), append(ids, text(signal, "signal_uuid"))
		}
	}
	byEngine, err := b.engineRows(ctx, ids)
	if err != nil {
		return err
	}
	alerts, err := b.alerts(ctx, ids)
	if err != nil {
		return err
	}
	for i, signal := range signals {
		var engine any
		if row := byEngine[ids[i]]; row != nil {
			said := row.Clone()
			said.Delete("signal_uuid")
			engine = said
		}
		signal.Set("engine", engine).Set("alert_timestamp", alerts[ids[i]])
	}
	return nil
}

// engineRows are the TA engine's rows of some signals, by the signals' ids: the first of each.
func (b *Book) engineRows(ctx context.Context, signals []string) (map[string]*pyjson.Object, error) {
	if signals = distinct(signals); len(signals) == 0 {
		return nil, nil
	}
	return b.keyed(ctx, "signal_uuid", "SELECT DISTINCT ON (signal_uuid) signal_uuid, "+raisedColumns+`
            FROM ta_signal
            WHERE signal_uuid = ANY($1::text[])
            ORDER BY signal_uuid, id`, signals)
}

// alerts are when the alerts of some signals fired where they were raised, by the signals' ids: on TradingView, or as the
// engine sent them.
func (b *Book) alerts(ctx context.Context, signals []string) (map[string]any, error) {
	if signals = distinct(signals); len(signals) == 0 {
		return nil, nil
	}
	rows, err := b.DB.Objects(ctx, "SELECT signal_uuid, alert_timestamp FROM signal_alert_time WHERE signal_uuid = ANY($1::text[])", signals)
	fired := make(map[string]any, len(rows))
	for _, row := range rows {
		fired[text(row, "signal_uuid")] = row.Get("alert_timestamp")
	}
	return fired, err
}

// distinct are some ids, each once, in order, without those that are not known.
func distinct(ids []string) []string {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" })
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Orders are those of some days, the last one first, and how many there were in all; with the runs of requests that Saxo
// did not take.
func (b *Book) Orders(ctx context.Context, days Days, most int) (orders []*pyjson.Object, total int64, refusals []*pyjson.Object, err error) {
	var which clauses
	which.within("o.order_time", days, b.Zone)
	if total, err = b.count(ctx, "turbo_data_order o "+which.where(), which.given...); err != nil {
		return nil, 0, nil, err
	}
	if orders, err = b.orders(ctx, fmt.Sprintf("%s ORDER BY o.order_time DESC NULLS LAST, o.order_id DESC LIMIT %d", which.where(),
		min(max(most, 1), mostRows)), which.given...); err != nil {
		return nil, 0, nil, err
	}
	requests, err := b.requests(ctx, days, requestColumns)
	if err != nil {
		return nil, 0, nil, err
	}
	attach(orders, requests)
	refusals = Refusals(requests)
	return orders, total, refusals, b.explain(ctx, refusals)
}

// Attempts are the requests sent to Saxo's orders on some days, the last ones, the first one first, without their bodies.
func (b *Book) Attempts(ctx context.Context, days Days) ([]*pyjson.Object, error) {
	return b.requests(ctx, days, attemptColumns)
}

func (b *Book) requests(ctx context.Context, days Days, read string) ([]*pyjson.Object, error) {
	var which clauses
	which.within("requested_at", days, b.Zone)
	rows, err := b.DB.Objects(ctx, fmt.Sprintf("SELECT %s FROM order_request %s ORDER BY requested_at DESC NULLS LAST, request_id DESC LIMIT %d",
		read, which.where(), mostReplayed), which.given...)
	slices.Reverse(rows)
	return rows, err
}

// explain adds to each run of refusals its position as it is now, or the signal behind it with what became of it.
func (b *Book) explain(ctx context.Context, runs []*pyjson.Object) error {
	var positions, signals []string
	for _, run := range runs {
		positions, signals = append(positions, text(run, "position_id")), append(signals, text(run, "signal_uuid"))
	}
	sold, bought := map[string]*pyjson.Object{}, map[string]*pyjson.Object{}
	var err error
	if ids := distinct(positions); len(ids) > 0 {
		if sold, err = b.keyed(ctx, "position_id", "SELECT "+placeColumns+" FROM turbo_data_position WHERE position_id = ANY($1::text[])", ids); err != nil {
			return err
		}
	}
	if ids := distinct(signals); len(ids) > 0 {
		if bought, err = b.keyed(ctx, "signal_uuid", "SELECT "+cameColumns+", outcome, reason FROM signal_journal WHERE signal_uuid = ANY($1::text[])", ids); err != nil {
			return err
		}
	}
	for i, run := range runs {
		run.Set("position", pyjson.ObjectOrNull(sold[positions[i]])).Set("signal", pyjson.ObjectOrNull(bought[signals[i]]))
	}
	return nil
}
