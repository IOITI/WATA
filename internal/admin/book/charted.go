package book

import (
	"context"
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// What a chart of the Data pages draws beside the prices: the positions open at some point of a period, oldest first.

const chartedPositions = 500

func (b *Book) charted(ctx context.Context, which string, target any, from, to time.Time, more ...any) ([]*pyjson.Object, error) {
	return b.DB.Objects(ctx, fmt.Sprintf(`SELECT %s FROM turbo_data_position
            WHERE %s
              AND execution_time_open < $3
              AND COALESCE(execution_time_close, now()) >= $2
            ORDER BY execution_time_open ASC, position_id ASC
            LIMIT %d`, positionColumns, which, chartedPositions), append([]any{target, from, to}, more...)...)
}

// OnTurbo are those of one recorded turbo, by Saxo's number of it.
func (b *Book) OnTurbo(ctx context.Context, uic any, from, to time.Time) ([]*pyjson.Object, error) {
	return b.charted(ctx, "instrument_uic = $1", uic, from, to)
}

// OnTurbosOf are those of any recorded turbo of an indice.
func (b *Book) OnTurbosOf(ctx context.Context, indice any, from, to time.Time) ([]*pyjson.Object, error) {
	return b.charted(ctx, "instrument_uic IN (SELECT uic FROM price_instrument WHERE indice = $1 AND role = 'turbo')", indice, from, to)
}

// OpenedBy are those a signal of an indice opened; every one of them when every is set (WATA trades that indice alone, and
// positions older than the signal journal are then of it too).
func (b *Book) OpenedBy(ctx context.Context, indice any, from, to time.Time, every bool) ([]*pyjson.Object, error) {
	return b.charted(ctx, `($4::bool OR position_id IN (
                      SELECT position_id FROM signal_journal WHERE indice = $1 AND position_id IS NOT NULL))`, indice, from, to, every)
}
