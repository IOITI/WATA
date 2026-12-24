package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// What wata-shadow asks of the database: a user that reads the live tables and writes in schemas of its own alone.

// ShadowUser is the database's user of wata-shadow.
const ShadowUser = "wata_shadow"

// ShadowSchema holds what wata-shadow keeps of its own; a role's copies of live tables are in ShadowSchema + "_" + role.
const ShadowSchema = "shadow"

type denials struct{ told func(string) }

type asked struct{}

func (r denials) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, asked{}, q.SQL)
}

func (r denials) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, end pgx.TraceQueryEndData) {
	const insufficientPrivilege, readOnly = "42501", "25006"
	var no *pgconn.PgError
	if errors.As(end.Err, &no) && (no.Code == insufficientPrivilege || no.Code == readOnly) {
		statement, _ := ctx.Value(asked{}).(string)
		r.told(what(statement))
	}
}

var changes = regexp.MustCompile(`(?i)\b(INSERT\s+INTO|UPDATE|DELETE\s+FROM|TRUNCATE|CREATE|ALTER|DROP)\s+([a-z_][a-z_0-9.]*)`)

// what says of a statement what it would have changed, without any of its values.
func what(statement string) string {
	if found := changes.FindStringSubmatch(statement); found != nil {
		return strings.ToUpper(strings.Join(strings.Fields(found[1]), " ")) + " " + found[2]
	}
	return "a statement"
}

// ShadowPrivileges says why this connection could change what is live, one line for each reason; none when it cannot. A
// program that runs beside the services starts only when there is none.
func (db *DB) ShadowPrivileges(ctx context.Context) ([]string, error) {
	return all(ctx, db, pgx.RowTo[string], `
		WITH me AS (SELECT * FROM pg_roles WHERE rolname = current_user),
		live AS (SELECT c.oid, n.nspname || '.' || c.relname AS name, c.relkind, c.relowner FROM pg_class c
		         JOIN pg_namespace n ON n.oid = c.relnamespace
		         WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
		           AND n.nspname <> $2 AND n.nspname NOT LIKE $2 || '\_%')
		SELECT 'the database user is ' || current_user || ', not ' || $1 WHERE current_user <> $1
		UNION ALL SELECT 'the user is a superuser' FROM me WHERE rolsuper
		UNION ALL SELECT 'the user may make roles or databases' FROM me WHERE rolcreaterole OR rolcreatedb
		UNION ALL SELECT 'the user passes by row security, or may replicate' FROM me WHERE rolbypassrls OR rolreplication
		UNION ALL SELECT 'the user is a member of ' || r.rolname FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.roleid
		          WHERE m.member = (SELECT oid FROM me)
		UNION ALL SELECT 'the user owns the database' FROM pg_database
		          WHERE datname = current_database() AND datdba = (SELECT oid FROM me)
		UNION ALL SELECT 'the user may create in schema ' || nspname FROM pg_namespace
		          WHERE nspname NOT LIKE 'pg\_%' AND nspname <> $2 AND nspname NOT LIKE $2 || '\_%'
		            AND has_schema_privilege(current_user, oid, 'CREATE')
		UNION ALL SELECT 'the user may write ' || name FROM live
		          WHERE relkind IN ('r', 'p', 'v', 'm', 'f')
		            AND (has_table_privilege(current_user, oid, 'INSERT, UPDATE, DELETE, TRUNCATE')
		                 OR has_any_column_privilege(current_user, oid, 'INSERT, UPDATE'))
		UNION ALL SELECT 'the user may change the sequence ' || name FROM live
		          WHERE relkind = 'S' AND has_sequence_privilege(current_user, oid, 'USAGE, UPDATE')
		ORDER BY 1 LIMIT 20`, ShadowUser, ShadowSchema)
}

