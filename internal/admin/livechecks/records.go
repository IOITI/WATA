package livechecks

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Records are what the live check reads of WATA's database.
type Records interface {
	// Raised are the signals with an action that a rule raised over some days, the newest so many at most.
	Raised(ctx context.Context, rule string, first, last pytime.Date, most int) ([]*pyjson.Object, error)
	// Closed are the positions opened over these days and closed since.
	Closed(ctx context.Context, first, last pytime.Date) ([]*pyjson.Object, error)
	// Ledger is what each trade of these days cost on its way.
	Ledger(ctx context.Context, zone *time.Location, first, last pytime.Date) ([]*ledger.Trade, error)
	// EngineStarts are when the engine started between two moments, and since when its ticks are kept (nil when none are).
	EngineStarts(ctx context.Context, from, to time.Time) (starts []any, keptSince any, err error)
	// Balance is the account's value at the last daily report, nil when there is none.
	Balance(ctx context.Context) (*float64, error)
}

// Database is Records as PostgreSQL holds them. Zone is the trading timezone, in which positions and signals are counted.
type Database struct {
	DB   *postgres.DB
	Zone *time.Location
}

func (d Database) book() *book.Book { return &book.Book{DB: d.DB, Zone: d.Zone} }

func (d Database) Raised(ctx context.Context, rule string, first, last pytime.Date, most int) ([]*pyjson.Object, error) {
	return d.book().RaisedBy(ctx, rule, book.Days{From: &first, To: &last}, most)
}

func (d Database) Closed(ctx context.Context, first, last pytime.Date) ([]*pyjson.Object, error) {
	return d.book().ClosedPositions(ctx, book.Days{From: &first, To: &last})
}

func (d Database) Ledger(ctx context.Context, zone *time.Location, first, last pytime.Date) ([]*ledger.Trade, error) {
	found, err := ledger.Read(ctx, d.DB, zone, &first, &last)
	if err != nil {
		return nil, err
	}
	trades := make([]*ledger.Trade, len(found.Trades))
	for i := range found.Trades {
		trades[i] = &found.Trades[i]
	}
	return trades, nil
}

func (d Database) EngineStarts(ctx context.Context, from, to time.Time) (starts []any, keptSince any, err error) {
	rows, err := d.DB.Objects(ctx, "SELECT tick_at FROM ta_engine_tick WHERE tick_at >= $1 AND tick_at < $2 "+
		"AND figures->'first' IS NOT NULL ORDER BY tick_at ASC LIMIT 500", from, to)
	if err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		starts = append(starts, row.Get("tick_at"))
	}
	kept, err := d.DB.Object(ctx, "SELECT min(tick_at) AS kept_since FROM ta_engine_tick")
	if err != nil {
		return nil, nil, err
	}
	return starts, kept.Get("kept_since"), nil
}

func (d Database) Balance(ctx context.Context) (*float64, error) {
	value, is, err := d.book().Balance(ctx)
	if err != nil || !is {
		return nil, err
	}
	return &value, nil
}
