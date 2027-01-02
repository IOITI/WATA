package book

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// The states of a position.
const (
	Open   = "Open"
	Closed = "Closed"
)

// worst is the lowest result a position reached, kept in a table of its own since v0.48.0. It is read in a query on
// turbo_data_position under its own name.
const worst = `(SELECT worst_percent FROM position_worst WHERE position_worst.position_id = turbo_data_position.position_id) AS position_min_performance_percent`

const positionColumns = `action, position_id, position_amount, position_open_price, position_close_price, position_close_reason, position_profit_loss,
    position_total_open_price, position_total_close_price, position_total_performance_percent, position_max_performance_percent, ` + worst + `,
    position_status, position_kind, execution_time_open, execution_time_close, order_id, related_order_id, instrument_name, instrument_symbol,
    instrument_uic, instrument_currency`

// changed is when a position last did: its close, or its opening while it is open.
const changed = "COALESCE(execution_time_close, execution_time_open)"

// Sorts are what the positions may be sorted by, as their rows name it. They are written into the query: nothing else may be.
var Sorts = []string{
	"instrument_name", "action", "position_amount", "position_open_price", "position_close_price", "position_close_reason",
	"position_profit_loss", "position_total_performance_percent", "position_max_performance_percent", "position_min_performance_percent",
	"position_status", "execution_time_open", "execution_time_close",
}

// Asked says which positions are listed, and how.
type Asked struct {
	Status string // Open or Closed, "" for both
	Days
	Words         string   // looked for in the instrument's name and symbol, and in the ids of the position and of its orders
	Directions    []string // none for all
	Sort          string   // one of Sorts; "" for the last changed first
	Ascending     bool     // of Sort alone
	Limit, Offset int
}

// Positions lists a page of them, and counts all those that are asked for.
func (b *Book) Positions(ctx context.Context, asked Asked) (positions []*pyjson.Object, total int64, err error) {
	var which clauses
	which.within(changed, asked.Days, b.Zone)
	if asked.Status != "" {
		which.add("position_status = %s", which.give(asked.Status))
	}
	if words := pytext.Strip(asked.Words); words != "" {
		// Its place in the text and not a pattern: a % that is typed is looked for as it is.
		looked, places := which.give(pytext.Lower(words)), make([]string, 0, 5)
		for _, column := range []string{"instrument_name", "instrument_symbol", "position_id", "order_id", "related_order_id"} {
			places = append(places, fmt.Sprintf("strpos(lower(COALESCE(%s::text, '')), %s) > 0", column, looked))
		}
		which.add("(%s)", strings.Join(places, " OR "))
	}
	if len(asked.Directions) > 0 {
		which.add("action = ANY(%s::text[])", which.give(asked.Directions))
	}
	order := changed + " DESC NULLS LAST, position_id DESC"
	if asked.Sort != "" {
		if !slices.Contains(Sorts, asked.Sort) {
			return nil, 0, fmt.Errorf("positions are not sorted by %s", pytext.Repr(asked.Sort))
		}
		way := "DESC"
		if asked.Ascending {
			way = "ASC"
		}
		order = asked.Sort + " " + way + " NULLS LAST, position_id DESC" // the ones without a value last, either way
	}
	if total, err = b.count(ctx, "turbo_data_position "+which.where(), which.given...); err != nil {
		return nil, 0, err
	}
	positions, err = b.DB.StrictObjects(ctx, fmt.Sprintf("SELECT %s FROM turbo_data_position %s ORDER BY %s LIMIT %d OFFSET %d",
		positionColumns, which.where(), order, min(max(asked.Limit, 1), mostRows), max(asked.Offset, 0)), which.given...)
	return positions, total, err
}

func (b *Book) count(ctx context.Context, of string, given ...any) (int64, error) {
	counted, err := postgres.Rows[struct{ Total int64 }](ctx, b.DB, "SELECT COUNT(*) FROM "+of, given...)
	if err != nil {
		return 0, err
	}
	return counted[0].Total, nil
}

