// Package calibration measures how long WATA's own orders take and what they cost, on what WATA recorded of them, so that a
// backtest's fills are not assumed: from a signal to the trader's decision, from an order leaving to Saxo's acceptance, the
// price a position was bought and sold at against its turbo's recorded quote, and the orders Saxo refused.
//
// A price is measured twice. Against the quote standing when the order left: but Saxo sends a turbo a new quote about every
// 30 seconds and fills at its live price, so that this is mostly how far the turbo moved since its last quote, which is no
// cost, the position being worth what was paid for it. And, since v0.100.0, against the quote a run prices the order at:
// what the order paid beyond the run's own price, which is what a run has left to add.
package calibration

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/pyjson"
)

// Database answers a question with its rows, an object each. A table that no service has made yet reads as an empty one.
type Database interface {
	Objects(ctx context.Context, sql string, arguments ...any) ([]*pyjson.Object, error)
}

// The signals and the orders come in the order of their moments: what is measured on them is drawn from in that order, and
// two runs of one day must draw the same.
const signalsSQL = `
SELECT signal_timestamp, received_timestamp, decided_at, outcome, position_id
FROM signal_journal
WHERE decided_at >= $1 AND decided_at < $2 AND action IN ('long', 'short')
ORDER BY decided_at, signal_uuid
`

const ordersSQL = `
SELECT e.order_id, e.purpose, e.position_id, e.sent_at, e.accepted_at, e.outcome,
       p.instrument_uic, p.position_open_price, p.position_close_price, p.position_close_reason
FROM order_execution e
LEFT JOIN turbo_data_position p ON p.position_id = e.position_id
WHERE e.sent_at >= $1 AND e.sent_at < $2 AND e.purpose IN ('open', 'close')
ORDER BY e.sent_at, e.order_id
`

// QuotesSQL asks for the quote standing when each order left, as a backtest reads it: the open of its turbo's bar that
// begins at that moment or within the ten seconds after it. It is given the orders' ids, their turbos' UICs and the moments.
const QuotesSQL = `
SELECT q.order_id, b.bid_open AS bid_close, b.ask_open AS ask_close
FROM unnest($1::text[], $2::int[], $3::timestamptz[]) AS q(order_id, uic, at)
JOIN price_instrument i ON i.uic = q.uic AND i.role = 'turbo'
JOIN LATERAL (
    SELECT bid_open, ask_open FROM price_bar_10s b
    WHERE b.instrument_id = i.id AND b.ts >= q.at AND b.ts < q.at + interval '10 seconds'
    ORDER BY b.ts LIMIT 1
) b ON true
`

// barsSQL asks for the turbo's bars around each order's fill, to price it as a run does: those of the 40 seconds before,
// which say whether Saxo had just sent a quote when the order left, and of the 140 after, as long as a run looks for the
// next quote (recorded.NextQuoteWithin) and a little more.
const barsSQL = `
SELECT q.order_id, i.id AS instrument_id, extract(epoch FROM b.ts)::bigint AS ts,
       b.bid_open, b.bid_high, b.bid_low, b.bid_close, b.ask_open, b.ask_close
FROM unnest($1::text[], $2::int[], $3::timestamptz[]) AS q(order_id, uic, at)
JOIN price_instrument i ON i.uic = q.uic AND i.role = 'turbo'
JOIN price_bar_10s b ON b.instrument_id = i.id
    AND b.ts >= q.at - interval '40 seconds' AND b.ts < q.at + interval '140 seconds'
ORDER BY q.order_id, i.id, b.ts
`

const requestsSQL = `
SELECT requested_at, purpose, outcome, error_code
FROM order_request
WHERE requested_at >= $1 AND requested_at < $2 AND operation = 'place'
`

// Rows are what is measured: WATA's signals, orders and requests between two moments, as its services wrote them down, and
// the quotes the price recorder kept around each order.
type Rows struct {
	signals  []signal
	orders   []order
	quotes   map[string]recorded.Quote   // standing when an order left, by its id
	around   map[string]*recorded.Series // the turbo's bars around an order's fill, by its id
	requests []request
}

// signal is one that asked for a position. A moment that is not known is the zero one.
type signal struct {
	at, received, decided time.Time
	position              string // the one it gave, "" for none
}

// What an order was for.
const (
	purchase = "open"
	sale     = "close"
)

// order is one Saxo took. A price that is not known is NaN.
type order struct {
	id, purpose, position string
	sent, accepted        time.Time
	confirmed             bool    // Saxo showed the position open, or closed
	bought, sold          float64 // what its position was
	byTheTrader           bool
}

