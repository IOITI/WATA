package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// The orders: each one Saxo took, what became of it, and every request made to Saxo's order endpoint with its answer.
// The services write them in the background and nothing trades on them, but for the reasons of the sales and the
// purchases, read below.

// Order is an order Saxo took.
type Order struct {
	ID         string
	Direction  string // long or short, the position's
	Side       string // Buy or Sell
	Kind       string // main for a purchase, close for a sale
	Type       string // Market
	Amount     *int
	SentAt     time.Time
	PositionID string // the one it gave, or closed
	Instrument Instrument
	Price      *float64 // the one it was decided on: the ask, or the bid
	Cost       *float64 // what Saxo said a purchase would cost beside
}

// RecordOrder writes an order's row. One that has its row keeps it as it is.
func (db *DB) RecordOrder(ctx context.Context, o Order) error {
	_, err := db.exec(ctx, `
            INSERT INTO turbo_data_order
                (action, buy_sell, order_id, order_amount, order_type, order_kind,
                 order_time, related_order_id, position_id, instrument_name,
                 instrument_symbol, instrument_uic, instrument_price,
                 instrument_currency, order_cost)
            VALUES ($1,$2,$3,$4,$5,$6,$7,'{}',$8,$9,$10,$11,$12,$13,$14)
            ON CONFLICT (order_id) DO NOTHING
            `, orNull(o.Direction), orNull(o.Side), o.ID, o.Amount, orNull(o.Type), orNull(o.Kind), orNever(o.SentAt), orNull(o.PositionID),
		o.Instrument.Name, o.Instrument.Symbol, o.Instrument.UIC, o.Price, o.Instrument.Currency, o.Cost)
	return err
}

// OrderExecution is what became of an order, by the clock of the service that sent it.
type OrderExecution struct {
	OrderID        string
	Purpose        string // open, close or stop
	PositionID     string
	SentAt         time.Time
	AcceptedAt     time.Time // Saxo gave its id
	ConfirmedAt    time.Time // Saxo showed the position open, or closed
	GaveUpAt       time.Time // it never did
	Lookups        int       // how many times it was looked for
	Outcome        string    // confirmed, gave_up or error; "" while it is not known
	CancelAccepted *bool     // whether Saxo cancelled it, when it was asked
	Detail         string
	RecordedBy     string // the service
}

// RecordExecution keeps what is known of an order. It is written twice, once Saxo has it and once its outcome is known,
// both in the background: they may arrive in either order, so a row that has its outcome is never changed.
func (db *DB) RecordExecution(ctx context.Context, e OrderExecution) error {
	_, err := db.exec(ctx, `
            INSERT INTO order_execution
                (order_id, purpose, position_id, sent_at, accepted_at, confirmed_at,
                 gave_up_at, lookups, outcome, cancel_accepted, detail, recorded_by)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
            ON CONFLICT (order_id) DO UPDATE SET
                position_id = EXCLUDED.position_id,
                confirmed_at = EXCLUDED.confirmed_at,
                gave_up_at = EXCLUDED.gave_up_at,
                lookups = EXCLUDED.lookups,
                outcome = EXCLUDED.outcome,
                cancel_accepted = EXCLUDED.cancel_accepted,
                detail = EXCLUDED.detail
            WHERE order_execution.outcome IS NULL
            `, e.OrderID, orNull(e.Purpose), orNull(e.PositionID), orNever(e.SentAt), orNever(e.AcceptedAt), orNever(e.ConfirmedAt),
		orNever(e.GaveUpAt), e.Lookups, orNull(e.Outcome), e.CancelAccepted, orNull(e.Detail), orNull(e.RecordedBy))
	return err
}

// NotSent is the code of a request that never left: no order of it is at Saxo, nor may come.
const NotSent = "NotSent"

// OrderRequest is a request made to Saxo's order endpoint and its answer, by the clock of the service that made it.
type OrderRequest struct {
	ID           string // the service's own
	RequestedAt  time.Time
	AnsweredAt   time.Time
	RecordedBy   string // the service
	Operation    string // place or cancel
	Purpose      string // open, close or stop
	PositionID   string // the one being sold, or given a stop
	SignalUUID   string // the signal behind a purchase
	Direction    string // long or short
	Reason       string // why WATA made it
	Instrument   Instrument
	AssetType    string
	Side         string // Buy or Sell
	Amount       *float64
	OrderType    string
	PriceSeen    *float64 // the ask or the bid it was decided on
	Outcome      string   // accepted, refused, no_answer or error
	OrderID      string   // the one Saxo gave, or those to cancel
	HTTPStatus   *int
	ErrorCode    *string // Saxo's, or NotSent
	ErrorMessage string
	Body, Answer *string // cut to what is kept
}