// ShadowTables makes the tables wata-shadow keeps of its own.
func (db *DB) ShadowTables(ctx context.Context) error {
	_, err := db.exec(ctx, `
		CREATE TABLE IF NOT EXISTS shadow.said (
		    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY, role TEXT NOT NULL, at TIMESTAMPTZ NOT NULL,
		    kind TEXT NOT NULL, detail TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS shadow.refused (
		    role TEXT NOT NULL, day DATE NOT NULL, what TEXT NOT NULL, times BIGINT NOT NULL,
		    first_at TIMESTAMPTZ NOT NULL, last_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (role, day, what));
		CREATE TABLE IF NOT EXISTS shadow.usage (
		    role TEXT NOT NULL, started_at TIMESTAMPTZ NOT NULL, seen_at TIMESTAMPTZ NOT NULL, requests BIGINT NOT NULL,
		    waited_ms BIGINT NOT NULL, refused_requests BIGINT NOT NULL, peak_rss_kb BIGINT NOT NULL,
		    cpu_seconds DOUBLE PRECISION NOT NULL, PRIMARY KEY (role, started_at));
		CREATE TABLE IF NOT EXISTS shadow.seen (position_id TEXT NOT NULL, bid DOUBLE PRECISION NOT NULL, at TIMESTAMPTZ NOT NULL);
		CREATE INDEX IF NOT EXISTS idx_seen_at ON shadow.seen (at);
		CREATE TABLE IF NOT EXISTS shadow.compared (role TEXT NOT NULL, at TIMESTAMPTZ NOT NULL, what TEXT NOT NULL,
		    same BOOLEAN NOT NULL, live TEXT NOT NULL, shadow TEXT NOT NULL, not_why TEXT NOT NULL);`)
	return err
}

// LikeLive makes, in the schema the connection writes first in, copies of the live tables named, empty, and their indexes.
// It refuses when that schema is not one of wata-shadow's.
func (db *DB) LikeLive(ctx context.Context, tables []string) error {
	first, _, err := one(ctx, db, pgx.RowTo[string], "SELECT coalesce(current_schema(), '')")
	if err != nil {
		return err
	}
	if !strings.HasPrefix(first, ShadowSchema+"_") {
		return fmt.Errorf("tables would be made in the schema %q, which is not wata-shadow's", first)
	}
	statements, err := definitions(tables)
	if err != nil {
		return err
	}
	_, err = db.exec(ctx, strings.Join(statements, ";\n"))
	return err
}

var defines = regexp.MustCompile(`^CREATE (?:TABLE IF NOT EXISTS ([a-z_0-9]+)|(?:UNIQUE )?INDEX IF NOT EXISTS [a-z_0-9]+ ON ([a-z_0-9]+))\b`)

// definitions gives the statements of the live tables named, from the services' own.
func definitions(tables []string) ([]string, error) {
	var found []string
	made := map[string]bool{}
	for _, schema := range []string{vaultSchema, tradingSchema, pricesSchema, capitalSchema, engineSchema} {
		var bare []string
		for line := range strings.Lines(schema) {
			line, _, _ = strings.Cut(line, "--")
			bare = append(bare, strings.TrimRight(line, " \n"))
		}
		for statement := range strings.SplitSeq(strings.Join(bare, "\n"), ";") {
			statement = strings.TrimSpace(statement)
			of := defines.FindStringSubmatch(statement)
			if of == nil || !slices.Contains(tables, of[1]+of[2]) {
				continue
			}
			made[of[1]] = true
			found = append(found, statement)
		}
	}
	for _, table := range tables {
		if !made[table] {
			return nil, fmt.Errorf("no definition of the table %s", table)
		}
	}
	return found, nil
}

// ShadowSay keeps what a service beside the live one would have told the operator, or did instead of doing.
func (db *DB) ShadowSay(ctx context.Context, role, kind, detail string) error {
	_, err := db.exec(ctx, "INSERT INTO shadow.said (role, at, kind, detail) VALUES ($1, $2, $3, $4)", role, time.Now().UTC(), kind, detail)
	return err
}

