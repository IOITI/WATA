package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pytime"
)

// The two recorders of prices keep their bars the same way, that of Saxo's prices (prices.go) and the Capital.com feed
// (capital.go): the bars of every ten seconds, by month, then a row that says those ten seconds are written.

// recorder are the tables of one of them.
type recorder struct {
	bars     string // a partition a month
	coverage string // the ten seconds it lived through
	beside   string // what else it keeps of its prices
}

var (
	saxoPrices    = recorder{bars: "price_bar_10s", coverage: "price_recorder_coverage", beside: "price_volume"}
	capitalPrices = recorder{bars: "capital_bar_10s", coverage: "capital_coverage", beside: "capital_minute"}
)

// writeBucket writes the bars of ten seconds, by the ids of their instruments, then the row that says these ten seconds
// are written: whoever finds it finds their bars. A row that is there is left as it is, so the same ten seconds may be
// written again after a failure.
func (db *DB) writeBucket(ctx context.Context, r recorder, bucket bars.Bucket[int64]) error {
	if len(bucket.Bars) > 0 {
		const most = 1<<15 - 1 // what their columns hold
		var starts []time.Time
		var instruments []int64
		var prices sides
		var updates, delays []int16
		for _, bar := range bucket.Bars {
			starts, instruments = append(starts, time.Unix(bar.Start, 0)), append(instruments, bar.Key)
			prices.add(bar.Bid, bar.Ask)
			updates = append(updates, int16(min(bar.Updates, most)))
			delays = append(delays, int16(min(bar.DelayedMinutes, most)))
		}
		_, err := db.exec(ctx, `
        INSERT INTO `+r.bars+` (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates, delayed_minutes)
        SELECT * FROM unnest(
            $1::timestamptz[], $2::int4[],
            $3::float8[], $4::float8[], $5::float8[], $6::float8[],
            $7::float8[], $8::float8[], $9::float8[], $10::float8[],
            $11::int2[], $12::int2[]
        )
        ON CONFLICT (instrument_id, ts) DO NOTHING
        `, starts, instruments, prices[0], prices[1], prices[2], prices[3], prices[4], prices[5], prices[6], prices[7], updates, delays)
		if err != nil {
			return err
		}
	}
	_, err := db.exec(ctx, `
            INSERT INTO `+r.coverage+` (ts, feed_ok, instruments, bars)
            VALUES ($1, $2, $3, $4)
            ON CONFLICT (ts) DO NOTHING
            `, time.Unix(bucket.Start, 0), bucket.FeedOK, bucket.Instruments, len(bucket.Bars))
	return err
}

// barsOf reads an instrument's bars from one moment until another, oldest first.
func (db *DB) barsOf(ctx context.Context, r recorder, instrument int64, from, until time.Time) (bars.Rows, error) {
	ctx, cancel := context.WithTimeout(ctx, db.within)
	defer cancel()
	rows, err := db.pool.Query(ctx, `
            SELECT ts, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates
            FROM `+r.bars+`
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

// firstOfMonth is the first day of the month so many months after that of a day, or before it.
func firstOfMonth(day pytime.Date, later int) pytime.Date {
	year, month, _ := day.Parts()
	return pytime.NewDate(year, month+time.Month(later), 1)
}

// month is the partition of the month so many months after that of a day: its name, its first day, and that of the next.
func (r recorder) month(day pytime.Date, later int) (name string, first, next pytime.Date) {
	first = firstOfMonth(day, later)
	return r.bars + first.Format("_y2006m01"), first, firstOfMonth(first, 1)
}

// makeMonths makes the partitions of a day's month and of the next, so that a bar never comes to a month without one. Their
// bounds are in UTC, whatever the session's zone: a bar belongs to the month it starts in there.
func (db *DB) makeMonths(ctx context.Context, r recorder, today pytime.Date) error {
	for later := range 2 {
		name, first, next := r.month(today, later)
		_, err := db.exec(ctx, fmt.Sprintf(
			"CREATE TABLE IF NOT EXISTS %s PARTITION OF %s FOR VALUES FROM ('%s 00:00:00+00') TO ('%s 00:00:00+00')", name, r.bars, first, next))
		if err != nil {
			return err
		}
	}
	return nil
}

// dropMonths removes the bars of the months that ended more than so many months before a day's, with what is kept beside
// them, and names the partitions that went. With none to keep nothing goes: it is what a recorder without a retention says.
func (db *DB) dropMonths(ctx context.Context, r recorder, today pytime.Date, keep int) (dropped []string, err error) {
	if keep <= 0 {
		return nil, nil
	}
	oldest := firstOfMonth(today, -keep)
	partitions, err := all(ctx, db, pgx.RowTo[string], `SELECT child.relname AS name FROM pg_inherits
        JOIN pg_class parent ON pg_inherits.inhparent = parent.oid
        JOIN pg_class child ON pg_inherits.inhrelid = child.oid
        WHERE parent.relname = $1`, r.bars)
	if err != nil {
		return nil, err
	}
	for _, name := range partitions {
		month, isOne := strings.CutPrefix(name, r.bars+"_y")
		first, err := time.Parse("2006m01", month)
		if !isOne || err != nil || !pytime.DateOf(first).Before(oldest) {
			continue
		}
		if _, err := db.exec(ctx, "DROP TABLE IF EXISTS "+name); err != nil {
			return nil, err
		}
		dropped = append(dropped, name)
	}
	if len(dropped) == 0 {
		return nil, nil
	}
	for _, table := range []string{r.coverage, r.beside} {
		if _, err := db.exec(ctx, "DELETE FROM "+table+" WHERE ts < $1", oldest.At(0, 0, 0, time.UTC)); err != nil {
			return nil, err
		}
	}
	return dropped, nil
}
