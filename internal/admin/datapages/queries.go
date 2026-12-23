package datapages

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// The queries of the Data pages, on the tables of the price recorder and of the Capital.com feed. A table not made yet, as
// before the service that makes it first started, reads as empty.

const instrumentColumns = "i.id, i.uic, i.asset_type, i.symbol, i.description, i.currency, i.role, i.indice, " +
	"i.underlying_uic, i.direction, i.barrier, i.issuer"

// The tables of ten-second bars a chart can be read from: a request chooses between these names, it never writes one into a
// statement.
var barTables = map[string]string{"saxo": "price_bar_10s", "capital": "capital_bar_10s"}

type queries struct {
	db   *postgres.DB
	zone string
}

func (q queries) recorderStatus(ctx context.Context) (*pyjson.Object, error) {
	return q.db.Object(ctx, "SELECT ts, feed_ok, instruments, bars FROM price_recorder_coverage ORDER BY ts DESC LIMIT 1")
}

// priceAssets are the recorded instruments that still have bars: all of them, those in the recording set since a moment,
// or one.
func (q queries) priceAssets(ctx context.Context, limit int, since *time.Time, id *int64) ([]*pyjson.Object, error) {
	seen, given := "", []any{limit}
	if id != nil {
		seen, given = "WHERE i.id = $2", append(given, *id)
	} else if since != nil {
		seen, given = "WHERE i.last_seen_at >= $2", append(given, *since)
	}
	return q.db.Objects(ctx, fmt.Sprintf(`
            SELECT %s, i.first_seen_at, i.last_seen_at,
                   extract(epoch FROM first_bar.ts)::bigint AS first_t,
                   extract(epoch FROM last_bar.ts)::bigint AS last_t,
                   last_bar.bid_close AS last_bid, last_bar.ask_close AS last_ask
            FROM price_instrument i
            CROSS JOIN LATERAL (
                SELECT b.ts, b.bid_close, b.ask_close FROM price_bar_10s b
                WHERE b.instrument_id = i.id
                  AND b.ts >= i.first_seen_at - interval '1 day'
                  AND b.ts < i.last_seen_at + interval '1 day'
                ORDER BY b.ts DESC
                LIMIT 1
            ) last_bar
            CROSS JOIN LATERAL (
                SELECT b.ts FROM price_bar_10s b
                WHERE b.instrument_id = i.id
                  AND b.ts >= i.first_seen_at - interval '1 day'
                  AND b.ts <= last_bar.ts
                ORDER BY b.ts
                LIMIT 1
            ) first_bar
            %s
            ORDER BY (i.role <> 'underlying'), last_bar.ts DESC, i.indice, i.direction, i.barrier, i.id
            LIMIT $1
            `, instrumentColumns, seen), given...)
}

func (q queries) priceInstrument(ctx context.Context, id int64) (*pyjson.Object, error) {
	return q.db.Object(ctx, fmt.Sprintf("SELECT %s, i.first_seen_at, i.last_seen_at FROM price_instrument i WHERE i.id = $1", instrumentColumns), id)
}

// priceInstruments are those that have a bar in a period, with the quote of their last one there.
func (q queries) priceInstruments(ctx context.Context, from, to time.Time) ([]*pyjson.Object, error) {
	return q.db.Objects(ctx, fmt.Sprintf(`
            SELECT %s,
                   extract(epoch FROM latest.ts)::bigint AS last_t,
                   latest.bid_close AS last_bid, latest.ask_close AS last_ask
            FROM price_instrument i
            CROSS JOIN LATERAL (
                SELECT b.ts, b.bid_close, b.ask_close FROM price_bar_10s b
                WHERE b.instrument_id = i.id AND b.ts >= $1 AND b.ts < $2
                ORDER BY b.ts DESC
                LIMIT 1
            ) latest
            WHERE i.last_seen_at >= $1 AND i.first_seen_at < $2
            ORDER BY (i.role <> 'underlying'), i.indice, i.direction, i.barrier, i.id
            `, instrumentColumns), from, to)
}

