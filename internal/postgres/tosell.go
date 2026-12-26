package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ToSell is a position that is to be sold, and is not yet.
type ToSell struct {
	PositionID string
	Direction  string // long or short, "" while it is not known
	Reason     string // of the sale
	Since      time.Time
}

// ToSell are the positions that are to be sold, the first decided first.
func (db *DB) ToSell(ctx context.Context) ([]ToSell, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (one ToSell, err error) {
		err = row.Scan(&one.PositionID, (*orNull)(&one.Direction), (*orNull)(&one.Reason), &one.Since)
		return one, err
	}, "SELECT position_id, direction, reason, since FROM position_to_sell ORDER BY since, position_id")
}

// ReplaceToSell makes the table hold these, and no other. One that it holds already stays as it was first written.
func (db *DB) ReplaceToSell(ctx context.Context, wanted []ToSell) error {
	ids, directions := make([]string, len(wanted)), make([]string, len(wanted))
	reasons, since := make([]string, len(wanted)), make([]time.Time, len(wanted))
	for i, one := range wanted {
		ids[i], directions[i], reasons[i], since[i] = one.PositionID, one.Direction, one.Reason, one.Since
	}
	_, err := db.exec(ctx, `
            WITH ended AS (DELETE FROM position_to_sell WHERE position_id <> ALL($1::text[]))
            INSERT INTO position_to_sell (position_id, direction, reason, since)
            SELECT id, NULLIF(direction, ''), NULLIF(reason, ''), since
            FROM unnest($1::text[], $2::text[], $3::text[], $4::timestamptz[]) AS wanted(id, direction, reason, since)
            ON CONFLICT (position_id) DO NOTHING
            `, ids, directions, reasons, since)
	return err
}
