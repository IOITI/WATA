package postgres_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/reference"
)

// statementsOf are those a file asks, by a call of ask or first. Any other way to the database is an error.
func statementsOf(t *testing.T, path string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, declaration := range file.Decls {
		function, is := declaration.(*ast.FuncDecl)
		if !is {
			continue
		}
		ast.Inspect(function, func(node ast.Node) bool {
			call, is := node.(*ast.CallExpr)
			if !is {
				return true
			}
			name := call.Fun
			if of, generic := name.(*ast.IndexExpr); generic {
				name = of.X
			}
			switch called, _ := name.(*ast.Ident); {
			case called == nil:
			case called.Name == "exec", called.Name == "all" && function.Name.Name != "ask":
				t.Errorf("%s: %s asks the database by itself", path, function.Name.Name)
			case (called.Name == "ask" || called.Name == "first") && function.Name.Name != "first":
				text, is := call.Args[1].(*ast.BasicLit)
				if !is {
					t.Fatalf("%s: %s asks a statement that is not written there", path, function.Name.Name)
				}
				sql, err := strconv.Unquote(text.Value)
				if err != nil {
					t.Fatal(err)
				}
				found = append(found, sql)
			}
			return true
		})
	}
	return found
}

func TestTheBotsStatementsArePythonsAndOnlyRead(t *testing.T) {
	statements := statementsOf(t, "glance.go")
	type question struct {
		Statements      []string
		Connects, Reads int
	}
	reference.Each(t, "glance", func(q question) error {
		slices.Sort(statements)
		slices.Sort(q.Statements)
		if !slices.Equal(statements, q.Statements) {
			return reference.Different("the statements", statements, q.Statements)
		}
		if times := []time.Duration{postgres.GlanceConnects, postgres.GlanceReads}; times[0].Seconds() != float64(q.Connects) || times[1].Seconds() != float64(q.Reads) {
			return reference.Different("how long they may take", times, []int{q.Connects, q.Reads})
		}
		return nil
	})
	// Words of a statement that writes, takes a lock or changes the session (FOR UPDATE and FOR SHARE included).
	writes := []string{
		"INSERT", "UPDATE", "DELETE", "MERGE", "CREATE", "ALTER", "DROP", "TRUNCATE", "GRANT", "REVOKE", "COPY", "LOCK",
		"SHARE", "VACUUM", "SET", "SET_CONFIG", "NEXTVAL", "SETVAL", "NOTIFY", "CALL", "DO", "INTO",
	}
	for _, sql := range statements {
		words := regexp.MustCompile(`[A-Z_]+`).FindAllString(strings.ToUpper(sql), -1)
		if words[0] != "SELECT" || strings.Contains(sql, ";") {
			t.Errorf("not a SELECT alone: %s", sql)
		}
		for _, word := range words {
			if slices.Contains(writes, word) || strings.HasPrefix(word, "PG_ADVISORY") {
				t.Errorf("%s in %s", word, sql)
			}
		}
	}
}

