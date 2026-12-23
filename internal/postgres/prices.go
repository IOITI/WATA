package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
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
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	rows, err := db.pool.Query(ctx, `
            SELECT instrument_id, ts, bid_open, bid_high, bid_low, bid_close,
                   coalesce(ask_open, 'NaN'), coalesce(ask_close, 'NaN'), delayed_minutes
            FROM price_bar_10s
            WHERE ts >= $1 AND ts < $2
            `, from, until)
	if err != nil {
		return onALine(err)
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
	return onALine(err)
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