// ShadowRefused notes that the database refused a write.
func (db *DB) ShadowRefused(ctx context.Context, role, statement string) error {
	now := time.Now().UTC()
	_, err := db.exec(ctx, `
		INSERT INTO shadow.refused (role, day, what, times, first_at, last_at) VALUES ($1, $2::timestamptz::date, $3, 1, $2, $2)
		ON CONFLICT (role, day, what) DO UPDATE SET times = shadow.refused.times + 1, last_at = EXCLUDED.last_at`, role, now, statement)
	return err
}

// ShadowUsage is what one run of a role has used so far.
type ShadowUsage struct {
	Role                             string
	StartedAt, SeenAt                time.Time
	Requests, WaitedMS, Refused, RSS int64 // RSS is the most memory it held, in kB
	CPU                              float64
}

// NoteShadowUsage writes it.
func (db *DB) NoteShadowUsage(ctx context.Context, u ShadowUsage) error {
	_, err := db.exec(ctx, `
		INSERT INTO shadow.usage VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (role, started_at) DO UPDATE SET seen_at = $3, requests = $4, waited_ms = $5, refused_requests = $6,
		    peak_rss_kb = $7, cpu_seconds = $8`,
		u.Role, u.StartedAt, u.SeenAt, u.Requests, u.WaitedMS, u.Refused, u.RSS, u.CPU)
	return err
}

// ShadowUsages gives the runs seen in a period.
func (db *DB) ShadowUsages(ctx context.Context, from, to time.Time) ([]ShadowUsage, error) {
	return all(ctx, db, pgx.RowToStructByPos[ShadowUsage], `
		SELECT role, started_at, seen_at, requests, waited_ms, refused_requests, peak_rss_kb, cpu_seconds FROM shadow.usage
		WHERE seen_at >= $1 AND started_at < $2 ORDER BY role, started_at`, from, to)
}

// ShadowCount is so many lines of one kind.
type ShadowCount struct {
	Role, What string
	Times      int64
}

// ShadowNotes counts what was kept unsaid and the writes refused in a period.
func (db *DB) ShadowNotes(ctx context.Context, from, to time.Time) (said, refused []ShadowCount, err error) {
	if said, err = all(ctx, db, pgx.RowToStructByPos[ShadowCount], `
		SELECT role, kind, count(*) FROM shadow.said WHERE at >= $1 AND at < $2 GROUP BY 1, 2 ORDER BY 1, 2`, from, to); err != nil {
		return nil, nil, err
	}
	refused, err = all(ctx, db, pgx.RowToStructByPos[ShadowCount], `
		SELECT role, what, sum(times)::bigint FROM shadow.refused WHERE day >= $1::timestamptz::date AND day < $2::timestamptz::date
		GROUP BY 1, 2 ORDER BY 1, 2`, from, to)
	return said, refused, err
}

// Journaled is a signal as a trader's journal has it.
type Journaled struct {
	UUID, Action, Index, Outcome, Reason string
	ReceivedAt, DecidedAt                time.Time
}

// Asked is one request to Saxo's order endpoint, as a service's records have it.
type Asked struct {
	By, Purpose, SignalUUID, PositionID, Side, Outcome, Reason, Error string
	At                                                                time.Time
	UIC                                                               int
	Amount, Price                                                     float64
}

// ofSchema refuses a name that is not a schema of the live tables or of wata-shadow's, which goes into a statement.
var ofSchema = regexp.MustCompile(`^(public|shadow(_[a-z_]+)?)$`)

// JournalOf reads the journal of a schema, of the signals received in a period.
func (db *DB) JournalOf(ctx context.Context, schema string, from, to time.Time) ([]Journaled, error) {
	if !ofSchema.MatchString(schema) {
		return nil, fmt.Errorf("no schema to read: %q", schema)
	}
	found, err := all(ctx, db, pgx.RowToStructByPos[Journaled], fmt.Sprintf(`
		SELECT signal_uuid, coalesce(action, ''), coalesce(indice, ''), coalesce(outcome, ''), coalesce(reason, ''),
		       coalesce(received_timestamp, decided_at), decided_at
		FROM %s.signal_journal WHERE coalesce(received_timestamp, decided_at) >= $1 AND coalesce(received_timestamp, decided_at) < $2
		ORDER BY 6, 1`, schema), from, to)
	if noSuchTable(err) {
		return nil, nil
	}
	return found, err
}

