// Package postgres is WATA's database: the pool a service reads and writes through, its tables, and the queries of each
// group of them, a file a group.
//
// Python and Go write the same tables, side by side: the tables' definitions are the Python's, word for word, and a
// test holds them so.
package postgres

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// commandTimeout is how long a command may take, whatever its context allows, where its pool does not say.
	commandTimeout = 30 * time.Second
	connectTimeout = 10 * time.Second
	// A command given up is cancelled at the server, which then has this long to say so before its connection is
	// closed.
	cancelTimeout = 5 * time.Second
	// How long an idle connection over the least is kept.
	idleTimeout = 5 * time.Minute
)

// Options are a pool's: how many connections it holds, the settings of each one's session, and how long a command may
// take, 30 s when it does not say.
type Options struct {
	Min, Max int
	Settings map[string]string
	Within   time.Duration
	// Refused is told of each statement the server refused because the user may not (wata-shadow's, which reads live
	// tables it may not write); nil for no one.
	Refused func(statement string)
}

// ReadOnly are the settings of a pool that cannot write: the server refuses it.
var ReadOnly = map[string]string{"default_transaction_read_only": "on"}

// DB is the database, through a pool of connections. It opens them when they are needed, and again after a loss.
type DB struct {
	pool   *pgxpool.Pool
	within time.Duration // how long a command may take, whatever its context allows
	log    *slog.Logger
}

// Open makes a pool. It does not wait for the server, which may start later: Ping does.
func Open(dsn string, o Options, log *slog.Logger) (*DB, error) {
	settings, err := settingsOf(dsn)
	if err != nil {
		return nil, err
	}
	settings.MinConns, settings.MaxConns = int32(o.Min), int32(max(o.Max, 1))
	settings.MaxConnIdleTime = idleTimeout
	// A connection that the server closed is found out before it is used, whenever that was: a signal that comes just after a
	// restart of the database is then traded. It costs one exchange with the server, as giving a connection back does in Python.
	settings.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return true }
	connection := settings.ConnConfig
	connection.ConnectTimeout = connectTimeout
	for name, value := range o.Settings {
		connection.RuntimeParams[name] = value
	}
	connection.BuildContextWatcherHandler = func(c *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: c, DeadlineDelay: cancelTimeout}
	}
	if o.Refused != nil {
		connection.Tracer = denials{o.Refused}
	}
	settings.AfterConnect = func(_ context.Context, c *pgx.Conn) error {
		readInUTC(c.TypeMap())
		return nil
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), settings)
	if err != nil {
		return nil, fmt.Errorf("postgresql.dsn: %w", err)
	}
	return &DB{pool, cmp.Or(o.Within, commandTimeout), logging.Named(log, "src.database.postgres")}, nil
}

// settingsOf reads an address as asyncpg does, for the login: a password may stand there as it is, with a space in it or
// a % that escapes nothing, which pgx refuses.
func settingsOf(dsn string) (*pgxpool.Config, error) {
	scheme, address, _ := strings.Cut(dsn, "://")
	end := strings.IndexAny(address, "@/?#")
	hasLogin := end >= 0 && address[end] == '@'
	if hasLogin {
		user, password, _ := strings.Cut(address[:end], ":")
		login := url.User(pytext.Unquote(user))
		if password != "" {
			login = url.UserPassword(pytext.Unquote(user), pytext.Unquote(password))
		}
		dsn = scheme + "://" + login.String() + address[end:]
	}
	settings, err := pgxpool.ParseConfig(dsn)
	if err != nil && !hasLogin && strings.Contains(address, "@") {
		// Read as an address without a login, whose parts are then the password's: pgx's words would quote them.
		return nil, errors.New("postgresql.dsn: the address cannot be read: in a password, / ? # and @ are written %2F %3F %23 and %40")
	}
	if err != nil {
		return nil, fmt.Errorf("postgresql.dsn: %w", err)
	}
	return settings, nil
}

// readInUTC gives every moment read in UTC, and not in the zone of the machine.
func readInUTC(types *pgtype.Map) {
	moment := &pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}}
	types.RegisterType(moment)
	types.RegisterType(&pgtype.Type{Name: "_timestamptz", OID: pgtype.TimestamptzArrayOID, Codec: &pgtype.ArrayCodec{ElementType: moment}})
}

// Address is where the configuration says the database is, for Open.
func Address(c *config.Config) string {
	return c.Text("postgresql.dsn", "postgresql://wata:wata@localhost:5432/wata")
}

// Check says why FromConfig would refuse a configuration that passed its own checks.
func Check(c *config.Config) error {
	_, err := settingsOf(Address(c))
	return err
}

// FromConfig makes the pool the configuration describes.
func FromConfig(c *config.Config, log *slog.Logger) (*DB, error) {
	return Open(
		Address(c),
		Options{Min: c.Whole("postgresql.pool_min_size", 2), Max: c.Whole("postgresql.pool_max_size", 10)},
		log,
	)
}

// Occasional makes the pool of a program that rarely asks something: a connection opened when it does, and closed once
// nothing was asked for a while.
func Occasional(c *config.Config, log *slog.Logger) (*DB, error) {
	return Open(Address(c), Options{Max: 1}, log)
}

// ForLooking makes the pool of a program that shows what is there: a few connections of its own, on which the server refuses
// to write.
func ForLooking(c *config.Config, most int, log *slog.Logger) (*DB, error) {
	return Open(Address(c), Options{Min: 1, Max: most, Settings: ReadOnly}, log)
}

// Close closes the pool, once every connection is given back.
func (db *DB) Close() { db.pool.Close() }

// Ping says whether the server answers.
func (db *DB) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, db.within)
	defer cancel()
	return inWords(ctx, db.pool.Ping(ctx))
}

// exec runs a command, and says how many rows it changed.
func (db *DB) exec(ctx context.Context, sql string, arguments ...any) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, db.within)
	defer cancel()
	done, err := db.pool.Exec(ctx, sql, arguments...)
	return done.RowsAffected(), inWords(ctx, err)
}

// all runs a query and reads each of its rows with read.
func all[T any](ctx context.Context, db *DB, read pgx.RowToFunc[T], sql string, arguments ...any) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, db.within)
	defer cancel()
	rows, err := db.pool.Query(ctx, sql, arguments...)
	if err != nil {
		return nil, inWords(ctx, err)
	}
	found, err := pgx.CollectRows(rows, read)
	return found, inWords(ctx, err)
}

// one runs a query that gives a row at most, and reads it with read. there says whether it gave one.
func one[T any](ctx context.Context, db *DB, read pgx.RowToFunc[T], sql string, arguments ...any) (row T, there bool, err error) {
	rows, err := all(ctx, db, read, sql, arguments...)
	if len(rows) > 0 {
		row = rows[0]
	}
	return row, len(rows) > 0, err
}