// filled is when it was: at Saxo's acceptance, which its fill follows within 0.05 seconds.
func (o *order) filled() time.Time {
	if o.accepted.IsZero() {
		return o.sent
	}
	return o.accepted
}

// request is an order asked of Saxo, taken or not.
type request struct {
	at      time.Time
	refused bool
	code    string // Saxo's, of a refusal
}

// Read reads the rows from a moment until another, that one left out.
func Read(ctx context.Context, db Database, from, until time.Time) (*Rows, error) {
	var failed error
	ask := func(sql string, arguments ...any) (rows []*pyjson.Object) {
		if failed == nil {
			rows, failed = db.Objects(ctx, sql, arguments...)
		}
		return rows
	}
	r := &Rows{}
	for _, row := range ask(signalsSQL, from, until) {
		r.signals = append(r.signals, signal{
			at: moment(row, "signal_timestamp"), received: moment(row, "received_timestamp"), decided: moment(row, "decided_at"),
			position: text(row, "position_id"),
		})
	}
	var ids []string
	var turbos []int64
	var left, filled []time.Time
	for _, row := range ask(ordersSQL, from, until) {
		one := order{
			id: text(row, "order_id"), purpose: text(row, "purpose"), position: text(row, "position_id"),
			sent: moment(row, "sent_at"), accepted: moment(row, "accepted_at"), confirmed: text(row, "outcome") == "confirmed",
			bought: price(row, "position_open_price"), sold: price(row, "position_close_price"),
			// A signal, the day's close, the operator. Any other sale is the position monitor's.
			byTheTrader: strings.Contains(text(row, "position_close_reason"), "Explicit Close"),
		}
		r.orders = append(r.orders, one)
		if uic, known := row.Get("instrument_uic").(int64); known && !one.sent.IsZero() {
			ids, turbos = append(ids, one.id), append(turbos, uic)
			left, filled = append(left, one.sent), append(filled, one.filled())
		}
	}
	if len(ids) > 0 {
		r.quotes = make(map[string]recorded.Quote, len(ids))
		for _, row := range ask(QuotesSQL, ids, turbos, left) {
			r.quotes[text(row, "order_id")] = recorded.Quote{Bid: price(row, "bid_close"), Ask: price(row, "ask_close")}
		}
		r.around = around(ask(barsSQL, ids, turbos, filled))
	}
	for _, row := range ask(requestsSQL, from, until) {
		code := text(row, "error_code")
		if code == "" {
			code = "Unknown"
		}
		r.requests = append(r.requests, request{at: moment(row, "requested_at"), refused: text(row, "outcome") == "refused", code: code})
	}
	if failed != nil {
		return nil, failed
	}
	return r, nil
}

// around gives the bars of each order as the series a run reads its quotes from. A UIC the recorder named under two
// instruments gives two sets of bars: the one with the most is the turbo's.
func around(rows []*pyjson.Object) map[string]*recorded.Series {
	named := map[string][]*recorded.Series{}
	for _, row := range rows {
		at, begins := row.Get("ts").(int64)
		bar := recorded.Bar{
			At: at, Open: price(row, "bid_open"), High: price(row, "bid_high"), Low: price(row, "bid_low"), Close: price(row, "bid_close"),
			AskOpen: price(row, "ask_open"), AskClose: price(row, "ask_close"),
		}
		if !begins || math.IsNaN(bar.Open) {
			continue
		}
		id := text(row, "order_id")
		instrument, _ := row.Get("instrument_id").(int64)
		i := slices.IndexFunc(named[id], func(series *recorded.Series) bool { return series.Turbo.ID == instrument })
		if i < 0 {
			i = len(named[id])
			named[id] = append(named[id], &recorded.Series{Turbo: recorded.Turbo{ID: instrument}})
		}
		named[id][i].Bars = append(named[id][i].Bars, bar)
	}
	longest := make(map[string]*recorded.Series, len(named))
	for id, all := range named {
		longest[id] = slices.MaxFunc(all, func(a, b *recorded.Series) int { return cmp.Compare(len(a.Bars), len(b.Bars)) })
	}
	return longest
}

func moment(row *pyjson.Object, column string) time.Time {
	at, _ := row.Get(column).(time.Time)
	return at
}

func text(row *pyjson.Object, column string) string {
	said, _ := row.Get(column).(string)
	return said
}

func price(row *pyjson.Object, column string) float64 {
	if euros, known := row.Get(column).(float64); known {
		return euros
	}
	return math.NaN()
}