// RequestsOf reads the order requests of a schema in a period.
func (db *DB) RequestsOf(ctx context.Context, schema string, from, to time.Time) ([]Asked, error) {
	if !ofSchema.MatchString(schema) {
		return nil, fmt.Errorf("no schema to read: %q", schema)
	}
	found, err := all(ctx, db, pgx.RowToStructByPos[Asked], fmt.Sprintf(`
		SELECT coalesce(recorded_by, ''), coalesce(purpose, ''), coalesce(signal_uuid, ''), coalesce(position_id, ''),
		       coalesce(buy_sell, ''), coalesce(outcome, ''), coalesce(reason, ''), coalesce(error_message, ''),
		       requested_at, coalesce(instrument_uic, 0), coalesce(amount, 0), coalesce(price_seen, 0)
		FROM %s.order_request WHERE requested_at >= $1 AND requested_at < $2 ORDER BY requested_at, request_id`, schema), from, to)
	if noSuchTable(err) {
		return nil, nil
	}
	return found, err
}

// Raised is a signal as a TA engine journaled it.
type Raised struct {
	Rule, Name, Key, Action, Mode, Outcome string
	Bar, BarClosedAt, RaisedAt             time.Time
	Confidence                             float64
}

// RaisedOf reads the signals of a schema's engine, of the bars closed in a period.
func (db *DB) RaisedOf(ctx context.Context, schema string, from, to time.Time) ([]Raised, error) {
	if !ofSchema.MatchString(schema) {
		return nil, fmt.Errorf("no schema to read: %q", schema)
	}
	found, err := all(ctx, db, pgx.RowToStructByPos[Raised], fmt.Sprintf(`
		SELECT rule_id, rule_name, alert_key, coalesce(action, ''), mode, outcome, bar_time, bar_closed_at, raised_at,
		       coalesce(confidence, -1)
		FROM %s.ta_signal WHERE bar_closed_at >= $1 AND bar_closed_at < $2 ORDER BY bar_closed_at, rule_id, alert_key`, schema), from, to)
	if noSuchTable(err) {
		return nil, nil
	}
	return found, err
}

// Seen is a quote the shadow's monitor judged a position on.
type Seen struct {
	PositionID string
	Bid        float64
	At         time.Time
}

// ShadowSaw keeps them.
func (db *DB) ShadowSaw(ctx context.Context, quotes []Seen) error {
	ids, bids, at := make([]string, len(quotes)), make([]float64, len(quotes)), make([]time.Time, len(quotes))
	for i, q := range quotes {
		ids[i], bids[i], at[i] = q.PositionID, q.Bid, q.At.UTC()
	}
	_, err := db.exec(ctx, "INSERT INTO shadow.seen SELECT * FROM unnest($1::text[], $2::double precision[], $3::timestamptz[])", ids, bids, at)
	return err
}

// ShadowSawIn reads those of a period.
func (db *DB) ShadowSawIn(ctx context.Context, from, to time.Time) ([]Seen, error) {
	return all(ctx, db, pgx.RowToStructByPos[Seen], "SELECT position_id, bid, at FROM shadow.seen WHERE at >= $1 AND at < $2 ORDER BY at", from, to)
}

// Verdict is one comparison a shadow made itself, as it ran: of what its live service answers or keeps nowhere else.
type Verdict struct {
	Role         string
	At           time.Time
	What         string
	Same         bool
	Live, Shadow string
	Not          string // why it could not be compared, when it could not
}

// ShadowCompared keeps one.
func (db *DB) ShadowCompared(ctx context.Context, v Verdict) error {
	_, err := db.exec(ctx, "INSERT INTO shadow.compared VALUES ($1, $2, $3, $4, $5, $6, $7)", v.Role, v.At.UTC(), v.What, v.Same, v.Live, v.Shadow, v.Not)
	return err
}

