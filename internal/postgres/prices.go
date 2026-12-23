package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pytime"
)

// What the recorder of Saxo's prices keeps: the instruments it named, their bars of ten seconds, and the ten seconds it
// was listening through.

// PriceInstrument is an instrument the recorder recorded.
type PriceInstrument struct {
	ID, UIC                       int64
	AssetType                     string
	Symbol, Description, Currency *string
	Issuer                        *string
	Direction                     string  // of a turbo
	Level                         float64 // its knock-out level
}

// RecordedTurbos are the turbos of an index that the recorder named between two moments, with their knock-out level.
func (db *DB) RecordedTurbos(ctx context.Context, indice string, from, until time.Time) ([]PriceInstrument, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (one PriceInstrument, err error) {
		err = row.Scan(&one.ID, &one.UIC, &one.AssetType, &one.Symbol, &one.Description, &one.Currency, &one.Direction, &one.Level, &one.Issuer)
		return one, err
	}, `
            SELECT id, uic, asset_type, symbol, description, currency, coalesce(direction, ''), barrier, issuer
            FROM price_instrument
            WHERE role = 'turbo' AND indice = $1 AND barrier IS NOT NULL
              AND first_seen_at < $3 AND last_seen_at >= $2
            ORDER BY id
            `, indice, from, until)
}

// PriceBar is ten seconds of an instrument's quotes, from At. An ask is NaN where there was none.
type PriceBar struct {
	Instrument                         int64
	At                                 int64
	BidOpen, BidHigh, BidLow, BidClose float64
	AskOpen, AskClose                  float64
	DelayMinutes                       int32
}

// EachPriceBar goes through the bars of every instrument from one moment until another, in the order they were written,
// which is that of time but for a recorder that was late.
//
// They are read by their time alone: a day of one instrument is spread over as many pages as a day of them all.
func (db *DB) EachPriceBar(ctx context.Context, from, until time.Time, take func(*PriceBar)) error {
	ctx, cancel := context.WithTimeout(ctx, db.within)
	defer cancel()
	rows, err := db.pool.Query(ctx, `
            SELECT instrument_id, ts, bid_open, bid_high, bid_low, bid_close,
                   coalesce(ask_open, 'NaN'), coalesce(ask_close, 'NaN'), delayed_minutes
            FROM price_bar_10s
            WHERE ts >= $1 AND ts < $2
            `, from, until)
	if err != nil {
		return inWords(ctx, err)
	}
	var bar PriceBar
	var at time.Time
	_, err = pgx.ForEachRow(rows, []any{
		&bar.Instrument, &at, &bar.BidOpen, &bar.BidHigh, &bar.BidLow, &bar.BidClose, &bar.AskOpen, &bar.AskClose, &bar.DelayMinutes,
	}, func() error {
		bar.At = at.Unix()
		take(&bar)
		return nil
	})
	return inWords(ctx, err)
}

// RecorderBars are the bars of one instrument from one moment until another, oldest first.
func (db *DB) RecorderBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error) {
	return db.barsOf(ctx, saxoPrices, instrument, from, until)
}

// Listened are the ten seconds the recorder lived through from one moment until another, and whether quotes were coming.
type Listened struct {
	At     int64
	FeedOK bool
}

// RecorderListened gives them, in no order.
func (db *DB) RecorderListened(ctx context.Context, from, until time.Time) ([]Listened, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (one Listened, err error) {
		var at time.Time
		err = row.Scan(&at, &one.FeedOK)
		one.At = at.Unix()
		return one, err
	}, "SELECT ts, feed_ok FROM price_recorder_coverage WHERE ts >= $1 AND ts < $2", from, until)
}