// looking opens a Glance on a schema of its own.
func looking(t *testing.T, database *postgrestest.Database) *postgres.Glance {
	t.Helper()
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("postgresql.dsn", database.Address())
	glance, err := postgres.Look(t.Context(), c, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(glance.Close)
	return glance
}

func as[T any](value T) *T { return &value }

func TestTheBotsCommandsReadWhatTheServicesWrote(t *testing.T) {
	database := postgrestest.New(t)
	writer := database.Open(t, nil)
	for _, create := range []func(context.Context) error{writer.CreateTables, writer.CreatePriceTables, writer.CreateCapitalTables, writer.CreateEngineTables} {
		if err := create(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	at := func(hour int) *time.Time { return as(time.Date(2026, 11, 9, hour, 30, 0, 0, time.UTC)) }
	connection := database.Connect(t)
	for _, sql := range []string{
		`INSERT INTO service_heartbeat VALUES ('trader', '2026-11-09T09:30Z', NULL, '1.2.3', '{"last_signal_at": null}'),
			('position_monitor', '2026-11-09T10:30Z', NULL, NULL, NULL)`,
		`INSERT INTO trade_risk_state VALUES ('entries_paused_since', '2026-11-09T09:30Z'), ('last_loss_timestamp', '2026-11-09T08:30Z'),
			('entries_paused_by_account_guard', '2026-11-09T10:30Z'), ('entries_paused_by_edge_guard', '2026-11-09T11:30Z')`,
		`INSERT INTO saxo_token (environment, refresh_expires_at, needs_authorization_since) VALUES ('live', '2026-11-09T11:30Z', NULL),
			('simulation', NULL, '2026-11-09T12:30Z')`,
		`INSERT INTO capital_feed_state (id, updated_at, started_at, state) VALUES (1, '2026-11-09T09:30Z', now(), 'streaming')`,
		`INSERT INTO ta_engine_state (id, updated_at, started_at, state) VALUES (1, '2026-11-09T10:30Z', now(), 'running')`,
		`INSERT INTO price_recorder_coverage VALUES ('2026-11-09T09:30Z', true, 50, 40), ('2026-11-09T10:30Z', false, 50, 41)`,
		`INSERT INTO turbo_data_position (position_id, action, instrument_name, position_amount, position_open_price, position_status,
			execution_time_open, execution_time_close, position_max_performance_percent, position_total_performance_percent,
			position_profit_loss, position_close_reason) VALUES
			('p3', NULL, NULL, NULL, NULL, 'Open', '2026-11-09T13:30Z', NULL, NULL, NULL, NULL, NULL),
			('p2', 'long', 'A turbo', 220, 4.52, 'Open', '2026-11-09T12:30Z', NULL, 2.5, NULL, NULL, NULL),
			('p1', 'short', NULL, 1, 1, 'Closed', '2026-11-09T09:30Z', '2026-11-09T11:30Z', 0, 0.5, 1.25, 'Take profit'),
			('p0', NULL, NULL, 1, 1, 'Closed', '2026-11-09T08:30Z', '2026-11-09T10:30Z', 0, NULL, NULL, NULL),
			('before', 'long', NULL, 1, 1, 'Closed', '2026-11-08T08:30Z', '2026-11-09T09:29:59Z', 0, 1, 1, NULL),
			('after', 'long', NULL, 1, 1, 'Closed', '2026-11-09T14:30Z', '2026-11-09T14:30Z', 0, 1, 1, NULL)`,
		`INSERT INTO position_live_value VALUES ('p2', 4.61, 1.99, '2026-11-09T13:30Z'), ('p1', 9, 9, '2026-11-09T13:30Z')`,
		`INSERT INTO position_worst VALUES ('p2', -0.75, now()), ('p1', -9, now())`,
		`INSERT INTO signal_journal (signal_uuid, action, indice, confidence, received_timestamp, decided_at, outcome, reason) VALUES
			('u1', 'long', 'us100', 0.85, '2026-11-09T09:30Z', '2026-11-09T10:30Z', 'executed', NULL),
			('u2', NULL, NULL, NULL, NULL, '2026-11-09T11:30Z', NULL, 'why'),
			('u3', 'short', 'us100', 1, '2026-11-09T12:30Z', NULL, 'superseded', NULL),
			('u0', 'long', 'us100', NULL, '2026-11-09T08:30Z', '2026-11-09T08:30Z', 'executed', NULL)`,
	} {
		if _, err := connection.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%v: %s", err, sql)
		}
	}
	glance := looking(t, database)
	open := []postgres.SeenPosition{
		{ID: "p2", Direction: as("long"), Name: as("A turbo"), Amount: as(220), OpenPrice: as(4.52), OpenedAt: at(12), Best: as(2.5), Bid: as(4.61), Performance: as(1.99), QuotedAt: at(13)},
		{ID: "p3", OpenedAt: at(13)},
	}
	services := glance.Services()
	slices.SortFunc(services, func(a, b postgres.SeenService) int { return a.At.Compare(b.At) })
	for name, one := range map[string]struct{ got, want any }{
		"the services": {services, []postgres.SeenService{
			{Service: "trader", At: *at(9), Version: as("1.2.3"), Figures: as(`{"last_signal_at": null}`)},
			{Service: "position_monitor", At: *at(10)},
		}},
		"the pause":           {glance.Pause(), postgres.SeenPause{Since: at(9), AccountGuard: at(10), EdgeGuard: at(11)}},
		"Saxo's login":        {glance.SaxoLogin("live"), &postgres.SeenLogin{RefreshExpires: at(11)}},
		"its simulation's":    {glance.SaxoLogin("simulation"), &postgres.SeenLogin{NeedsAuthorization: at(12)}},
		"a login there never": {glance.SaxoLogin("other"), (*postgres.SeenLogin)(nil)},
		"the feed":            {glance.CapitalFeed(), &postgres.SeenState{At: *at(9), State: "streaming"}},
		"the engine":          {glance.Engine(), &postgres.SeenState{At: *at(10), State: "running"}},
		"the recorder":        {glance.Recording(), &postgres.SeenRecording{At: *at(10), Bars: 41}},
		"the open positions":  {glance.OpenPositions(), open},
		"the worst results":   {glance.Worst([]string{"p2", "p3"}), map[string]float64{"p2": -0.75}},
		"the closed trades": {glance.ClosedBetween(*at(9), *at(14)), []postgres.SeenTrade{
			{OpenedAt: at(8), ClosedAt: at(10)},
			{Direction: as("short"), OpenedAt: at(9), ClosedAt: at(11), Performance: as(0.5), Profit: as(1.25), Reason: as("Take profit")},
		}},
		"the positions opened": {glance.OpenedBetween(*at(9), *at(14)), 3},
		"the last signals": {glance.LastSignals(2), []postgres.SeenSignal{
			{DecidedAt: at(11), Reason: as("why")},
			{Action: as("long"), Index: as("us100"), Confidence: as(0.85), ReceivedAt: at(9), DecidedAt: at(10), Outcome: as("executed")},
		}},
	} {
		if !reflect.DeepEqual(one.got, one.want) {
			t.Errorf("%s: %+v, not %+v", name, one.got, one.want)
		}
	}
	if _, err := connection.Exec(t.Context(), "UPDATE trade_risk_state SET value_time = NULL"); err != nil {
		t.Fatal(err)
	}
	if pause := glance.Pause(); pause != (postgres.SeenPause{}) || glance.Err() != nil {
		t.Errorf("a pause without its moment: %+v, %v", pause, glance.Err())
	}

	err := glance.Write("INSERT INTO trade_risk_state VALUES ('written', now())")
	if err == nil || !strings.Contains(err.Error(), "read-only transaction") {
		t.Errorf("a write: %v", err)
	}
}

func TestATableNotMadeYetReadsAsEmpty(t *testing.T) {
	glance := looking(t, postgrestest.New(t))
	if len(glance.Services())+len(glance.OpenPositions())+len(glance.Worst([]string{"p"}))+len(glance.LastSignals(5))+glance.OpenedBetween(time.Now(), time.Now()) != 0 ||
		glance.Pause() != (postgres.SeenPause{}) || glance.CapitalFeed() != nil || glance.Err() != nil {
		t.Errorf("something was read, or %v", glance.Err())
	}
}

func TestOnceAQuestionFailedTheNextOnesGiveNothing(t *testing.T) {
	database := postgrestest.New(t)
	connection := database.Connect(t)
	for _, sql := range []string{
		"CREATE TABLE service_heartbeat (service TEXT)",
		"CREATE TABLE ta_engine_state (id INTEGER, updated_at TIMESTAMPTZ, state TEXT)", "INSERT INTO ta_engine_state VALUES (1, now(), 'running')",
	} {
		if _, err := connection.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	glance := looking(t, database)
	if glance.Engine() == nil || glance.Err() != nil {
		t.Fatalf("the engine's state: %v", glance.Err())
	}
	glance.Services()
	failed := glance.Err()
	if failed == nil || !strings.Contains(failed.Error(), "beat_at") {
		t.Fatalf("a column that is not there: %v", failed)
	}
	if glance.Engine() != nil || glance.CapitalFeed() != nil || glance.Err() != failed {
		t.Errorf("asked again: %v", glance.Err())
	}
}

func TestADatabaseThatCannotBeReachedIsNoGlance(t *testing.T) {
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	for dsn, kind := range map[string]string{"postgresql://wata@127.0.0.1:9/wata": "ConnectionRefusedError", "postgresql://wata@127.0.0.1:port/wata": ""} {
		c.Lay("postgresql.dsn", dsn)
		if _, err := postgres.Look(t.Context(), c, slog.New(slog.DiscardHandler)); err == nil || kind != "" && postgres.Kind(err) != kind {
			t.Errorf("%s: %v", dsn, err)
		}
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
