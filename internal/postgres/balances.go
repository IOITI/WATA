package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/pytime"
)

// RecordBalance keeps what the account was worth on a day, in the place of what was seen of it earlier that day.
//
// The daily report must not fail because of it: a failure is said in the log, and goes no further.
func (db *DB) RecordBalance(ctx context.Context, day pytime.Date, value float64) {
	_, err := db.exec(ctx, `
            INSERT INTO account_balance_history (date_day, total_value, recorded_at)
            VALUES ($1, $2, $3)
            ON CONFLICT (date_day) DO UPDATE SET
                total_value = EXCLUDED.total_value,
                recorded_at = EXCLUDED.recorded_at
            `, day.String(), value, time.Now())
	if err != nil {
		db.log.Error(fmt.Sprintf("Failed to record the account balance: %v", err))
	}
}

// HighestBalance is the highest value recorded since a moment, or ever for the zero one: the account guard's highest.
// It is nil when none was.
func (db *DB) HighestBalance(ctx context.Context, since time.Time) (*float64, error) {
	highest, _, err := one(ctx, db, pgx.RowTo[*float64], `
            SELECT MAX(total_value) FROM account_balance_history
            WHERE total_value IS NOT NULL AND ($1::timestamptz IS NULL OR recorded_at >= $1::timestamptz)
            `, orNever(since))
	return highest, err
}

// BalanceBefore is the last value recorded before a day: what the account was worth as it began. It is nil when none was.
func (db *DB) BalanceBefore(ctx context.Context, day pytime.Date) (*float64, error) {
	value, _, err := one(ctx, db, pgx.RowTo[*float64], `
            SELECT total_value FROM account_balance_history
            WHERE total_value IS NOT NULL AND date_day < $1::date
            ORDER BY date_day DESC LIMIT 1
            `, day.String())
	return value, err
}