func (q queries) priceIndexOf(ctx context.Context, indice any, from, to time.Time) (*pyjson.Object, error) {
	return q.db.Object(ctx, fmt.Sprintf(`
            SELECT %s
            FROM price_instrument i
            CROSS JOIN LATERAL (
                SELECT b.ts FROM price_bar_10s b
                WHERE b.instrument_id = i.id AND b.ts >= $2 AND b.ts < $3
                ORDER BY b.ts DESC
                LIMIT 1
            ) latest
            WHERE i.role = 'underlying' AND i.indice = $1 AND i.last_seen_at >= $2 AND i.first_seen_at < $3
            ORDER BY latest.ts DESC, i.id
            LIMIT 1
            `, instrumentColumns), indice, from, to)
}

type run struct {
	Instrument                      int64
	First, Last                     int64
	Bars                            int32
	Updates                         int64
	WithoutAsk, DelayedMinutes      *int32
	High, LastBid                   *float64
}

func number(value *float64) float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return bars.Missing()
	}
	return *value
}

func count(value *int32) int {
	if value == nil {
		return 0
	}
	return int(*value)
}

func (q queries) priceRuns(ctx context.Context, from, to time.Time, limit int) ([]bars.Run, error) {
	rows, err := postgres.IfMade(postgres.Rows[run](ctx, q.db, fmt.Sprintf(`
            WITH runs AS (
                SELECT instrument_id, min(ts) AS first_ts, max(ts) AS last_ts,
                       count(*)::int AS bars,
                       sum(updates)::bigint AS updates,
                       (count(*) FILTER (WHERE ask_close IS NULL))::int AS without_ask,
                       max(delayed_minutes)::int AS delayed_minutes,
                       max(bid_high) AS high
                FROM (
                    SELECT instrument_id, ts, updates, ask_close, delayed_minutes, bid_high,
                           extract(epoch FROM ts)::bigint
                               - %d * row_number() OVER (PARTITION BY instrument_id ORDER BY ts) AS run
                    FROM price_bar_10s
                    WHERE ts >= $1 AND ts < $2
                ) bars
                GROUP BY instrument_id, run
            )
            SELECT runs.instrument_id::bigint,
                   extract(epoch FROM runs.first_ts)::bigint AS first,
                   extract(epoch FROM runs.last_ts)::bigint AS last,
                   runs.bars, runs.updates, runs.without_ask, runs.delayed_minutes, runs.high,
                   ending.bid_close AS last_bid
            FROM runs
            JOIN price_bar_10s ending ON ending.instrument_id = runs.instrument_id AND ending.ts = runs.last_ts
            ORDER BY runs.instrument_id, runs.first_ts
            LIMIT $3
            `, bars.Seconds), from, to, limit))
	found := make([]bars.Run, len(rows))
	for i, r := range rows {
		found[i] = bars.Run{
			Instrument: int(r.Instrument), First: r.First, Last: r.Last, Bars: int(r.Bars), Updates: int(r.Updates),
			WithoutAsk: count(r.WithoutAsk), DelayedMinutes: count(r.DelayedMinutes), High: number(r.High), LastBid: number(r.LastBid),
		}
	}
	return found, err
}

type silent struct {
	Instrument, First, Last int64
	Bars                    int32
}

func (q queries) priceSilent(ctx context.Context, from, to time.Time, least, limit int) ([]bars.Quiet, error) {
	rows, err := postgres.IfMade(postgres.Rows[silent](ctx, q.db, fmt.Sprintf(`
            SELECT instrument_id::bigint,
                   extract(epoch FROM min(ts))::bigint AS first,
                   extract(epoch FROM max(ts))::bigint AS last,
                   count(*)::int AS bars
            FROM (
                SELECT instrument_id, ts,
                       extract(epoch FROM ts)::bigint
                           - %d * row_number() OVER (PARTITION BY instrument_id ORDER BY ts) AS run
                FROM price_bar_10s
                WHERE ts >= $1 AND ts < $2 AND updates = 0
            ) silent
            GROUP BY instrument_id, run
            HAVING count(*) >= $3
            ORDER BY instrument_id, min(ts)
            LIMIT $4
            `, bars.Seconds), from, to, least, limit))
	found := make([]bars.Quiet, len(rows))
	for i, r := range rows {
		found[i] = bars.Quiet{Instrument: int(r.Instrument), First: r.First, Last: r.Last, Bars: int(r.Bars)}
	}
	return found, err
}

type barRow struct {
	T                                  int64
	BidOpen, BidHigh, BidLow, BidClose *float64
	AskOpen, AskHigh, AskLow, AskClose *float64
	Updates                            int64
	Through                            int64
}