// RecorderInstrument is an instrument as the recorder describes it. Its UIC and its asset type name it together, since Saxo
// gives one UIC to several types.
type RecorderInstrument struct {
	ID                            int64 // that of its bars; given by KeepRecorderInstrument
	UIC                           int64
	AssetType                     string
	Role                          string // turbo or underlying
	Symbol, Description, Currency *string
	Index                         string // the one it is recorded for, us100
	UnderlyingUIC                 *int64
	Direction                     string   // of a turbo: long or short
	Barrier                       *float64 // its knock-out level
	Issuer                        *string
}

// KeepRecorderInstrument writes what is known of an instrument at a moment, and gives its id. What is not known this time
// stays as it was.
func (db *DB) KeepRecorderInstrument(ctx context.Context, i RecorderInstrument, seenAt time.Time) (id int64, err error) {
	id, _, err = one(ctx, db, pgx.RowTo[int64], `
            INSERT INTO price_instrument (
                uic, asset_type, symbol, description, currency, role, indice,
                underlying_uic, direction, barrier, issuer, first_seen_at, last_seen_at
            ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)
            ON CONFLICT (uic, asset_type) DO UPDATE SET
                symbol = COALESCE(EXCLUDED.symbol, price_instrument.symbol),
                description = COALESCE(EXCLUDED.description, price_instrument.description),
                currency = COALESCE(EXCLUDED.currency, price_instrument.currency),
                role = EXCLUDED.role,
                indice = COALESCE(EXCLUDED.indice, price_instrument.indice),
                underlying_uic = COALESCE(EXCLUDED.underlying_uic, price_instrument.underlying_uic),
                direction = COALESCE(EXCLUDED.direction, price_instrument.direction),
                barrier = COALESCE(EXCLUDED.barrier, price_instrument.barrier),
                issuer = COALESCE(EXCLUDED.issuer, price_instrument.issuer),
                last_seen_at = EXCLUDED.last_seen_at
            RETURNING id
            `, i.UIC, i.AssetType, i.Symbol, i.Description, i.Currency, i.Role, orNull(i.Index),
		i.UnderlyingUIC, orNull(i.Direction), i.Barrier, i.Issuer, seenAt)
	return id, err
}

// InstrumentsRecordedSince are the instruments that have a bar since a moment: what to go on recording after a restart.
func (db *DB) InstrumentsRecordedSince(ctx context.Context, since time.Time) ([]RecorderInstrument, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (i RecorderInstrument, err error) {
		err = row.Scan(&i.ID, &i.UIC, &i.AssetType, &i.Symbol, &i.Description, &i.Currency, &i.Role, (*orNull)(&i.Index),
			&i.UnderlyingUIC, (*orNull)(&i.Direction), &i.Barrier, &i.Issuer)
		return i, err
	}, `
            SELECT i.id, i.uic, i.asset_type, i.symbol, i.description, i.currency, i.role, i.indice,
                   i.underlying_uic, i.direction, i.barrier, i.issuer
            FROM price_instrument i
            WHERE EXISTS (SELECT 1 FROM price_bar_10s b WHERE b.instrument_id = i.id AND b.ts >= $1)
            `, since)
}

// WriteRecorderBucket writes the bars of ten seconds, each by the id of its instrument, then the row that says these ten
// seconds are written. Written again, it changes nothing.
func (db *DB) WriteRecorderBucket(ctx context.Context, bucket bars.Bucket[int64]) error {
	return db.writeBucket(ctx, saxoPrices, bucket)
}

// MakeRecorderMonths makes the room of the bars of a day's month and of the next one, unless it is made.
func (db *DB) MakeRecorderMonths(ctx context.Context, today pytime.Date) error {
	return db.makeMonths(ctx, saxoPrices, today)
}

// DropRecorderMonths removes the bars of the months that ended more than so many months before a day's, with their volumes
// and the ten seconds listened through, and names what it removed. 0 keeps every month.
func (db *DB) DropRecorderMonths(ctx context.Context, today pytime.Date, keep int) ([]string, error) {
	return db.dropMonths(ctx, saxoPrices, today, keep)
}

