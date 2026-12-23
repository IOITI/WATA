package postgres

import (
	"context"
	"time"
)

// LiveValue is the last price and result seen of an open position, for the admin's pages: nothing trades on it.
type LiveValue struct {
	PositionID string
	Bid        float64
	Percent    float64 // of what it cost
	SeenAt     time.Time
}

// ReplaceLiveValues makes the table hold these values, one a position, and no other: those of the positions that are no
// longer open go.
func (db *DB) ReplaceLiveValues(ctx context.Context, values []LiveValue) error {
	ids, bids := make([]string, len(values)), make([]float64, len(values))
	percents, seen := make([]float64, len(values)), make([]time.Time, len(values))
	for i, v := range values {
		ids[i], bids[i], percents[i], seen[i] = v.PositionID, v.Bid, v.Percent, v.SeenAt
	}
	_, err := db.exec(ctx, "DELETE FROM position_live_value WHERE NOT (position_id = ANY($1::text[]))", ids)
	if err != nil || len(values) == 0 {
		return err
	}
	_, err = db.exec(ctx, `
            INSERT INTO position_live_value (position_id, bid, performance_percent, observed_at)
            SELECT * FROM unnest($1::text[], $2::float8[], $3::float8[], $4::timestamptz[])
            ON CONFLICT (position_id) DO UPDATE SET
                bid = EXCLUDED.bid,
                performance_percent = EXCLUDED.performance_percent,
                observed_at = EXCLUDED.observed_at
            `, ids, bids, percents, seen)
	return err
}