// ShadowComparedIn reads those of a role in a period.
func (db *DB) ShadowComparedIn(ctx context.Context, role string, from, to time.Time) ([]Verdict, error) {
	return all(ctx, db, pgx.RowToStructByPos[Verdict], `
		SELECT role, at, what, same, live, shadow, not_why FROM shadow.compared WHERE role = $1 AND at >= $2 AND at < $3 ORDER BY at`, role, from, to)
}

// FeedBar is a ten-second bar of the feed's table, with its instrument's name; a price it has none of is nil.
type FeedBar struct {
	Label                              string
	Start                              time.Time
	BidOpen, BidHigh, BidLow, BidClose float64
	AskOpen, AskHigh, AskLow, AskClose *float64
	Updates                            int
}

// ShadowFeedBars are the feed's bars of a period.
func (db *DB) ShadowFeedBars(ctx context.Context, from, to time.Time) ([]FeedBar, error) {
	return all(ctx, db, pgx.RowToStructByPos[FeedBar], `
		SELECT i.label, b.ts, b.bid_open, b.bid_high, b.bid_low, b.bid_close, b.ask_open, b.ask_high, b.ask_low, b.ask_close, b.updates::int
		FROM public.capital_bar_10s b JOIN public.capital_instrument i ON i.id = b.instrument_id
		WHERE b.ts >= $1 AND b.ts < $2 ORDER BY b.ts, i.label`, from, to)
}

// ShadowFeedTimes are the ten seconds the feed lived through in a period.
func (db *DB) ShadowFeedTimes(ctx context.Context, from, to time.Time) ([]time.Time, error) {
	return all(ctx, db, pgx.RowTo[time.Time], "SELECT ts FROM public.capital_coverage WHERE ts >= $1 AND ts < $2 ORDER BY ts", from, to)
}

// RecorderBar is a ten-second bar of the recorder's tables, with what Saxo calls its instrument.
type RecorderBar struct {
	AssetType                          string
	UIC                                int64
	Start                              time.Time
	BidOpen, BidHigh, BidLow, BidClose float64
	AskOpen, AskHigh, AskLow, AskClose *float64
}

// ShadowPriceBars are the bars of a period in a schema: the live one or a shadow's.
func (db *DB) ShadowPriceBars(ctx context.Context, schema string, from, to time.Time) ([]RecorderBar, error) {
	if !ofSchema.MatchString(schema) {
		return nil, fmt.Errorf("no schema %q", schema)
	}
	return all(ctx, db, pgx.RowToStructByPos[RecorderBar], fmt.Sprintf(`
		SELECT i.asset_type, i.uic::bigint, b.ts, b.bid_open, b.bid_high, b.bid_low, b.bid_close, b.ask_open, b.ask_high, b.ask_low, b.ask_close
		FROM %[1]s.price_bar_10s b JOIN %[1]s.price_instrument i ON i.id = b.instrument_id
		WHERE b.ts >= $1 AND b.ts < $2 ORDER BY b.ts, i.uic`, schema), from, to)
}

// ShadowPriceTimes are the ten seconds a recorder lived through with its prices coming.
func (db *DB) ShadowPriceTimes(ctx context.Context, schema string, from, to time.Time) ([]time.Time, error) {
	if !ofSchema.MatchString(schema) {
		return nil, fmt.Errorf("no schema %q", schema)
	}
	return all(ctx, db, pgx.RowTo[time.Time], fmt.Sprintf(
		"SELECT ts FROM %s.price_recorder_coverage WHERE feed_ok AND ts >= $1 AND ts < $2 ORDER BY ts", schema), from, to)
}

// ShadowTickTimes are the moments of the live engine's ticks in a period, which are kept a few days.
func (db *DB) ShadowTickTimes(ctx context.Context, from, to time.Time) ([]time.Time, error) {
	return all(ctx, db, pgx.RowTo[time.Time], "SELECT tick_at FROM public.ta_engine_tick WHERE tick_at >= $1 AND tick_at < $2 ORDER BY tick_at", from, to)
}
