package ledger

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/postgres"
)

// position is a closed one, with its purchase, its sale and its signal as WATA recorded them.
type position struct {
	ID              string
	Direction       *string
	UIC             *int64
	Name            *string
	Paid, Sold      *float64
	Result          *float64
	Reason          *string // why it was sold
	Opened, Closed  *time.Time
	BuySent         *time.Time
	BuyAccepted     *time.Time
	Asked           *float64 // the ask the purchase was sized on
	Signal          *string
	Received        *time.Time
	FirstSale, Sale *time.Time // when the first order to sell it left, and the one Saxo took
	SaleSeen        *float64   // the price the sale was decided on
	SaleReason      *string
}

const positionsSQL = `
SELECT p.position_id, p.action, p.instrument_uic::bigint, p.instrument_name, p.position_open_price, p.position_close_price,
       p.position_total_performance_percent, p.position_close_reason, p.execution_time_open, p.execution_time_close,
       buy.sent_at, buy.accepted_at, asked.price_seen, j.signal_uuid, j.received_timestamp,
       first_sale.requested_at, sale.requested_at, sale.price_seen, sale.reason
FROM turbo_data_position p
LEFT JOIN LATERAL (
    SELECT sent_at, accepted_at FROM order_execution e
    WHERE e.position_id = p.position_id AND e.purpose = 'open' ORDER BY e.sent_at LIMIT 1
) buy ON true
LEFT JOIN LATERAL (
    SELECT price_seen FROM order_request r
    WHERE r.order_id = p.order_id AND r.operation = 'place' AND r.purpose = 'open' AND r.outcome = 'accepted'
    ORDER BY r.requested_at DESC LIMIT 1
) asked ON true
LEFT JOIN LATERAL (
    SELECT signal_uuid, received_timestamp FROM signal_journal s
    WHERE s.position_id = p.position_id ORDER BY s.decided_at LIMIT 1
) j ON true
LEFT JOIN LATERAL (
    SELECT requested_at FROM order_request r
    WHERE r.position_id = p.position_id AND r.operation = 'place' AND r.purpose = 'close'
    ORDER BY r.requested_at LIMIT 1
) first_sale ON true
LEFT JOIN LATERAL (
    SELECT requested_at, price_seen, reason FROM order_request r
    WHERE r.position_id = p.position_id AND r.operation = 'place' AND r.purpose = 'close' AND r.outcome = 'accepted'
    ORDER BY r.requested_at DESC LIMIT 1
) sale ON true
WHERE p.position_status = 'Closed' AND p.execution_time_open >= $1 AND p.execution_time_open < $2
ORDER BY p.execution_time_open`

// moment is when something of a signal happened: its alert fired, or the bar that raised it closed.
type moment struct {
	Signal *string
	At     *time.Time
}

// The alerts' own moment is kept since v0.85.0: a signal of TradingView's is dated from the start of its bar. A signal of
// the engine's was raised as its bar closed.
const (
	alertsSQL = "SELECT signal_uuid, alert_timestamp FROM signal_alert_time WHERE signal_uuid = ANY($1::text[])"
	barsSQL   = "SELECT signal_uuid, bar_closed_at FROM ta_signal WHERE signal_uuid = ANY($1::text[])"
)

// quote is what the price recorder kept of a turbo at a moment asked for under a key.
type quote struct {
	Key      string
	Bid, Ask *float64
}

// quotesSQL asks for the quote standing at each moment, as a backtest reads it: the open of its turbo's bar that begins
// then or within the ten seconds after.
const quotesSQL = `
SELECT q.key, b.bid_open, b.ask_open
FROM unnest($1::text[], $2::int[], $3::timestamptz[]) AS q(key, uic, at)
JOIN price_instrument i ON i.uic = q.uic AND i.role = 'turbo'
JOIN LATERAL (
    SELECT bid_open, ask_open FROM price_bar_10s b
    WHERE b.instrument_id = i.id AND b.ts >= q.at AND b.ts < q.at + interval '10 seconds'
    ORDER BY b.ts LIMIT 1
) b ON true`

// recorded is what the ledger is made of.
type recorded struct {
	positions    []position
	alerts, bars []moment
	quotes       []quote
}

// read reads it for the positions opened from a moment until another. What no service has made the table of yet reads as
// nothing.
func read(ctx context.Context, db *postgres.DB, from, until time.Time) (r recorded, err error) {
	if r.positions, err = postgres.IfMade(postgres.Rows[position](ctx, db, positionsSQL, from, until)); err != nil {
		return r, err
	}
	var signals []string
	for i := range r.positions {
		if signal := r.positions[i].Signal; signal != nil && *signal != "" {
			signals = append(signals, *signal)
		}
	}
	if len(signals) > 0 {
		if r.alerts, err = postgres.IfMade(postgres.Rows[moment](ctx, db, alertsSQL, signals)); err != nil {
			return r, err
		}
		if r.bars, err = postgres.IfMade(postgres.Rows[moment](ctx, db, barsSQL, signals)); err != nil {
			return r, err
		}
	}
	var keys []string
	var turbos []int64
	var moments []time.Time
	for i := range r.positions {
		p := &r.positions[i]
		if p.UIC == nil {
			continue
		}
		for _, asked := range []struct {
			key string
			at  *time.Time
		}{{p.atSignal(), r.raised(p)}, {p.atPurchase(), p.BuySent}} {
			if asked.at != nil {
				keys, turbos, moments = append(keys, asked.key), append(turbos, *p.UIC), append(moments, *asked.at)
			}
		}
	}
	if len(keys) > 0 {
		r.quotes, err = postgres.IfMade(postgres.Rows[quote](ctx, db, quotesSQL, keys, turbos, moments))
	}
	return r, err
}

func (p *position) atSignal() string   { return p.ID + "|signal" }
func (p *position) atPurchase() string { return p.ID + "|buy" }

// raised is when a position's signal was: as its bar closed for the engine's, as its alert fired for TradingView's.
func (r *recorded) raised(p *position) *time.Time {
	if p.Signal == nil {
		return nil
	}
	for _, known := range [][]moment{r.bars, r.alerts} {
		for _, one := range known {
			if one.Signal != nil && *one.Signal == *p.Signal {
				if one.At != nil {
					return one.At
				}
				break
			}
		}
	}
	return nil
}
