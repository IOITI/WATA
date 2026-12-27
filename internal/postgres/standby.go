package postgres

import (
	"github.com/jackc/pgx/v5"

	"context"
	"time"
)

// Where WATA has several servers, each row is copied to the others as it is written, and the leader's PostgreSQL answers a
// commit once the server that would take over has it (internal/cluster). What follows is for the few things that this server
// may only do once the other one knows of them: were it frozen for a minute by whoever hosts it, it would wake up in the
// middle of what it was doing, while the other one has taken over.

// confirmedWithin is how long a row has to reach the server that would take over. One that answers no more is struck off within
// some five seconds, and waited for no more: what was held back goes on then.
const confirmedWithin = 8 * time.Second

// Confirmed does a write, and gives no error only once the server that would take over has it too, or when none would.
//
// PostgreSQL has a trap here. Asked to stop while a commit waits for the other server, as it is when a context ends, it
// answers that all went well: the row is written, but here alone, and may never reach anybody else. So a write that came
// through once its time had run out is not confirmed.
func (db *DB) Confirmed(ctx context.Context, write func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, min(confirmedWithin, db.within))
	defer cancel()
	if err := write(ctx); err != nil {
		return err
	}
	if late := ctx.Err(); late != nil {
		return &failure{"The server that would take over did not confirm it in time.", late}
	}
	return nil
}

// ConfirmRequest keeps a request made to Saxo as RecordRequest does, confirmed.
func (db *DB) ConfirmRequest(ctx context.Context, r OrderRequest) error {
	return db.Confirmed(ctx, func(ctx context.Context) error { return db.RecordRequest(ctx, r) })
}

// StandbyHears says why what is written here may not reach the server that would take over, nil when it does or when none
// would. It writes a word in the database's own log, and in no table.
func (db *DB) StandbyHears(ctx context.Context) error {
	return db.Confirmed(ctx, func(ctx context.Context) error {
		_, err := db.exec(ctx, "SELECT pg_logical_emit_message(true, 'wata', 'heard')")
		return err
	})
}

// HereAlone are the settings of a pool whose rows no other server is waited for: prices, which come every ten seconds and must
// not be held back. On a WATA of one server they change nothing.
var HereAlone = map[string]string{"synchronous_commit": "local"}

// Written is how far this database is written, and Holds whether one that is a copy holds all of it: whoever reads the copy then
// sees what was here.
func (db *DB) Written(ctx context.Context) (string, error) {
	at, _, err := one(ctx, db, pgx.RowTo[string], "SELECT pg_current_wal_lsn()::text")
	return at, err
}

// Holds says so of this database.
func (db *DB) Holds(ctx context.Context, written string) (bool, error) {
	is, _, err := one(ctx, db, pgx.RowTo[bool], "SELECT coalesce(CASE WHEN pg_is_in_recovery() THEN pg_last_wal_replay_lsn() ELSE pg_current_wal_lsn() END >= $1::text::pg_lsn, false)", written)
	return is, err
}

// Unbroken is the same twice when nobody's read was cut in between: the server went on all the while (its checkpointer starts again
// after a crash too), and as a copy it cancelled no read that stood in the way of what the leader wrote.
func (db *DB) Unbroken(ctx context.Context) (string, error) {
	since, _, err := one(ctx, db, pgx.RowTo[string], `SELECT coalesce((SELECT max(backend_start) FROM pg_stat_activity WHERE backend_type = 'checkpointer'), pg_postmaster_start_time())::text
		|| ' ' || (SELECT coalesce(sum(confl_tablespace + confl_lock + confl_snapshot + confl_bufferpin + confl_deadlock), 0) FROM pg_stat_database_conflicts)`)
	return since, err
}
