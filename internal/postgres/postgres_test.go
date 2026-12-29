package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/vault"
)

// A database in service is never changed by a start: what a table lacks is another table's.
func TestAStartOnlyMakesWhatIsNotThere(t *testing.T) {
	files, err := filepath.Glob("schema/*.sql")
	if err != nil || len(files) != 5 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for statement := range strings.SplitSeq(regexp.MustCompile(`--[^\n]*`).ReplaceAllString(string(content), ""), ";") {
			if statement = strings.TrimSpace(statement); statement != "" && !regexp.MustCompile(`^CREATE (UNIQUE )?(TABLE|INDEX) IF NOT EXISTS `).MatchString(statement) {
				t.Errorf("%s does more than make what is not there: %.80s", file, statement)
			}
		}
	}
}

func texts(t *testing.T, c *pgx.Conn, sql string, arguments ...any) []string {
	t.Helper()
	rows, err := c.Query(t.Context(), sql, arguments...)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheTablesAreMadeOnceAndMakingThemAgainChangesNothing(t *testing.T) {
	database := postgrestest.New(t)
	db := database.Open(t, nil)
	for range 2 {
		for _, create := range []func(context.Context) error{db.CreateTables, db.CreatePriceTables, db.CreateCapitalTables, db.CreateEngineTables} {
			if err := create(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	made := texts(t, database.Connect(t), "SELECT table_name::text FROM information_schema.tables WHERE table_schema = current_schema()")
	for _, name := range []string{"credential", "saxo_token", "turbo_data_position", "signal_journal", "price_bar_10s", "capital_bar_10s", "ta_signal", "ta_rule_run"} {
		if !slices.Contains(made, name) {
			t.Errorf("%s is not made: %v", name, made)
		}
	}
}

func TestAReaderCannotWrite(t *testing.T) {
	database := postgrestest.New(t)
	if err := database.Open(t, nil).CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	reader := database.Open(t, postgres.ReadOnly)
	err := reader.Beat(t.Context(), "trader", time.Now(), "0.0.0", pyjson.Obj())
	if err == nil || !strings.Contains(err.Error(), "read-only transaction") {
		t.Errorf("a reader wrote: %v", err)
	}
}

func TestTheCredentialsAreReadSealedAndTheirChecksWritten(t *testing.T) {
	database := postgrestest.New(t)
	db, c := database.Open(t, nil), database.Connect(t)
	if rows, err := db.SealedCredentials(t.Context(), []string{vault.TelegramBot}); err != nil || len(rows) != 0 {
		t.Errorf("before the table is made: %v, %v", rows, err)
	}
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(t.Context(), `INSERT INTO credential (name, sealed, readers, set_at) VALUES
		($1, '{"format": 1, "readers": {}}', '{trader}', now()), ($2, '{"format": 2}', '{admin}', now()),
		($3, 'null', '{trader}', now()), ($4, '["no envelope"]', '{trader}', now())`,
		vault.TelegramBot, vault.WebhookToken, vault.InternalToken, vault.HeartbeatURL); err != nil {
		t.Fatal(err)
	}
	rows, err := db.SealedCredentials(t.Context(), []string{vault.TelegramBot, vault.CapitalLogin, vault.InternalToken, vault.HeartbeatURL})
	if err != nil || len(rows) != 3 || rows[vault.TelegramBot].Get("format") != int64(1) {
		t.Errorf("the rows asked: %v, %v", rows, err)
	}
	// What is no envelope holds back none of the others, and is refused alone, in Python's words.
	for _, name := range []string{vault.InternalToken, vault.HeartbeatURL} {
		if rows[name] == nil {
			t.Fatalf("the row of %s is taken for none: the credential would be read at its old place", name)
		}
		if _, err := vault.Open(name, rows[name], "trader", nil); err == nil || err.Error() != name+" is not sealed as this version of WATA seals" {
			t.Errorf("the row of %s: %v", name, err)
		}
	}

	for _, seen := range []struct {
		ok     bool
		detail string
	}{{false, "Answered 500"}, {true, ""}, {false, strings.Repeat("é", 600)}} {
		if err := db.RecordCheck(t.Context(), vault.HeartbeatURL, "position_monitor", seen.ok, seen.detail); err != nil {
			t.Fatal(err)
		}
		want := seen.detail
		if len(want) > 100 {
			want = strings.Repeat("é", 500)
		}
		var ok bool
		var detail *string
		var at time.Time
		row := c.QueryRow(t.Context(), "SELECT ok, detail, checked_at FROM credential_check WHERE name = $1 AND role = $2", vault.HeartbeatURL, "position_monitor")
		if err := row.Scan(&ok, &detail, &at); err != nil {
			t.Fatal(err)
		}
		if ok != seen.ok || (detail == nil) != (want == "") || detail != nil && *detail != want || time.Since(at).Abs() > time.Minute {
			t.Errorf("the check kept: %v, %v, %v", ok, detail, at)
		}
	}
}

func TestAServicesBeatReplacesTheOneBefore(t *testing.T) {
	database := postgrestest.New(t)
	db := database.Open(t, nil)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 12, 23, 9, 0, 0, 123456000, time.UTC)
	c := database.Connect(t)
	for polls := range 2 {
		if err := db.Beat(t.Context(), "trader", started.Add(time.Duration(polls)*time.Hour), []string{"0.114.2", "0.115.0"}[polls], pyjson.Obj("polls", polls, "at", nil, "ratio", 1e-05)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Exec(t.Context(), "UPDATE service_heartbeat SET beat_at = '2026-12-23T09:00:15Z' WHERE version = '0.114.2'"); err != nil {
			t.Fatal(err)
		}
	}
	got := texts(t, c, `SELECT concat_ws(' ', service, version, started_at AT TIME ZONE 'UTC', figures, beat_at > now() - interval '1 minute') FROM service_heartbeat`)
	if want := []string{`trader 0.115.0 2026-12-23 10:00:00.123456 {"at": null, "polls": 1, "ratio": 0.00001} t`}; !slices.Equal(got, want) {
		t.Errorf("%v, and not %v", got, want)
	}
}

func TestAConnectionLostIsOpenedAgain(t *testing.T) {
	database := postgrestest.New(t)
	db := database.Open(t, map[string]string{"application_name": "lost-" + t.Name()})
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ended := texts(t, database.Connect(t), "SELECT pg_terminate_backend(pid)::text FROM pg_stat_activity WHERE application_name = $1", "lost-"+t.Name()); len(ended) == 0 {
		t.Fatal("no connection to end")
	}
	// What a service does next is a while later: a connection is looked at again before it is used.
	time.Sleep(1100 * time.Millisecond)
	if err := db.Beat(t.Context(), "trader", time.Now(), "0.115.0", pyjson.Obj()); err != nil {
		t.Errorf("after a loss: %v", err)
	}
}

func TestACommandGivenUpIsCancelledAtTheServer(t *testing.T) {
	database := postgrestest.New(t)
	db, c := database.Open(t, map[string]string{"application_name": "given-up"}), database.Connect(t)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The table held by another: the beat waits for it.
	if _, err := c.Exec(t.Context(), "BEGIN; LOCK TABLE service_heartbeat IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if err := db.Beat(ctx, "trader", time.Now(), "0.115.0", pyjson.Obj()); !errors.Is(err, context.DeadlineExceeded) || !postgres.Failed(err) {
		t.Errorf("a command past its time: %v", err)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("given up after %v", took)
	}
	if left := texts(t, c, "SELECT query FROM pg_stat_activity WHERE application_name = 'given-up' AND state = 'active'"); len(left) != 0 {
		t.Errorf("still running at the server: %v", left)
	}

	// Stopped by somebody else, it failed for that.
	failed := make(chan error, 1)
	go func() { failed <- db.Beat(t.Context(), "trader", time.Now(), "0.115.0", pyjson.Obj()) }()
	const stop = "SELECT pg_cancel_backend(pid)::text FROM pg_stat_activity WHERE application_name = 'given-up' AND state = 'active'"
	for operator := database.Connect(t); len(texts(t, operator, stop)) == 0; {
		time.Sleep(10 * time.Millisecond)
	}
	if err := <-failed; err == nil || err.Error() != "canceling statement due to user request" {
		t.Errorf("a command stopped at the server: %v", err)
	}

	hurried, err := postgres.Open(database.Address(), postgres.Options{Max: 1, Within: 200 * time.Millisecond}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer hurried.Close()
	began = time.Now()
	if _, err := hurried.Heartbeats(t.Context()); postgres.Kind(err) != "TimeoutError" || time.Since(began) > 3*time.Second {
		t.Errorf("a command past the time its pool gives: %v after %v", err, time.Since(began))
	}
}

func TestAProgramThatRarelyAsksKeepsOneConnectionAtMost(t *testing.T) {
	database := postgrestest.New(t)
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("postgresql.dsn", database.Address())
	db, err := postgres.Occasional(c, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var asking sync.WaitGroup
	for range 4 {
		asking.Go(func() {
			if err := db.CreateTables(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	asking.Wait()
	if opened := database.Connections(t); opened != 1 {
		t.Errorf("%d connections", opened)
	}
}

func TestABalanceThatCannotBeKeptIsSaidAndStopsNothing(t *testing.T) {
	var lines bytes.Buffer
	db, err := postgres.Open("postgresql://wata:wata@127.0.0.1:9/wata", postgres.Options{Max: 1}, slog.New(slog.NewTextHandler(&lines, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.RecordBalance(t.Context(), pytime.NewDate(2026, 11, 3), 1000)
	for _, want := range []string{"level=ERROR", `msg="Failed to record the account balance: `, "Connection refused", "src.database.postgres"} {
		if !strings.Contains(lines.String(), want) {
			t.Errorf("no %s in: %s", want, &lines)
		}
	}
}

func TestThePoolIsTheConfigurations(t *testing.T) {
	c := func(dsn any) *config.Config {
		content, err := os.ReadFile("../../tests/test_config.json")
		if err != nil {
			t.Fatal(err)
		}
		read, err := config.Parse(content)
		if err != nil {
			t.Fatal(err)
		}
		read.Lay("postgresql", pyjson.Obj("dsn", dsn, "pool_min_size", 0))
		return read
	}
	log := slog.New(slog.DiscardHandler)
	db, err := postgres.FromConfig(c("postgresql://wata:wata@127.0.0.1:9/wata"), log)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Ping(t.Context()); err == nil || !strings.HasPrefix(err.Error(), "[Errno ") || !strings.HasSuffix(err.Error(), "] Connection refused") {
		t.Errorf("a server that is not there answers, or it is not said as Python does: %v", err)
	}
	if _, err := db.SealedCredentials(t.Context(), []string{vault.TelegramBot}); err == nil || err.Error() != "ConnectionRefusedError" || !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("the credentials of a server that is not there: %v", err)
	}
	for _, dsn := range []string{
		"postgresql://wata:a-secret/pass@postgres:5432/wata", "postgresql://wata:a-secret#pass/word@postgres/wata", "postgresql://wata:a-secret-pass@[/wata",
		"postgresql://wata:a-secret-pass@postgres/wata?sslmode=sometimes", "http://wata:a-secret-pass@postgres/wata",
	} {
		_, err := postgres.FromConfig(c(dsn), log)
		if err == nil || !strings.HasPrefix(err.Error(), "postgresql.dsn: ") {
			t.Errorf("%s: %v", dsn, err)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("a password is said: %v", err)
		}
		if checked := postgres.Check(c(dsn)); checked == nil || checked.Error() != err.Error() {
			t.Errorf("%s: refused, and the check says %v", dsn, checked)
		}
	}
	if err := postgres.Check(c("postgresql://wata:100%sure a^b@postgres:5432/wata")); err != nil {
		t.Errorf("a password Python takes: %v", err)
	}
}

func TestWhatWentWrongIsNamedAsPythonNamesIt(t *testing.T) {
	server := os.Getenv("WATA_TEST_POSTGRES_DSN")
	for name, one := range map[string]struct {
		err  error
		want string
	}{
		"a wrong password":   {&pgconn.PgError{Code: "28P01", Message: "password authentication failed"}, "InvalidPasswordError"},
		"starting":           {fmt.Errorf("asked: %w", &pgconn.PgError{Code: "57P03"}), "CannotConnectNowError"},
		"another refusal":    {&pgconn.PgError{Code: "22012", Message: "division by zero"}, "division by zero"},
		"no such name":       {&net.DNSError{Name: "postgres", IsNotFound: true}, "gaierror"},
		"a name in no time":  {&net.DNSError{Name: "postgres", IsTimeout: true}, "gaierror"},
		"cut":                {&net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, "ConnectionResetError"},
		"too long":           {fmt.Errorf("asked: %w", context.DeadlineExceeded), "TimeoutError"},
		"an answer too long": {&net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, "TimeoutError"},
		"anything else":      {errors.New("on two\n\tlines"), "on two lines"},
	} {
		if got := postgres.Kind(one.err); got != one.want {
			t.Errorf("%s: %s, and not %s", name, got, one.want)
		}
	}
	if server == "" {
		return
	}
	at, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	at.Path = "/no_such_database"
	db, err := postgres.Open(at.String(), postgres.Options{Max: 1}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := postgres.Kind(db.Ping(t.Context())); got != "InvalidCatalogNameError" {
		t.Errorf("a database that is not there: %s", got)
	}
}
