package book

import (
	"context"
	"fmt"
	"slices"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	journalColumns = "signal_uuid, action, indice, confidence, signal_timestamp, received_timestamp, decided_at, outcome, reason, position_id, order_id"
	// signalColumns are those of a signal the TA engine raised.
	signalColumns = "id, rule_id, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at, alert_key, alert_title, " +
		"alert_message, action, indice, confidence, mode, raised_at, outcome, sent_at, http_status, signal_uuid, detail"
	runColumns = "tick_at, started_at, ended_at, done_at, bar_closed_at, outcome, milliseconds"

	// theTraders are the sales that the trader sent itself. It handles one signal at a time, so that those it sent between
	// a signal's reception and its journal row were for that signal; the position monitor's are its own.
	theTraders = "recorded_by = 'trader' AND purpose = 'close'"
)

// Journal is what the trader did with each signal it received on some days, the last one first, a page at most.
func (b *Book) Journal(ctx context.Context, days Days, most int) ([]*pyjson.Object, error) {
	var which clauses
	which.within("decided_at", days, b.Zone)
	return b.DB.Objects(ctx, fmt.Sprintf("SELECT %s FROM signal_journal %s ORDER BY decided_at DESC NULLS LAST, signal_uuid DESC LIMIT %d",
		journalColumns, which.where(), min(max(most, 1), mostRows)), which.given...)
}

// Decided is how many signals the trader dealt with on some days, of which Journal lists the last ones.
func (b *Book) Decided(ctx context.Context, days Days) (int64, error) {
	var which clauses
	which.within("decided_at", days, b.Zone)
	total, err := b.count(ctx, "signal_journal "+which.where(), which.given...)
	if postgres.NotMade(err) {
		return 0, nil
	}
	return total, err
}

// Received are the signals the trader dealt with on some days, the first one first: what a backtest trades again.
func (b *Book) Received(ctx context.Context, days Days) ([]*pyjson.Object, error) {
	var which clauses
	which.within("decided_at", days, b.Zone)
	return b.DB.Objects(ctx, fmt.Sprintf(`
            SELECT signal_uuid, action, indice, confidence, signal_timestamp, received_timestamp, decided_at, outcome, reason, position_id
            FROM signal_journal %s
            ORDER BY decided_at ASC NULLS LAST, signal_uuid ASC
            LIMIT %d`, which.where(), mostReplayed), which.given...)
}

