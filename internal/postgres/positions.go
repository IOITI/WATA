package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// The positions: a row for each, written when WATA takes it in hand and completed once it is closed.

// Instrument is what an order or a position is of, as Saxo names it.
type Instrument struct {
	Name, Symbol, Currency *string
	UIC                    *int
}

// Position is a position as WATA takes it in hand: bought, or found at Saxo without a row.
type Position struct {
	ID         string
	Direction  string // long or short
	Amount     *int
	OpenPrice  *float64
	OpenTotal  *float64 // what it cost: the amount at that price
	Status     string   // Saxo's; "" is Open
	OpenedAt   time.Time
	OrderID    string   // the order it was bought with
	Related    []string // the orders Saxo holds beside it
	Instrument Instrument
}

// RecordPosition writes the row of a position. One that has its row keeps it as it is.
func (db *DB) RecordPosition(ctx context.Context, p Position) error {
	if p.Status == "" {
		p.Status = "Open"
	}
	if p.Related == nil {
		p.Related = []string{} // {} in the table, and not NULL
	}
	_, err := db.exec(ctx, `
            INSERT INTO turbo_data_position
                (action, position_id, position_amount, position_open_price,
                 position_total_open_price, position_status, position_kind,
                 execution_time_open, order_id, related_order_id,
                 instrument_name, instrument_symbol, instrument_uic,
                 instrument_currency)
            VALUES ($1,$2,$3,$4,$5,$6,'main',$7,$8,$9,$10,$11,$12,$13)
            ON CONFLICT (position_id) DO NOTHING
            `, orNull(p.Direction), orNull(p.ID), p.Amount, p.OpenPrice, p.OpenTotal, p.Status, orNever(p.OpenedAt),
		orNull(p.OrderID), p.Related, p.Instrument.Name, p.Instrument.Symbol, p.Instrument.UIC, p.Instrument.Currency)
	return err
}

// OpenPosition is a position WATA holds: its id, and its direction, "" when it is not known.
type OpenPosition struct{ ID, Direction string }

// OpenPositions are the positions WATA manages, in the order the table gives them, which none is asked of.
func (db *DB) OpenPositions(ctx context.Context) ([]OpenPosition, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (one OpenPosition, err error) {
		err = row.Scan(&one.ID, (*orNull)(&one.Direction))
		return one, err
	}, "SELECT position_id, action FROM turbo_data_position WHERE position_status = 'Open'")
}

// KeepStop writes the protective stop left at Saxo on a position, in the place of the orders it had beside it.
func (db *DB) KeepStop(ctx context.Context, positionID, orderID string) error {
	_, err := db.exec(ctx, "UPDATE turbo_data_position SET related_order_id = $1 WHERE position_id = $2", []string{orderID}, positionID)
	return err
}

// KeepBest writes the best result a position reached, in percent of what it cost. The database keeps the higher: of two
// written at once, the one that comes last may be the older.
func (db *DB) KeepBest(ctx context.Context, positionID string, percent float64) error {
	_, err := db.exec(ctx, `
            UPDATE turbo_data_position
            SET position_max_performance_percent = GREATEST(position_max_performance_percent, $1::double precision)
            WHERE position_id = $2
            `, percent, positionID)
	return err
}

// BestOf is the best result a position reached, 0 while none is kept.
func (db *DB) BestOf(ctx context.Context, positionID string) (float64, error) {
	best, _, err := one(ctx, db, pgx.RowTo[*float64],
		"SELECT position_max_performance_percent FROM turbo_data_position WHERE position_id = $1", positionID)
	if best == nil {
		return 0, err
	}
	return *best, err
}

// KeepWorst writes the worst result a position reached, if it is lower than the one kept. The database keeps the lower, so
// that a monitor started again never raises it.
func (db *DB) KeepWorst(ctx context.Context, positionID string, percent float64) error {
	_, err := db.exec(ctx, `
            INSERT INTO position_worst (position_id, worst_percent, updated_at)
            VALUES ($1, LEAST($2::double precision, 0), $3)
            ON CONFLICT (position_id) DO UPDATE SET
                worst_percent = LEAST(position_worst.worst_percent, EXCLUDED.worst_percent),
                updated_at = EXCLUDED.updated_at
            `, positionID, percent, time.Now())
	return err
}

// Closure is how a position ended, as Saxo lists it among the closed ones.
type Closure struct {
	Price   *float64
	Total   *float64 // what the sale brought: the amount at that price
	Profit  *float64
	Percent *float64 // of what it cost
	Reason  string   // why WATA sold it, or SaxoAPI when it did not
	At      time.Time
}

// RecordClosure completes the row of a position with how it ended: it is Closed. A position without a row gets none.
func (db *DB) RecordClosure(ctx context.Context, positionID string, c Closure) error {
	_, err := db.exec(ctx, `UPDATE turbo_data_position SET position_close_price = $1, position_profit_loss = $2, `+
		`position_total_close_price = $3, position_status = 'Closed', position_total_performance_percent = $4, `+
		`position_close_reason = $5, execution_time_close = $6 WHERE position_id = $7`,
		c.Price, c.Profit, c.Total, c.Percent, orNull(c.Reason), orNever(c.At), positionID)
	return err
}
