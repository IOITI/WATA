package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/pyjson"
)

// What the operator is shown of WATA when they ask its Telegram bot. It is only read, through a connection that cannot
// write (ReadOnly). What no service has made the table of yet reads as empty.

// shown is all for what is only shown.
func shown[T any](ctx context.Context, db *DB, read pgx.RowToFunc[T], sql string, arguments ...any) ([]T, error) {
	found, err := all(ctx, db, read, sql, arguments...)
	if noSuchTable(err) {
		return nil, nil
	}
	return found, err
}

// Heartbeat is what a service last said of itself on its timer.
type Heartbeat struct {
	At      time.Time
	Version string
	Figures *pyjson.Object
}

// Heartbeats are those of the services that beat, by their names.
func (db *DB) Heartbeats(ctx context.Context) (map[string]Heartbeat, error) {
	type named struct {
		service string
		Heartbeat
	}
	rows, err := shown(ctx, db, func(row pgx.CollectableRow) (n named, err error) {
		var figures string
		err = row.Scan(&n.service, &n.At, (*orNull)(&n.Version), (*orNull)(&figures))
		n.Figures = objectOf(figures)
		return n, err
	}, "SELECT service, beat_at, version, figures FROM service_heartbeat")
	beats := make(map[string]Heartbeat, len(rows))
	for _, one := range rows {
		beats[one.service] = one.Heartbeat
	}
	return beats, err
}

// ShownRiskState is RiskState for whoever only shows it.
func (db *DB) ShownRiskState(ctx context.Context) (RiskState, error) {
	state, err := db.RiskState(ctx)
	if noSuchTable(err) {
		return RiskState{}, nil
	}
	return state, err
}

// Sign is the last sign of a service that writes a row of its own as it works: the zero one when it never ran.
type Sign struct {
	At    time.Time
	State string
}

func (db *DB) sign(ctx context.Context, table string) (last Sign, err error) {
	signs, err := shown(ctx, db, pgx.RowToStructByPos[Sign], "SELECT updated_at, state FROM "+table+" WHERE id = 1")
	if len(signs) > 0 {
		last = signs[0]
	}
	return last, err
}

// CapitalFeedSign is that of the Capital.com feed.
func (db *DB) CapitalFeedSign(ctx context.Context) (Sign, error) {
	return db.sign(ctx, "capital_feed_state")
}

// EngineSign is that of the TA engine.
func (db *DB) EngineSign(ctx context.Context) (Sign, error) { return db.sign(ctx, "ta_engine_state") }

// RecorderSign is when the last ten seconds that the recorder of Saxo's prices wrote began, and how many bars they had. The
// moment is the zero one when it never ran.
func (db *DB) RecorderSign(ctx context.Context) (at time.Time, bars int, err error) {
	type written struct {
		At   time.Time
		Bars int
	}
	last, err := shown(ctx, db, pgx.RowToStructByPos[written], "SELECT ts, bars FROM price_recorder_coverage ORDER BY ts DESC LIMIT 1")
	if len(last) > 0 {
		at, bars = last[0].At, last[0].Bars
	}
	return at, bars, err
}

// ShownPosition is a position WATA holds, with the last value seen of it.
type ShownPosition struct {
	ID          string
	Direction   string // long or short
	Name        string
	Amount      *int
	OpenPrice   *float64
	OpenedAt    time.Time
	Best, Worst *float64 // of its results, in percent of what it cost
	Bid         *float64 // the last one seen, with the result it makes, and when; none before the first
	Percent     *float64
	SeenAt      time.Time
}

// ShownPositions are the open ones, the oldest first.
func (db *DB) ShownPositions(ctx context.Context) ([]ShownPosition, error) {
	positions, err := shown(ctx, db, func(row pgx.CollectableRow) (p ShownPosition, err error) {
		err = row.Scan(&p.ID, (*orNull)(&p.Direction), (*orNull)(&p.Name), &p.Amount, &p.OpenPrice, (*orNever)(&p.OpenedAt), &p.Best,
			&p.Bid, &p.Percent, (*orNever)(&p.SeenAt))
		return p, err
	}, `
SELECT p.position_id, p.action, p.instrument_name, p.position_amount, p.position_open_price,
       p.execution_time_open, p.position_max_performance_percent,
       v.bid, v.performance_percent, v.observed_at
FROM turbo_data_position p
LEFT JOIN position_live_value v ON v.position_id = p.position_id
WHERE p.position_status = 'Open'
ORDER BY p.execution_time_open, p.position_id
`)
	if err != nil || len(positions) == 0 {
		return nil, err
	}
	ids := make([]string, len(positions))
	for i, p := range positions {
		ids[i] = p.ID
	}
	type worst struct {
		ID      string
		Percent float64
	}
	kept, err := shown(ctx, db, pgx.RowToStructByPos[worst], "SELECT position_id, worst_percent FROM position_worst WHERE position_id = ANY($1::text[])", ids)
	if err != nil {
		return nil, err
	}
	worsts := make(map[string]*float64, len(kept))
	for _, one := range kept {
		worsts[one.ID] = &one.Percent
	}
	for i := range positions {
		positions[i].Worst = worsts[positions[i].ID]
	}
	return positions, nil
}

// ShownClosure is a position that ended.
type ShownClosure struct {
	Direction          string
	OpenedAt, ClosedAt time.Time
	Percent, Profit    *float64
	Reason             string
}

// ClosuresBetween are the positions closed from one moment until another, in the order they closed.
func (db *DB) ClosuresBetween(ctx context.Context, from, until time.Time) ([]ShownClosure, error) {
	return shown(ctx, db, func(row pgx.CollectableRow) (c ShownClosure, err error) {
		err = row.Scan((*orNull)(&c.Direction), (*orNever)(&c.OpenedAt), &c.ClosedAt, &c.Percent, &c.Profit, (*orNull)(&c.Reason))
		return c, err
	}, `
SELECT action, execution_time_open, execution_time_close, position_total_performance_percent,
       position_profit_loss, position_close_reason
FROM turbo_data_position
WHERE position_status = 'Closed' AND execution_time_close >= $1 AND execution_time_close < $2
ORDER BY execution_time_close, position_id
`, from, until)
}

// OpenedBetween is how many positions were opened from one moment until another.
func (db *DB) OpenedBetween(ctx context.Context, from, until time.Time) (int, error) {
	opened, err := shown(ctx, db, pgx.RowTo[int],
		"SELECT COUNT(*) AS opened FROM turbo_data_position WHERE execution_time_open >= $1 AND execution_time_open < $2", from, until)
	if len(opened) == 0 {
		return 0, err
	}
	return opened[0], err
}

// LastDecisions are the last signals the trader decided on, the newest first, with what it did: nothing of their ids, nor
// of the moments they say themselves.
func (db *DB) LastDecisions(ctx context.Context, most int) ([]Decision, error) {
	return shown(ctx, db, func(row pgx.CollectableRow) (d Decision, err error) {
		err = row.Scan((*orNull)(&d.Action), (*orNull)(&d.Index), &d.Confidence, (*orNever)(&d.ReceivedAt), &d.DecidedAt,
			(*orNull)(&d.Outcome), (*orNull)(&d.Reason))
		return d, err
	}, `
SELECT action, indice, confidence, received_timestamp, decided_at, outcome, reason
FROM signal_journal
WHERE decided_at IS NOT NULL
ORDER BY decided_at DESC
LIMIT $1
`, most)
}