// DayVolume is what Saxo counted as traded on an instrument since the day began, as it stood after a change.
type DayVolume struct {
	Instrument int64
	At         int64 // the start of the ten seconds it changed in
	Total      float64
}

// KeepVolumes writes the totals that changed, one an instrument. One that changes again in the same ten seconds replaces
// the one written for them.
func (db *DB) KeepVolumes(ctx context.Context, volumes []DayVolume) error {
	if len(volumes) == 0 {
		return nil
	}
	instruments, starts := make([]int64, len(volumes)), make([]time.Time, len(volumes))
	totals := make([]float64, len(volumes))
	for i, v := range volumes {
		instruments[i], starts[i], totals[i] = v.Instrument, time.Unix(v.At, 0), v.Total
	}
	_, err := db.exec(ctx, `
            INSERT INTO price_volume (instrument_id, ts, day_volume)
            SELECT * FROM unnest($1::int4[], $2::timestamptz[], $3::float8[])
            ON CONFLICT (instrument_id, ts) DO UPDATE SET day_volume = EXCLUDED.day_volume
            `, instruments, starts, totals)
	return err
}

// RecordedBar is a bar with the instrument it is of, but for its currency and its underlying, which are not read.
type RecordedBar struct {
	Instrument RecorderInstrument
	Bar        bars.Bar[int64]
}

// EachRecordedBar goes through the bars from one moment until another in the order of time, then of their instruments' ids:
// those of an index, or of all when it is "". It stops at the first error take gives, which it gives.
//
// It reads them a page at a time, each page a command of its own: a month of them takes longer than a command may.
func (db *DB) EachRecordedBar(ctx context.Context, from, until time.Time, index string, take func(*RecordedBar) error) error {
	const page = 20_000
	after, instrument := from, int64(-1)
	for {
		read, err := db.eachOfPage(ctx, from, until, index, after, instrument, page, func(one *RecordedBar) error {
			after, instrument = time.Unix(one.Bar.Start, 0), one.Bar.Key
			return take(one)
		})
		if err != nil || read < page {
			return err
		}
	}
}

func (db *DB) eachOfPage(
	ctx context.Context, from, until time.Time, index string, after time.Time, instrument int64, page int, take func(*RecordedBar) error,
) (read int, err error) {
	ctx, cancel := context.WithTimeout(ctx, db.within)
	defer cancel()
	rows, err := db.pool.Query(ctx, `
            SELECT b.ts, b.instrument_id, i.uic, i.asset_type, i.symbol, i.description, i.role, i.indice,
                   i.direction, i.barrier, i.issuer,
                   b.bid_open, b.bid_high, b.bid_low, b.bid_close,
                   b.ask_open, b.ask_high, b.ask_low, b.ask_close, b.updates, b.delayed_minutes
            FROM price_bar_10s b
            JOIN price_instrument i ON i.id = b.instrument_id
            WHERE b.ts >= $1 AND b.ts < $2
              AND ($3::text IS NULL OR i.indice = $3)
              AND (b.ts, b.instrument_id) > ($4::timestamptz, $5::int4)
            ORDER BY b.ts, b.instrument_id
            LIMIT $6
            `, from, until, orNull(index), after, instrument, page)
	if err != nil {
		return 0, inWords(ctx, err)
	}
	var one RecordedBar
	var start time.Time
	i, bar := &one.Instrument, &one.Bar
	columns := []any{
		&start, &bar.Key, &i.UIC, &i.AssetType, &i.Symbol, &i.Description, &i.Role, (*orNull)(&i.Index), (*orNull)(&i.Direction), &i.Barrier, &i.Issuer,
	}
	columns = append(append(columns, into(&bar.Bid, &bar.Ask)...), &bar.Updates, &bar.DelayedMinutes)
	_, err = pgx.ForEachRow(rows, columns, func() error {
		read++
		i.ID, bar.Start = bar.Key, start.Unix()
		return take(&one)
	})
	return read, inWords(ctx, err)
}
