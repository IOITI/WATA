package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// What the Capital.com feed keeps, and what the TA engine and the day files read of it.

// CapitalInstrument is an instrument of Capital.com as the feed describes it.
type CapitalInstrument struct {
	Epic                 string // Capital.com's name for it, US100
	Label                string // WATA's: the index of its rules, and the folder of its day files
	Name, Type, Currency *string
	Decimals             *int
	OpeningHours         *pyjson.Object // as Capital.com gives them; nil when it did not
}

// KeepCapitalInstrument writes what is known of an instrument at a moment, and gives its id, that of its bars. What
// Capital.com did not say this time stays as it was.
func (db *DB) KeepCapitalInstrument(ctx context.Context, i CapitalInstrument, seenAt time.Time) (id int64, err error) {
	var hours *string
	if i.OpeningHours != nil {
		text, err := pyjson.Marshal(i.OpeningHours, pyjson.Style{})
		if err != nil {
			return 0, err
		}
		hours = new(string(text))
	}
	id, _, err = one(ctx, db, pgx.RowTo[int64], `
            INSERT INTO capital_instrument (
                epic, label, name, instrument_type, currency, decimals, opening_hours, first_seen_at, last_seen_at
            ) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $8)
            ON CONFLICT (epic) DO UPDATE SET
                label = EXCLUDED.label,
                name = COALESCE(EXCLUDED.name, capital_instrument.name),
                instrument_type = COALESCE(EXCLUDED.instrument_type, capital_instrument.instrument_type),
                currency = COALESCE(EXCLUDED.currency, capital_instrument.currency),
                decimals = COALESCE(EXCLUDED.decimals, capital_instrument.decimals),
                opening_hours = COALESCE(EXCLUDED.opening_hours, capital_instrument.opening_hours),
                last_seen_at = EXCLUDED.last_seen_at
            RETURNING id
            `, i.Epic, i.Label, i.Name, i.Type, i.Currency, i.Decimals, hours, seenAt)
	return id, err
}

// WriteCapitalBucket writes the bars of ten seconds, each by the id of its instrument, then the row that says these ten
// seconds are written: what the TA engine waits for. Written again, it changes nothing.
func (db *DB) WriteCapitalBucket(ctx context.Context, bucket bars.Bucket[int64]) error {
	return db.writeBucket(ctx, capitalPrices, bucket)
}

// MakeCapitalMonths makes the room of the bars of a day's month and of the next one, unless it is made.
func (db *DB) MakeCapitalMonths(ctx context.Context, today pytime.Date) error {
	return db.makeMonths(ctx, capitalPrices, today)
}

// DropCapitalMonths removes the bars of the months that ended more than so many months before a day's, with their minutes
// and the ten seconds listened through, and names what it removed. 0 keeps every month.
func (db *DB) DropCapitalMonths(ctx context.Context, today pytime.Date, keep int) ([]string, error) {
	return db.dropMonths(ctx, capitalPrices, today, keep)
}

// CapitalMinute is Capital.com's own candle of a minute, with its volume. What it did not give is bars.Missing.
type CapitalMinute struct {
	Instrument int64
	Start      int64
	Bid, Ask   bars.OHLC
	Volume     float64
}

// KeepCapitalMinutes writes candles, one an instrument and a minute. One fetched again replaces the one kept: the last
// minute may still change when it is first fetched.
func (db *DB) KeepCapitalMinutes(ctx context.Context, minutes []CapitalMinute) error {
	if len(minutes) == 0 {
		return nil
	}
	var instruments []int64
	var starts []time.Time
	var prices sides
	var volumes pgtype.FlatArray[orMissing]
	for _, m := range minutes {
		instruments, starts = append(instruments, m.Instrument), append(starts, time.Unix(m.Start, 0))
		prices.add(m.Bid, m.Ask)
		volumes = append(volumes, orMissing(m.Volume))
	}
	_, err := db.exec(ctx, `
            INSERT INTO capital_minute (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, volume)
            SELECT * FROM unnest(
                $1::int4[], $2::timestamptz[],
                $3::float8[], $4::float8[], $5::float8[], $6::float8[],
                $7::float8[], $8::float8[], $9::float8[], $10::float8[],
                $11::float8[]
            )
            ON CONFLICT (instrument_id, ts) DO UPDATE SET
                bid_open = EXCLUDED.bid_open, bid_high = EXCLUDED.bid_high,
                bid_low = EXCLUDED.bid_low, bid_close = EXCLUDED.bid_close,
                ask_open = EXCLUDED.ask_open, ask_high = EXCLUDED.ask_high,
                ask_low = EXCLUDED.ask_low, ask_close = EXCLUDED.ask_close,
                volume = EXCLUDED.volume
            `, instruments, starts, prices[0], prices[1], prices[2], prices[3], prices[4], prices[5], prices[6], prices[7], volumes)
	return err
}