// soldFor is the signal the trader sold a position for: the one it was handling as it sent the sale that Saxo took. There
// is none for a sale of the position monitor's.
func (b *Book) soldFor(ctx context.Context, position string) (*pyjson.Object, error) {
	signal, err := b.DB.Object(ctx, "SELECT "+columns("j.", journalColumns)+`
            FROM signal_journal j
            JOIN order_request q ON q.requested_at BETWEEN j.received_timestamp AND j.decided_at
            WHERE q.position_id = $1 AND q.recorded_by = 'trader' AND q.purpose = 'close' AND q.outcome = 'accepted'
            ORDER BY q.requested_at DESC, j.decided_at ASC
            LIMIT 1`, position)
	id := text(signal, "signal_uuid")
	if err != nil || id == "" {
		return nil, err
	}
	raised, err := b.engineRows(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	engine := raised[id]
	return signal.Set("rule_id", engine.Get("rule_id")).Set("rule_name", engine.Get("rule_name")).Set("ta_signal_id", engine.Get("id")), nil
}

// Way is a signal's, to WATA and through it: what each service wrote of it. What it left no trace of is nil.
type Way struct {
	Engine   *pyjson.Object   // the TA engine's row of it, when it raised it
	Run      *pyjson.Object   // the rule's run that raised it, for as long as the engine keeps its runs
	Journal  *pyjson.Object   // the trader's row
	Orders   []*pyjson.Object // the one it gave
	Requests []*pyjson.Object // to Saxo, for it
	Sold     []*pyjson.Object // what the trader sold as it handled it: the other side before a purchase, or what it closed
}

// Way reads a signal's.
func (b *Book) Way(ctx context.Context, signal Signal) (*Way, error) {
	way := &Way{Orders: []*pyjson.Object{}, Requests: []*pyjson.Object{}, Sold: []*pyjson.Object{}}
	id, err := signal.ID, error(nil)
	if signal.Row != 0 {
		if way.Engine, err = b.DB.Object(ctx, "SELECT "+signalColumns+" FROM ta_signal WHERE id = $1", signal.Row); err != nil {
			return nil, err
		}
		id = text(way.Engine, "signal_uuid")
	} else if way.Engine, err = b.DB.Object(ctx, "SELECT "+signalColumns+" FROM ta_signal WHERE signal_uuid = $1 ORDER BY id LIMIT 1", id); err != nil {
		return nil, err
	}
	if raised := at(way.Engine, "raised_at"); !raised.IsZero() {
		if way.Run, err = b.DB.Object(ctx, "SELECT "+runColumns+" FROM ta_rule_run WHERE rule_id = $1 AND tick_at = $2", way.Engine.Get("rule_id"), raised); err != nil {
			return nil, err
		}
	}
	if id == "" {
		return way, nil
	}
	if way.Journal, err = b.DB.Object(ctx, "SELECT "+journalColumns+" FROM signal_journal WHERE signal_uuid = $1", id); err != nil {
		return nil, err
	}
	if way.Journal != nil {
		alerts, err := b.alerts(ctx, []string{id})
		if err != nil {
			return nil, err
		}
		way.Journal.Set("alert_timestamp", alerts[id])
		if order := text(way.Journal, "order_id"); order != "" {
			if way.Orders, err = b.orders(ctx, "WHERE o.order_id = $1", order); err != nil {
				return nil, err
			}
		}
	}
	if way.Requests, err = b.DB.Objects(ctx, fmt.Sprintf("SELECT %s FROM order_request WHERE signal_uuid = $1 ORDER BY requested_at ASC NULLS LAST, request_id ASC LIMIT %d",
		attemptColumns, mostRequests), id); err != nil {
		return nil, err
	}
	way.Sold, err = b.soldWhile(ctx, way.Journal)
	return way, err
}

// soldWhile are the sales the trader asked of Saxo as it handled a signal, by position, each with its order once Saxo took
// it.
func (b *Book) soldWhile(ctx context.Context, journal *pyjson.Object) ([]*pyjson.Object, error) {
	from, until := at(journal, "received_timestamp"), at(journal, "decided_at")
	if from.IsZero() || until.IsZero() {
		return nil, nil
	}
	requests, err := b.DB.Objects(ctx, fmt.Sprintf(`
            SELECT %s FROM order_request
            WHERE %s AND requested_at BETWEEN $1 AND $2
            ORDER BY requested_at ASC, request_id ASC
            LIMIT %d`, attemptColumns, theTraders, mostRequests), from, until)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, request := range requests {
		ids = append(ids, text(request, "order_id"))
	}
	var orders []*pyjson.Object
	if ids = distinct(ids); len(ids) > 0 {
		if orders, err = b.orders(ctx, "WHERE o.order_id = ANY($1::text[]) ORDER BY o.order_time ASC NULLS LAST, o.order_id ASC", ids); err != nil {
			return nil, err
		}
	}
	var positions []string
	attempts := map[string][]*pyjson.Object{}
	for _, request := range requests {
		position := text(request, "position_id")
		if _, known := attempts[position]; !known {
			positions = append(positions, position)
		}
		attempts[position] = append(attempts[position], request)
	}
	sales := make([]*pyjson.Object, len(positions))
	for i, position := range positions {
		own := attempts[position]
		sale := pyjson.Obj("position_id", own[0].Get("position_id"), "requests", own, "order", nil)
		taken := slices.IndexFunc(orders, func(order *pyjson.Object) bool { return len(ofOrder(own, text(order, "order_id"))) > 0 })
		if taken >= 0 {
			order := orders[taken]
			sale.Set("order", order.Set("requests", ofOrder(own, text(order, "order_id"))))
		}
		sales[i] = sale
	}
	return sales, nil
}

// ofOrder are the requests that gave an order.
func ofOrder(requests []*pyjson.Object, id string) (own []*pyjson.Object) {
	for _, request := range requests {
		if id != "" && text(request, "order_id") == id {
			own = append(own, request)
		}
	}
	return own
}
