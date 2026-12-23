package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the trader, the position monitor and the admin share of the risks taken, each in a container of its own: the last
// loss, and the pause of new entries. A moment under a key, which is there while it counts.
const (
	lastLoss           = "last_loss_timestamp"
	pausedSince        = "entries_paused_since"
	pausedByAccount    = "entries_paused_by_account_guard" // beside pausedSince, when the account guard paused them
	pausedByEdge       = "entries_paused_by_edge_guard"    // beside it, when the admin's edge guard did
	resumedAt          = "entries_resumed_at"
	keepTheFirstMoment = `
            INSERT INTO trade_risk_state (key, value_time) VALUES ($1, $2)
            ON CONFLICT (key) DO NOTHING
            `
	keepTheLastMoment = `
            INSERT INTO trade_risk_state (key, value_time) VALUES ($1, $2)
            ON CONFLICT (key) DO UPDATE SET value_time = EXCLUDED.value_time
            `
)

// RiskState is what the services share. A moment that has not come is the zero one.
type RiskState struct {
	LastLoss             time.Time // when a position was last found sold at a loss
	PausedSince          time.Time // when new entries were paused, while they are
	PausedByAccountGuard time.Time // when the account guard paused them, if it did
	PausedByEdgeGuard    time.Time // when the edge guard did
	ResumedAt            time.Time // when they were last resumed: the account guard's highest value is counted from then
}

// RiskState reads it, whole: what an entry is refused for is asked afresh each time.
func (db *DB) RiskState(ctx context.Context) (RiskState, error) {
	type kept struct {
		key string
		at  time.Time
	}
	rows, err := all(ctx, db, func(row pgx.CollectableRow) (k kept, err error) {
		err = row.Scan(&k.key, (*orNever)(&k.at))
		return k, err
	}, "SELECT key, value_time FROM trade_risk_state")
	var state RiskState
	for _, one := range rows {
		switch one.key {
		case lastLoss:
			state.LastLoss = one.at
		case pausedSince:
			state.PausedSince = one.at
		case pausedByAccount:
			state.PausedByAccountGuard = one.at
		case pausedByEdge:
			state.PausedByEdgeGuard = one.at
		case resumedAt:
			state.ResumedAt = one.at
		}
	}
	return state, err
}

// RecordLoss writes when a position was found sold at a loss, in the place of the loss before.
func (db *DB) RecordLoss(ctx context.Context, at time.Time) error {
	_, err := db.exec(ctx, keepTheLastMoment, lastLoss, at)
	return err
}

// PauseEntries pauses new entries. A pause already there keeps the moment it began.
func (db *DB) PauseEntries(ctx context.Context, at time.Time) error {
	_, err := db.exec(ctx, keepTheFirstMoment, pausedSince, at)
	return err
}

// PauseByAccountGuard pauses them as the operator does, and says that the account guard did.
func (db *DB) PauseByAccountGuard(ctx context.Context, at time.Time) error {
	if err := db.PauseEntries(ctx, at); err != nil {
		return err
	}
	_, err := db.exec(ctx, keepTheFirstMoment, pausedByAccount, at)
	return err
}

// PauseByEdgeGuard pauses them for the admin's edge guard, and says that it did, in one statement: only while they are not
// paused already (the operator's pause, or the account guard's, is never taken for its own), nor resumed since judgedAfter,
// the moment the judgement that asks for it starts from: a resume meanwhile wins. It says whether it paused them.
func (db *DB) PauseByEdgeGuard(ctx context.Context, at, judgedAfter time.Time) (bool, error) {
	written, err := all(ctx, db, pgx.RowTo[string], `
            INSERT INTO trade_risk_state (key, value_time)
            SELECT paused_key, $1::timestamptz FROM unnest($2::text[]) AS paused_key
            WHERE NOT EXISTS (SELECT 1 FROM trade_risk_state WHERE key = $3)
              AND NOT EXISTS (SELECT 1 FROM trade_risk_state WHERE key = $4 AND value_time > $5::timestamptz)
            ON CONFLICT (key) DO NOTHING
            RETURNING key
            `, at, []string{pausedSince, pausedByEdge}, pausedSince, resumedAt, judgedAfter)
	for _, key := range written {
		if key == pausedSince {
			return true, nil
		}
	}
	return false, err
}

// ResumeEntries ends the pause, whoever paused, and writes when.
func (db *DB) ResumeEntries(ctx context.Context) error {
	if _, err := db.exec(ctx, "DELETE FROM trade_risk_state WHERE key = ANY($1::text[])", []string{pausedSince, pausedByAccount, pausedByEdge}); err != nil {
		return err
	}
	_, err := db.exec(ctx, keepTheLastMoment, resumedAt, time.Now())
	return err
}