// OpenPositions are those held now, each with the value the position monitor last saw of it, and what Saxo did not take of
// its sales.
func (b *Book) OpenPositions(ctx context.Context) ([]*pyjson.Object, error) {
	positions, _, err := b.Positions(ctx, Asked{Status: Open, Limit: 500})
	if err != nil || len(positions) == 0 {
		return positions, err
	}
	ids := make([]string, len(positions))
	for i, position := range positions {
		ids[i] = text(position, "position_id")
	}
	live, err := b.keyed(ctx, "position_id", "SELECT position_id, bid, performance_percent, observed_at FROM position_live_value")
	if err != nil {
		return nil, err
	}
	refused, err := b.keyed(ctx, "position_id", `
            SELECT position_id,
                   COUNT(*) AS count,
                   MIN(requested_at) AS first_at,
                   MAX(requested_at) AS last_at,
                   (ARRAY_AGG(outcome ORDER BY requested_at DESC))[1] AS outcome,
                   (ARRAY_AGG(http_status ORDER BY requested_at DESC))[1] AS http_status,
                   (ARRAY_AGG(error_code ORDER BY requested_at DESC))[1] AS error_code,
                   (ARRAY_AGG(error_message ORDER BY requested_at DESC))[1] AS error_message
            FROM order_request
            WHERE position_id = ANY($1::text[])
              AND operation = 'place' AND purpose = 'close' AND outcome <> 'accepted'
            GROUP BY position_id
            `, ids)
	if err != nil {
		return nil, err
	}
	for i, position := range positions {
		value := live[ids[i]]
		position.Set("live_bid", value.Get("bid")).Set("live_performance_percent", value.Get("performance_percent")).
			Set("live_observed_at", value.Get("observed_at")).Set("sell_refusals", pyjson.ObjectOrNull(refused[ids[i]]))
	}
	return positions, nil
}

// StopsAtSaxo are the prices of the stops that rest at Saxo under some positions, by the positions' ids: the last one Saxo took
// of each, unless it took it back since.
func (b *Book) StopsAtSaxo(ctx context.Context, positions []*pyjson.Object) (map[string]float64, error) {
	ids := make([]string, len(positions))
	for i, position := range positions {
		ids[i] = text(position, "position_id")
	}
	rows, err := b.keyed(ctx, "position_id", `
            SELECT DISTINCT ON (s.position_id) s.position_id, s.price_seen
            FROM order_request s
            WHERE s.position_id = ANY($1::text[]) AND s.operation = 'place' AND s.purpose = 'stop' AND s.outcome = 'accepted'
              AND NOT EXISTS (
                  SELECT 1 FROM order_request c
                  WHERE c.operation = 'cancel' AND c.outcome = 'accepted' AND c.position_id = s.position_id
                    AND s.order_id = ANY(string_to_array(c.order_id, ',')))
            ORDER BY s.position_id, s.requested_at DESC
            `, ids)
	stops := map[string]float64{}
	for id, row := range rows {
		if price, known := pyjson.Number(row.Get("price_seen")); known {
			stops[id] = price
		}
	}
	return stops, err
}

// keyed reads the rows of a table that may not be made yet, by the text of one of their columns. The last of those that have
// the same is kept.
func (b *Book) keyed(ctx context.Context, by, sql string, given ...any) (map[string]*pyjson.Object, error) {
	rows, err := b.DB.Objects(ctx, sql, given...)
	found := make(map[string]*pyjson.Object, len(rows))
	for _, row := range rows {
		found[text(row, by)] = row
	}
	return found, err
}

// text is what a row holds in a column of text, "" when it is null.
func text(row *pyjson.Object, column string) string {
	held, _ := row.Get(column).(string)
	return held
}

// at is the moment a row holds, the zero one when it is null.
func at(row *pyjson.Object, column string) time.Time {
	held, _ := row.Get(column).(time.Time)
	return held
}

// Position is one, with all that was written of it.
type Position struct {
	Row           *pyjson.Object
	Orders        []*pyjson.Object // that opened it or closed it, the first one first, each with its requests to Saxo
	Requests      []*pyjson.Object // the last ones about it, the first one first
	RequestsTotal int64
	SoldFor       *pyjson.Object // the signal the trader sold it for, if it did
}

// Object is how the pages read it.
func (p *Position) Object() *pyjson.Object {
	return pyjson.Obj("position", p.Row, "orders", p.Orders, "requests", p.Requests, "requests_total", p.RequestsTotal, "closing_signal", pyjson.ObjectOrNull(p.SoldFor))
}

// WithoutBodies leaves out what was sent to Saxo and what it answered, whole: they name the account.
func (p *Position) WithoutBodies() *Position {
	for _, request := range p.Requests { // the orders hold the same ones
		request.Delete("request_body")
		request.Delete("response_body")
	}
	return p
}