// chartBars are the bars of one instrument in a period, oldest first, and the start of the last ten-second bar they hold.
// The interval is ten seconds, as recorded, or longer: the bars that begin in each bucket are then merged into one.
func (q queries) chartBars(ctx context.Context, provider string, id any, from, to time.Time, interval int64, limit int) ([]barRow, error) {
	table := barTables[provider]
	if !bars.Served(interval) {
		return nil, fmt.Errorf("Unsupported interval: %d", interval) //nolint:staticcheck // the sentence of the Python
	}
	if interval == bars.Seconds {
		return postgres.IfMade(postgres.Rows[barRow](ctx, q.db, fmt.Sprintf(`
                SELECT extract(epoch FROM ts)::bigint AS t,
                       bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates::bigint,
                       extract(epoch FROM ts)::bigint AS through
                FROM %s
                WHERE instrument_id = $1 AND ts >= $2 AND ts < $3
                ORDER BY ts
                LIMIT $4
                `, table), id, from, to, limit))
	}
	// The interval is a whole number, checked above: written into the statement, where a parameter would leave its type to
	// be guessed.
	return postgres.IfMade(postgres.Rows[barRow](ctx, q.db, fmt.Sprintf(`
                SELECT (floor(extract(epoch FROM ts) / %[1]d) * %[1]d)::bigint AS t,
                       (array_agg(bid_open ORDER BY ts ASC))[1] AS bid_open,
                       max(bid_high) AS bid_high,
                       min(bid_low) AS bid_low,
                       (array_agg(bid_close ORDER BY ts DESC))[1] AS bid_close,
                       (array_agg(ask_open ORDER BY ts ASC) FILTER (WHERE ask_open IS NOT NULL))[1] AS ask_open,
                       max(ask_high) AS ask_high,
                       min(ask_low) AS ask_low,
                       (array_agg(ask_close ORDER BY ts DESC) FILTER (WHERE ask_close IS NOT NULL))[1] AS ask_close,
                       sum(updates)::bigint AS updates,
                       extract(epoch FROM max(ts))::bigint AS through
                FROM %[2]s
                WHERE instrument_id = $1 AND ts >= $2 AND ts < $3
                GROUP BY 1
                ORDER BY 1
                LIMIT $4
                `, interval, table), id, from, to, limit))
}

var sideColumns = map[bars.Side][4]string{
	bars.BidSide: {"bid_open", "bid_high", "bid_low", "bid_close"},
	bars.AskSide: {"ask_open", "ask_high", "ask_low", "ask_close"},
}

type sideRow struct {
	T                      int64
	Open, High, Low, Close *float64
	Updates                *int64
}

// series are the ten-second bars of one side of an instrument in a period; those without that side are left out.
func (q queries) series(ctx context.Context, provider string, id any, from, to time.Time, side bars.Side, limit int) ([]sideRow, error) {
	names := sideColumns[side]
	// The bid is never missing (NOT NULL); the ask can be.
	present := ""
	if side != bars.BidSide {
		present = " AND " + strings.Join(names[:], " IS NOT NULL AND ") + " IS NOT NULL"
	}
	return postgres.IfMade(postgres.Rows[sideRow](ctx, q.db, fmt.Sprintf(`
            SELECT extract(epoch FROM ts)::bigint AS t,
                   %s AS open, %s AS high, %s AS low, %s AS close, updates::bigint
            FROM %s
            WHERE instrument_id = $1 AND ts >= $2 AND ts < $3%s
            ORDER BY ts
            LIMIT $4
            `, names[0], names[1], names[2], names[3], barTables[provider], present), id, from, to, limit))
}

func (q queries) coverage(ctx context.Context, table string, from, to time.Time) ([]bars.Coverage, error) {
	type row struct {
		At     time.Time
		FeedOK bool
	}
	rows, err := postgres.IfMade(postgres.Rows[row](ctx, q.db,
		"SELECT ts, feed_ok FROM "+table+" WHERE ts >= $1 AND ts < $2 ORDER BY ts", from, to))
	found := make([]bars.Coverage, len(rows))
	for i, r := range rows {
		found[i] = bars.Coverage{At: r.At.UTC(), FeedOK: r.FeedOK}
	}
	return found, err
}

type dayVolume struct {
	day    string
	volume float64
}