// FeedState is what the feed says it is doing, which the admin reads: its age says whether the feed runs at all.
type FeedState struct {
	UpdatedAt, StartedAt time.Time
	Version              string
	Environment          string // demo or live
	State                string
	Detail               string
	Figures              *pyjson.Object
}

// WriteFeedState writes it over the one before.
func (db *DB) WriteFeedState(ctx context.Context, s FeedState) error {
	figures, err := figuresText(s.Figures)
	if err != nil {
		return err
	}
	_, err = db.exec(ctx, `
            INSERT INTO capital_feed_state (id, updated_at, started_at, version, environment, state, detail, figures)
            VALUES (1, $1, $2, $3, $4, $5, $6, $7::jsonb)
            ON CONFLICT (id) DO UPDATE SET
                updated_at = EXCLUDED.updated_at, started_at = EXCLUDED.started_at,
                version = EXCLUDED.version, environment = EXCLUDED.environment,
                state = EXCLUDED.state, detail = EXCLUDED.detail, figures = EXCLUDED.figures
            `, s.UpdatedAt, s.StartedAt, orNull(s.Version), orNull(s.Environment), s.State, orNull(s.Detail), figures)
	return err
}

// CapitalAsset is what is needed of an instrument to read its bars.
type CapitalAsset struct {
	ID       int64
	Decimals *int // those Capital.com quotes it with, once it said them
}

// CapitalAsset is that of an epic; there is none until the feed has recorded it.
func (db *DB) CapitalAsset(ctx context.Context, epic string) (asset CapitalAsset, there bool, err error) {
	return one(ctx, db, pgx.RowToStructByPos[CapitalAsset], "SELECT id, decimals FROM capital_instrument WHERE epic = $1", epic)
}

// CapitalBars are an instrument's bars from one moment until another, oldest first.
func (db *DB) CapitalBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error) {
	ctx, cancel := context.WithTimeout(ctx, db.within)
	defer cancel()
	rows, err := db.pool.Query(ctx, `
            SELECT ts, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates
            FROM capital_bar_10s
            WHERE instrument_id = $1 AND ts >= $2 AND ts < $3
            ORDER BY ts
            `, instrument, from, until)
	if err != nil {
		return bars.Rows{}, inWords(ctx, err)
	}
	var found bars.Rows
	var start time.Time
	var bid, ask bars.OHLC
	var updates int64
	_, err = pgx.ForEachRow(rows, append(append([]any{&start}, into(&bid, &ask)...), &updates), func() error {
		found.Add(start.Unix(), bid, ask, updates)
		return nil
	})
	return found, inWords(ctx, err)
}

// FirstCapitalBar is when an instrument's first bar begins, if it has one.
func (db *DB) FirstCapitalBar(ctx context.Context, instrument int64) (at time.Time, there bool, err error) {
	return one(ctx, db, pgx.RowTo[time.Time], "SELECT ts FROM capital_bar_10s WHERE instrument_id = $1 ORDER BY ts LIMIT 1", instrument)
}

// CapitalWrittenUntil is the moment before which every ten seconds that the feed recorded are written; there is none before
// its first.
func (db *DB) CapitalWrittenUntil(ctx context.Context) (until int64, there bool, err error) {
	last, _, err := one(ctx, db, pgx.RowTo[*int64], "SELECT extract(epoch FROM max(ts))::bigint + 10 FROM capital_coverage")
	if err != nil || last == nil {
		return 0, false, err
	}
	return *last, true, nil
}