// Position reads one by its id, nil when there is none.
func (b *Book) Position(ctx context.Context, id string) (*Position, error) {
	row, err := b.first(b.DB.StrictObjects(ctx, "SELECT "+positionColumns+" FROM turbo_data_position WHERE position_id = $1", id))
	if row == nil {
		return nil, err
	}
	p := &Position{Row: row}
	related := row.List("related_order_id")
	if p.Orders, err = b.orders(ctx, `
            WHERE o.position_id = $1 OR o.order_id = $2 OR o.order_id = ANY($3::text[])
            ORDER BY o.order_time ASC NULLS LAST, o.order_id ASC`, id, row.Get("order_id"), texts(related)); err != nil {
		return nil, err
	}
	if p.SoldFor, err = b.soldFor(ctx, id); err != nil {
		return nil, err
	}
	// Every request about it: its sales, the stops and the cancellations on it, and the purchase that opened it.
	const about = "order_request WHERE position_id = $1 OR order_id = $2"
	if p.Requests, err = b.DB.Objects(ctx, fmt.Sprintf("SELECT %s FROM %s ORDER BY requested_at DESC NULLS LAST, request_id DESC LIMIT %d",
		requestColumns, about, mostRequests), id, row.Get("order_id")); err != nil {
		return nil, err
	}
	slices.Reverse(p.Requests)
	if p.RequestsTotal = int64(len(p.Requests)); p.RequestsTotal >= mostRequests {
		if p.RequestsTotal, err = b.count(ctx, about, id, row.Get("order_id")); err != nil {
			return nil, err
		}
	}
	attach(p.Orders, p.Requests)
	return p, nil
}

func (b *Book) first(rows []*pyjson.Object, err error) (*pyjson.Object, error) {
	if len(rows) == 0 {
		return nil, err
	}
	return rows[0], err
}

func texts(values []any) []string {
	found := make([]string, 0, len(values))
	for _, value := range values {
		if one, is := value.(string); is {
			found = append(found, one)
		}
	}
	return found
}

// Drawn is what a position is drawn on: the turbo it was bought on, as the price recorder knows it, and the signal that
// opened it.
type Drawn struct {
	Instrument     *int64 // the recorder's own id of the turbo, the last it gave this UIC; nil when it did not record it
	Opened, Closed *time.Time
	Signal         *pyjson.Object
}

// Drawn reads it for a position, nil when there is none of this id.
func (b *Book) Drawn(ctx context.Context, id string) (*Drawn, error) {
	type position struct {
		UIC            *int64
		Opened, Closed *time.Time
	}
	found, err := postgres.Rows[position](ctx, b.DB,
		"SELECT instrument_uic::bigint, execution_time_open, execution_time_close FROM turbo_data_position WHERE position_id = $1", id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	drawn := &Drawn{Opened: found[0].Opened, Closed: found[0].Closed}
	if uic := found[0].UIC; uic != nil {
		type instrument struct{ ID int64 }
		known, err := postgres.IfMade(postgres.Rows[instrument](ctx, b.DB,
			"SELECT id::bigint FROM price_instrument WHERE uic = $1 ORDER BY last_seen_at DESC NULLS LAST, id DESC LIMIT 1", *uic))
		if err != nil {
			return nil, err
		}
		if len(known) > 0 {
			drawn.Instrument = &known[0].ID
		}
	}
	drawn.Signal, err = b.first(b.DB.Objects(ctx, `
            SELECT action, signal_timestamp, received_timestamp, decided_at FROM signal_journal
            WHERE position_id = $1 ORDER BY decided_at ASC NULLS LAST LIMIT 1`, id))
	return drawn, err
}

// ClosedPositions are those opened on these days and closed since, the first one first, with what each was bought and sold at.
func (b *Book) ClosedPositions(ctx context.Context, days Days) ([]*pyjson.Object, error) {
	which := clauses{all: []string{"position_status = 'Closed'", "execution_time_open IS NOT NULL", "execution_time_close IS NOT NULL"}}
	which.within("execution_time_open", days, b.Zone)
	return b.DB.StrictObjects(ctx, fmt.Sprintf(`
            SELECT position_id, action, execution_time_open, execution_time_close,
                   position_open_price, position_close_price, position_total_performance_percent,
                   position_max_performance_percent, %s, position_close_reason,
                   instrument_name, instrument_uic
            FROM turbo_data_position
            %s
            ORDER BY execution_time_open ASC, position_id ASC
            LIMIT %d`, worst, which.where(), mostReplayed), which.given...)
}
