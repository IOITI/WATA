package edgeguard

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// mostRows is the most positions that one reading gives.
const mostRows = 20000

// Records are what Edge Watch reads of WATA's database, and the one thing it writes there.
type Records interface {
	// ResumedAt is when entries were last resumed, zero when they never were.
	ResumedAt(ctx context.Context) (time.Time, error)
	// ClosedSince are the positions closed from a moment on, in the order they closed, but for those opened from a signal
	// of the rules left out.
	ClosedSince(ctx context.Context, since time.Time, leavingOut []string) ([]*pyjson.Object, error)
	// RulesClosedSince are those opened from a signal of the rules, each with its rule_id, in the order they closed.
	RulesClosedSince(ctx context.Context, rules []string, since time.Time) ([]*pyjson.Object, error)
	// Pause pauses new entries for the guard, unless they are paused already or were resumed after judgedAfter.
	Pause(ctx context.Context, at, judgedAfter time.Time) (bool, error)
}

// Database is Records as PostgreSQL holds them: read by the connections that may not write, the pause by the one that does.
type Database struct{ Reader, Writer *postgres.DB }

func (d Database) ResumedAt(ctx context.Context) (time.Time, error) {
	state, err := d.Reader.RiskState(ctx)
	return state.ResumedAt, err
}

func (d Database) Pause(ctx context.Context, at, judgedAfter time.Time) (bool, error) {
	return d.Writer.PauseByEdgeGuard(ctx, at, judgedAfter)
}

func (d Database) ClosedSince(ctx context.Context, since time.Time, leavingOut []string) ([]*pyjson.Object, error) {
	query := func(apart string, given ...any) ([]*pyjson.Object, error) {
		return d.Reader.StrictObjects(ctx, fmt.Sprintf(`
            SELECT p.position_id, p.execution_time_close, p.position_total_performance_percent
            FROM turbo_data_position p
            WHERE p.position_status = 'Closed' AND p.execution_time_close >= $1
              AND p.position_total_performance_percent IS NOT NULL%s
            ORDER BY p.execution_time_close ASC, p.position_id ASC
            LIMIT %d`, apart, mostRows), given...)
	}
	if len(leavingOut) == 0 {
		return query("", since)
	}
	rows, err := query(`
              AND NOT EXISTS (
                  SELECT 1 FROM signal_journal j JOIN ta_signal s ON s.signal_uuid = j.signal_uuid
                  WHERE j.position_id = p.position_id AND s.rule_id = ANY($2::text[])
              )`, since, leavingOut)
	if postgres.NotMade(err) {
		// The engine never ran: no position came from a rule's signal.
		return query("", since)
	}
	return rows, err
}

func (d Database) RulesClosedSince(ctx context.Context, rules []string, since time.Time) ([]*pyjson.Object, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	rows, err := d.Reader.Objects(ctx, fmt.Sprintf(`
            SELECT DISTINCT ON (p.position_id) s.rule_id, p.position_id, p.execution_time_close,
                   p.position_total_performance_percent
            FROM ta_signal s
            JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
            JOIN turbo_data_position p ON p.position_id = j.position_id
            WHERE s.rule_id = ANY($1::text[]) AND p.position_status = 'Closed' AND p.execution_time_close >= $2
              AND p.position_total_performance_percent IS NOT NULL
            ORDER BY p.position_id ASC, s.raised_at ASC
            LIMIT %d`, mostRows), rules, since)
	slices.SortStableFunc(rows, func(a, b *pyjson.Object) int {
		closedA, _ := a.Get("execution_time_close").(time.Time)
		closedB, _ := b.Get("execution_time_close").(time.Time)
		return cmp.Or(closedA.Compare(closedB), cmp.Compare(pytext.Str(a.Get("position_id")), pytext.Str(b.Get("position_id"))))
	})
	return rows, err
}
