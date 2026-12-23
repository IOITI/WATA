package postgres

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// Beat writes what a service says of itself on a timer: that it is alive, and its figures, which the admin's health and
// the deploy read.
func (db *DB) Beat(ctx context.Context, service string, started time.Time, version string, figures *pyjson.Object) error {
	text, err := pyjson.Marshal(figures, pyjson.Style{})
	if err != nil {
		return err
	}
	_, err = db.exec(ctx, `
            INSERT INTO service_heartbeat (service, beat_at, started_at, version, figures)
            VALUES ($1, $2, $3, $4, $5::jsonb)
            ON CONFLICT (service) DO UPDATE SET
                beat_at = EXCLUDED.beat_at,
                started_at = EXCLUDED.started_at,
                version = EXCLUDED.version,
                figures = EXCLUDED.figures
            `, service, time.Now(), started, version, string(text))
	return err
}