// volumeDays is what was counted as traded on an instrument each day of the trading timezone, those that are no number left
// out, and whether any was.
func (q queries) volumeDays(ctx context.Context, sql string, id any, from, to time.Time) ([]dayVolume, error) {
	type row struct {
		Day    time.Time
		Volume *float64
	}
	rows, err := postgres.IfMade(postgres.Rows[row](ctx, q.db, sql, id, from, to, q.zone))
	var found []dayVolume
	for _, r := range rows {
		if r.Volume != nil && !math.IsNaN(*r.Volume) && !math.IsInf(*r.Volume, 0) {
			found = append(found, dayVolume{pytime.DateOf(r.Day).String(), *r.Volume})
		}
	}
	return found, err
}

func (q queries) priceVolumeDays(ctx context.Context, id any, from, to time.Time) ([]dayVolume, error) {
	return q.volumeDays(ctx, `
            SELECT (ts AT TIME ZONE $4)::date AS day, (array_agg(day_volume ORDER BY ts DESC))[1]::float8 AS volume
            FROM price_volume
            WHERE instrument_id = $1 AND ts >= $2 AND ts < $3
            GROUP BY 1
            ORDER BY 1
            `, id, from, to)
}

func (q queries) capitalVolumeDays(ctx context.Context, id any, from, to time.Time) ([]dayVolume, error) {
	return q.volumeDays(ctx, `
            SELECT (ts AT TIME ZONE $4)::date AS day, sum(volume)::float8 AS volume
            FROM capital_minute
            WHERE instrument_id = $1 AND ts >= $2 AND ts < $3 AND volume IS NOT NULL
            GROUP BY 1
            ORDER BY 1
            `, id, from, to)
}

// capitalVolume is Capital.com's volume of the minutes of a period, added up by interval, as [epoch seconds, volume].
func (q queries) capitalVolume(ctx context.Context, id any, from, to time.Time, interval int64, limit int) ([]any, error) {
	rows, err := q.db.Objects(ctx, fmt.Sprintf(`
            SELECT (floor(extract(epoch FROM ts) / %[1]d) * %[1]d)::bigint AS t, sum(volume) AS volume
            FROM capital_minute
            WHERE instrument_id = $1 AND ts >= $2 AND ts < $3 AND volume IS NOT NULL
            GROUP BY 1
            ORDER BY 1
            LIMIT $4
            `, interval), id, from, to, limit)
	found := make([]any, len(rows))
	for i, row := range rows {
		found[i] = []any{row.Get("t"), row.Get("volume")}
	}
	return found, err
}

// capitalAssets are the instruments of the feed that have a bar, all of them or one.
func (q queries) capitalAssets(ctx context.Context, epic *string) ([]*pyjson.Object, error) {
	where, given := "", []any{}
	if epic != nil {
		where, given = "WHERE i.epic = $1", []any{*epic}
	}
	return q.db.Objects(ctx, fmt.Sprintf(`
            SELECT i.id, i.epic, i.label, i.name, i.instrument_type, i.currency, i.decimals,
                   i.first_seen_at, i.last_seen_at,
                   extract(epoch FROM first_bar.ts)::bigint AS first_t,
                   extract(epoch FROM last_bar.ts)::bigint AS last_t,
                   last_bar.bid_close AS last_bid, last_bar.ask_close AS last_ask
            FROM capital_instrument i
            CROSS JOIN LATERAL (
                SELECT b.ts, b.bid_close, b.ask_close FROM capital_bar_10s b
                WHERE b.instrument_id = i.id ORDER BY b.ts DESC LIMIT 1
            ) last_bar
            CROSS JOIN LATERAL (
                SELECT b.ts FROM capital_bar_10s b WHERE b.instrument_id = i.id ORDER BY b.ts LIMIT 1
            ) first_bar
            %s
            ORDER BY last_bar.ts DESC, i.epic
            `, where), given...)
}

// openingHours are what the feed last kept of when an instrument's market is open.
func (q queries) openingHours(ctx context.Context, epic any) (any, error) {
	row, err := q.db.Object(ctx, "SELECT opening_hours FROM capital_instrument WHERE epic = $1", epic)
	if row == nil {
		return nil, err
	}
	value := row.Get("opening_hours")
	if text, is := value.(string); is { // a column of text holding JSON
		return pyjson.UnmarshalString(text)
	}
	return value, err
}
