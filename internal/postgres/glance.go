package postgres

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/config"
)

// Glance is the database as the bot's commands see it: a connection opened for one command, on which PostgreSQL refuses
// to write, and these few statements, each a SELECT. A table that a service has not made yet reads as empty.
//
// Its questions are asked one after the other, within the context it was opened with. Once one has failed the next ones
// give nothing, and Err says why.
type Glance struct {
	ctx context.Context
	db  *DB
	err error
}

const (
	glanceConnects = 5 * time.Second
	glanceReads    = 10 * time.Second
)

// Look opens one on the configuration's database.
func Look(ctx context.Context, c *config.Config, log *slog.Logger) (*Glance, error) {
	db, err := Open(Address(c), Options{Max: 1, Settings: ReadOnly}, log)
	if err != nil {
		return nil, err
	}
	connecting, cancel := context.WithTimeout(ctx, glanceConnects)
	defer cancel()
	if err := db.Ping(connecting); err != nil {
		db.Close()
		return nil, err
	}
	return &Glance{ctx: ctx, db: db}, nil
}

// Err is why a question had no answer; nil when each had one.
func (g *Glance) Err() error { return g.err }

// Close closes the connection.
func (g *Glance) Close() { g.db.Close() }

// ask gives the rows of a statement, whose columns are T's fields, in their order. A column that may be NULL is a pointer.
func ask[T any](g *Glance, sql string, arguments ...any) []T {
	if g.err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(g.ctx, glanceReads)
	defer cancel()
	rows, err := all(ctx, g.db, pgx.RowToStructByPos[T], sql, arguments...)
	if err != nil && !noSuchTable(err) {
		g.err = err
	}
	return rows
}

// first is ask for the one row there may be; nil without one.
func first[T any](g *Glance, sql string, arguments ...any) *T {
	rows := ask[T](g, sql, arguments...)
	if len(rows) == 0 {
		return nil
	}
	return &rows[0]
}

// SeenService is what a service last said of itself (Beat): its figures are the JSON of an object.
type SeenService struct {
	Service string
	At      time.Time
	Version *string
	Figures *string
}

// Services are those that beat.
func (g *Glance) Services() []SeenService {
	return ask[SeenService](g, "SELECT service, beat_at, version, figures FROM service_heartbeat")
}

// SeenPause is since when no position is opened, nil while they are, and what paused them when the operator did not.
type SeenPause struct{ Since, AccountGuard, EdgeGuard *time.Time }

// Pause is the pause of new entries.
func (g *Glance) Pause() (pause SeenPause) {
	const operator, accountGuard, edgeGuard = "entries_paused_since", "entries_paused_by_account_guard", "entries_paused_by_edge_guard"
	type state struct {
		Key string
		At  *time.Time
	}
	for _, one := range ask[state](g, "SELECT key, value_time FROM trade_risk_state WHERE key = ANY($1::text[])",
		[]string{operator, accountGuard, edgeGuard}) {
		switch one.Key {
		case operator:
			pause.Since = one.At
		case accountGuard:
			pause.AccountGuard = one.At
		case edgeGuard:
			pause.EdgeGuard = one.At
		}
	}
	return pause
}

// SeenLogin is how long Saxo's login can be renewed, and since when it waits for the operator.
type SeenLogin struct{ RefreshExpires, NeedsAuthorization *time.Time }

// SaxoLogin is the login to an environment of Saxo's, live or simulation; nil when there was none yet.
func (g *Glance) SaxoLogin(environment string) *SeenLogin {
	return first[SeenLogin](g,
		"SELECT refresh_expires_at, needs_authorization_since FROM saxo_token WHERE environment = $1", environment)
}

// SeenState is when a service last wrote its state, and that state.
type SeenState struct {
	At    time.Time
	State string
}

// CapitalFeed is the state of the Capital.com feed; nil when it never ran.
func (g *Glance) CapitalFeed() *SeenState {
	return first[SeenState](g, "SELECT updated_at, state FROM capital_feed_state WHERE id = 1")
}

// Engine is the state of the TA engine; nil when it never ran.
func (g *Glance) Engine() *SeenState {
	return first[SeenState](g, "SELECT updated_at, state FROM ta_engine_state WHERE id = 1")
}

// SeenRecording is when the price recorder last wrote, and of how many instruments.
type SeenRecording struct {
	At   time.Time
	Bars int
}

// Recording is the price recorder's last; nil when it never ran.
func (g *Glance) Recording() *SeenRecording {
	return first[SeenRecording](g, "SELECT ts, bars FROM price_recorder_coverage ORDER BY ts DESC LIMIT 1")
}

// SeenPosition is an open position, with its live value once the position monitor has written one.
type SeenPosition struct {
	ID               string
	Direction, Name  *string
	Amount           *int
	OpenPrice        *float64
	OpenedAt         *time.Time
	Best             *float64
	Bid, Performance *float64
	QuotedAt         *time.Time
}

// OpenPositions are the open positions, the oldest first.
func (g *Glance) OpenPositions() []SeenPosition {
	return ask[SeenPosition](g, `
SELECT p.position_id, p.action, p.instrument_name, p.position_amount, p.position_open_price,
       p.execution_time_open, p.position_max_performance_percent,
       v.bid, v.performance_percent, v.observed_at
FROM turbo_data_position p
LEFT JOIN position_live_value v ON v.position_id = p.position_id
WHERE p.position_status = 'Open'
ORDER BY p.execution_time_open, p.position_id
`)
}

// Worst are the worst results the positions went through, by their id, of those that have one.
func (g *Glance) Worst(positionIDs []string) map[string]float64 {
	type worst struct {
		ID      string
		Percent float64
	}
	found := map[string]float64{}
	for _, one := range ask[worst](g, "SELECT position_id, worst_percent FROM position_worst WHERE position_id = ANY($1::text[])", positionIDs) {
		found[one.ID] = one.Percent
	}
	return found
}

// SeenTrade is a position that is closed.
type SeenTrade struct {
	Direction           *string
	OpenedAt, ClosedAt  *time.Time
	Performance, Profit *float64 // in percent, in euros
	Reason              *string
}

// ClosedBetween are the positions closed from one moment until another, in the order they closed.
func (g *Glance) ClosedBetween(from, until time.Time) []SeenTrade {
	return ask[SeenTrade](g, `
SELECT action, execution_time_open, execution_time_close, position_total_performance_percent,
       position_profit_loss, position_close_reason
FROM turbo_data_position
WHERE position_status = 'Closed' AND execution_time_close >= $1 AND execution_time_close < $2
ORDER BY execution_time_close, position_id
`, from, until)
}

// OpenedBetween is how many positions were opened from one moment until another.
func (g *Glance) OpenedBetween(from, until time.Time) int {
	counted := first[struct{ Opened int }](g,
		"SELECT COUNT(*) AS opened FROM turbo_data_position WHERE execution_time_open >= $1 AND execution_time_open < $2",
		from, until)
	if counted == nil {
		return 0
	}
	return counted.Opened
}

// SeenSignal is a signal the trader decided on, and what became of it.
type SeenSignal struct {
	Action, Index         *string
	Confidence            *float64
	ReceivedAt, DecidedAt *time.Time
	Outcome, Reason       *string
}

// LastSignals are the last ones decided on, the newest first.
func (g *Glance) LastSignals(count int) []SeenSignal {
	return ask[SeenSignal](g, `
SELECT action, indice, confidence, received_timestamp, decided_at, outcome, reason
FROM signal_journal
WHERE decided_at IS NOT NULL
ORDER BY decided_at DESC
LIMIT $1
`, count)
}
