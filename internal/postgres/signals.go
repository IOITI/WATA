package postgres

import (
	"context"
	"time"
)

// Decision is what the trader did with a signal it received.
type Decision struct {
	SignalUUID string
	Action     string // long, short, close-position...
	Index      string // the index it is for, us100
	Confidence *float64
	SignalAt   time.Time // the moment the signal says it is of: its bar's
	ReceivedAt time.Time // by the web server
	AlertAt    time.Time // when it was raised, in TradingView or by the engine
	DecidedAt  time.Time
	Outcome    string // executed, closed, refused, failed or ignored
	Reason     string
	PositionID string
	OrderID    string
}

// RecordDecision writes a signal's row in the journal. One that has its row keeps it as it is.
//
// When it was raised is written after it, in a table of its own: a signal that does not say it, or whose text for it
// cannot be read, keeps its row all the same.
func (db *DB) RecordDecision(ctx context.Context, d Decision) error {
	_, err := db.exec(ctx, `
            INSERT INTO signal_journal
                (signal_uuid, action, indice, confidence, signal_timestamp, received_timestamp,
                 decided_at, outcome, reason, position_id, order_id)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
            ON CONFLICT (signal_uuid) DO NOTHING
            `, d.SignalUUID, orNull(d.Action), orNull(d.Index), d.Confidence, orNever(d.SignalAt), orNever(d.ReceivedAt),
		orNever(d.DecidedAt), orNull(d.Outcome), orNull(d.Reason), orNull(d.PositionID), orNull(d.OrderID))
	if err != nil || d.AlertAt.IsZero() {
		return err
	}
	_, err = db.exec(ctx, `
                INSERT INTO signal_alert_time (signal_uuid, alert_timestamp) VALUES ($1, $2)
                ON CONFLICT (signal_uuid) DO NOTHING
                `, d.SignalUUID, d.AlertAt)
	return err
}