// RecordRequest keeps a request once its answer is known, which nothing then changes. A purchase is kept as it leaves too,
// without an answer (AnsweredAt), so that one whose answer nobody was there to read is known all the same: the two may be
// written in either order.
func (db *DB) RecordRequest(ctx context.Context, r OrderRequest) error {
	_, err := db.exec(ctx, `
            INSERT INTO order_request
                (request_id, requested_at, answered_at, recorded_by, operation, purpose, position_id,
                 signal_uuid, action, reason, instrument_uic, asset_type, instrument_name, instrument_symbol,
                 instrument_currency, buy_sell, amount, order_type, price_seen, outcome, order_id,
                 http_status, error_code, error_message, request_body, response_body)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26)
            ON CONFLICT (request_id) DO UPDATE SET
                answered_at = EXCLUDED.answered_at,
                outcome = EXCLUDED.outcome,
                order_id = EXCLUDED.order_id,
                http_status = EXCLUDED.http_status,
                error_code = EXCLUDED.error_code,
                error_message = EXCLUDED.error_message,
                response_body = EXCLUDED.response_body
            WHERE order_request.answered_at IS NULL AND EXCLUDED.answered_at IS NOT NULL
            `, r.ID, orNever(r.RequestedAt), orNever(r.AnsweredAt), orNull(r.RecordedBy), orNull(r.Operation), orNull(r.Purpose), orNull(r.PositionID),
		orNull(r.SignalUUID), orNull(r.Direction), orNull(r.Reason), r.Instrument.UIC, orNull(r.AssetType), r.Instrument.Name, r.Instrument.Symbol,
		r.Instrument.Currency, orNull(r.Side), r.Amount, orNull(r.OrderType), r.PriceSeen, orNull(r.Outcome), orNull(r.OrderID),
		r.HTTPStatus, r.ErrorCode, orNull(r.ErrorMessage), r.Body, r.Answer)
	return err
}

// SaleReasons are why WATA sold each of the positions, by their ids: the reason of the last sale Saxo accepted. One it did
// not sell is not there.
func (db *DB) SaleReasons(ctx context.Context, positionIDs []string) (map[string]string, error) {
	if len(positionIDs) == 0 {
		return map[string]string{}, nil
	}
	type sale struct{ position, reason string }
	rows, err := all(ctx, db, func(row pgx.CollectableRow) (s sale, err error) {
		err = row.Scan(&s.position, (*orNull)(&s.reason))
		return s, err
	}, `
            SELECT DISTINCT ON (position_id) position_id, reason
            FROM order_request
            WHERE purpose = 'close' AND outcome = 'accepted' AND position_id = ANY($1::text[])
            ORDER BY position_id, requested_at DESC
            `, positionIDs)
	reasons := map[string]string{}
	for _, one := range rows {
		if one.reason != "" {
			reasons[one.position] = one.reason
		}
	}
	return reasons, err
}

// Purchase is what an order bought: which way, for which signal, and when it was sent.
type Purchase struct {
	Direction, SignalUUID string
	RequestedAt           time.Time
}

// Unanswered is a purchase that Saxo may have made without WATA being told: no answer came, or one that does not say.
type Unanswered struct {
	ID string // the request's
	Purchase
	UIC    int
	Amount float64
}

// UnansweredPurchases are those sent since a moment, in their order.
func (db *DB) UnansweredPurchases(ctx context.Context, since time.Time) ([]Unanswered, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (u Unanswered, err error) {
		err = row.Scan(&u.ID, (*orNull)(&u.Direction), (*orNull)(&u.SignalUUID), &u.RequestedAt, &u.UIC, &u.Amount)
		return u, err
	}, `
            SELECT request_id, action, signal_uuid, requested_at, instrument_uic, amount
            FROM order_request
            WHERE purpose = 'open' AND operation = 'place' AND requested_at >= $1
              AND instrument_uic IS NOT NULL AND amount IS NOT NULL
              AND (outcome IN ('no_answer', 'error') OR (outcome = 'refused' AND http_status >= 500))
              AND error_code IS DISTINCT FROM '`+NotSent+`'
            ORDER BY requested_at, request_id
            `, since)
}

// Purchases are those of the orders that WATA sent to buy and Saxo accepted, by the orders' ids: what a position Saxo lists
// was bought for.
func (db *DB) Purchases(ctx context.Context, orderIDs []string) (map[string]Purchase, error) {
	if len(orderIDs) == 0 {
		return map[string]Purchase{}, nil
	}
	type bought struct {
		order string
		Purchase
	}
	rows, err := all(ctx, db, func(row pgx.CollectableRow) (b bought, err error) {
		err = row.Scan(&b.order, (*orNull)(&b.Direction), (*orNull)(&b.SignalUUID), (*orNever)(&b.RequestedAt))
		return b, err
	}, `
            SELECT order_id, action, signal_uuid, requested_at
            FROM order_request
            WHERE purpose = 'open' AND outcome = 'accepted' AND order_id = ANY($1::text[])
            `, orderIDs)
	purchases := map[string]Purchase{}
	for _, one := range rows {
		purchases[one.order] = one.Purchase
	}
	return purchases, err
}
