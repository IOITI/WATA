package shadow_test

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/shadow"
)

// server is a database as the live services leave it, wata-shadow's user made in it as the operator makes it.
type server struct {
	d     *postgrestest.Database
	owner *postgres.DB
	// run asks something as the database's owner.
	run       func(sql string)
	count     func(sql string) int
	variables map[string]string
	live      string // the folder of the live configuration and logs, read-only
}

func newServer(t *testing.T) *server {
	t.Helper()
	d := postgrestest.NewApart(t)
	s := &server{d: d, owner: d.Open(t, nil), variables: map[string]string{}}
	ctx := t.Context()
	for _, create := range []func(context.Context) error{
		s.owner.CreateTables, s.owner.CreatePriceTables, s.owner.CreateCapitalTables, s.owner.CreateEngineTables,
	} {
		if err := create(ctx); err != nil {
			t.Fatal(err)
		}
	}
	conn := d.Connect(t)
	s.run = func(sql string) {
		t.Helper()
		if _, err := conn.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	s.count = func(sql string) (n int) {
		t.Helper()
		if err := conn.QueryRow(context.Background(), sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	var setup strings.Builder
	shadow.Setup(&setup)
	s.run("DROP ROLE IF EXISTS wata_shadow") // the roles are the server's: a run cut short leaves it
	s.run(strings.ReplaceAll(setup.String(), ":password", "'made-up'"))
	t.Cleanup(func() { s.run("DROP OWNED BY wata_shadow CASCADE; DROP ROLE wata_shadow") })

	address, err := url.Parse(d.Address())
	if err != nil {
		t.Fatal(err)
	}
	address.User = url.UserPassword("wata_shadow", "made-up")
	query := address.Query()
	query.Del("search_path")
	query.Del("application_name")
	address.RawQuery = query.Encode()

	s.live = t.TempDir()
	example, err := os.ReadFile("../../etc/config_example.json")
	if err != nil {
		t.Fatal(err)
	}
	config := strings.ReplaceAll(string(example), "/app/var/", s.live+"/")
	path := filepath.Join(s.live, "config.json")
	if err := os.WriteFile(path, []byte(config), 0o444); err != nil {
		t.Fatal(err)
	}
	readOnly(t, s.live)
	s.variables = map[string]string{
		"WATA_CONFIG_PATH": path, "WATA_SHADOW_DSN": address.String(), "WATA_SHADOW_DIR": t.TempDir(),
	}
	return s
}

func readOnly(t *testing.T, folder string) {
	t.Helper()
	if err := os.Chmod(folder, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
}

func (s *server) open(t *testing.T, with map[string]string) (*shadow.Beside, error) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	return shadow.Open(ctx, shadow.Trader, func(name string) string {
		if value, set := with[name]; set {
			return value
		}
		return s.variables[name]
	})
}

func TestAShadowReadsWhatIsLiveAndWritesItsOwn(t *testing.T) {
	s := newServer(t)
	s.run(`INSERT INTO turbo_data_position (position_id, action, position_status) VALUES ('live-1', 'long', 'Open');
	       INSERT INTO signal_journal (signal_uuid, outcome) VALUES ('live-signal', 'executed')`)
	b, err := s.open(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := t.Context()

	held, err := b.Own.OpenPositions(ctx)
	if err != nil || len(held) != 1 || held[0].ID != "live-1" {
		t.Errorf("the live positions: %v %v", held, err)
	}
	if err := b.Own.RecordDecision(ctx, postgres.Decision{SignalUUID: "shadow-signal", DecidedAt: time.Now(), Outcome: "refused"}); err != nil {
		t.Error(err)
	}
	if n := s.count("SELECT count(*) FROM public.signal_journal"); n != 1 {
		t.Errorf("%d rows in the live journal", n)
	}
	if n := s.count("SELECT count(*) FROM shadow_trader.signal_journal WHERE signal_uuid = 'shadow-signal'"); n != 1 {
		t.Errorf("%d rows in the shadow's journal", n)
	}
	// A write to a table that is read live is refused by the database, and written down.
	if err := b.Own.RecordPosition(ctx, postgres.Position{ID: "new", OpenedAt: time.Now()}); err == nil {
		t.Error("a live position was written")
	}
	if err := b.Own.RecordLoss(ctx, time.Now()); err == nil {
		t.Error("a live loss was written")
	}
	if err := b.Live.RecordDecision(ctx, postgres.Decision{SignalUUID: "other", DecidedAt: time.Now()}); err == nil {
		t.Error("the pool that reads wrote")
	}
	b.Close()
	for _, want := range []string{"INSERT INTO turbo_data_position", "INSERT INTO trade_risk_state"} {
		if n := s.count("SELECT count(*) FROM shadow.refused WHERE what = '" + want + "' AND role = 'trader'"); n != 1 {
			t.Errorf("%s is not among the refused writes", want)
		}
	}
	for table, rows := range map[string]int{"turbo_data_position": 1, "signal_journal": 1, "trade_risk_state": 0} {
		if n := s.count("SELECT count(*) FROM public." + table); n != rows {
			t.Errorf("public.%s holds %d rows, want %d", table, n, rows)
		}
	}
}

func TestAShadowThatCouldChangeWhatIsLiveDoesNotRun(t *testing.T) {
	s := newServer(t)
	refusedFor := func(with map[string]string, want string) {
		t.Helper()
		b, err := s.open(t, with)
		if err == nil {
			b.Close()
			t.Fatalf("it runs, though %s", want)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not say %q", err, want)
		}
	}
	for _, one := range []struct{ grant, revoke, want string }{
		{"GRANT INSERT ON turbo_data_position TO wata_shadow", "REVOKE INSERT ON turbo_data_position FROM wata_shadow", "may write public.turbo_data_position"},
		{"GRANT UPDATE (value_time) ON trade_risk_state TO wata_shadow", "REVOKE UPDATE (value_time) ON trade_risk_state FROM wata_shadow", "may write public.trade_risk_state"},
		{"GRANT DELETE ON saxo_token TO PUBLIC", "REVOKE DELETE ON saxo_token FROM PUBLIC", "may write public.saxo_token"},
		{"GRANT CREATE ON SCHEMA public TO wata_shadow", "REVOKE CREATE ON SCHEMA public FROM wata_shadow", "may create in schema public"},
		{"GRANT pg_write_all_data TO wata_shadow", "REVOKE pg_write_all_data FROM wata_shadow", "member of pg_write_all_data"},
		{"ALTER ROLE wata_shadow CREATEDB", "ALTER ROLE wata_shadow NOCREATEDB", "may make roles or databases"},
		{"CREATE SEQUENCE live_count; GRANT USAGE ON SEQUENCE live_count TO wata_shadow", "DROP SEQUENCE live_count", "may change the sequence public.live_count"},
	} {
		s.run(one.grant)
		refusedFor(nil, one.want)
		s.run(one.revoke)
	}
	refusedFor(map[string]string{"WATA_SHADOW_DSN": s.d.Address()}, "superuser")
	refusedFor(map[string]string{"WATA_SHADOW_DSN": ""}, "must be set")
	refusedFor(map[string]string{"WATA_SHADOW_DIR": ""}, "must be set")
	refusedFor(map[string]string{"WATA_SHADOW_DIR": filepath.Join(s.live, "inside")}, "") // cannot even be made
	refusedFor(map[string]string{"WATA_SHADOW_DIR": "relative"}, "whole path")
	refusedFor(map[string]string{"WATA_SHADOW_REQUESTS": "120"}, "from 1 to 40")

	// The folder of the live logs, when it can be written.
	writable := t.TempDir()
	content, err := os.ReadFile(s.variables["WATA_CONFIG_PATH"])
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	path := filepath.Join(other, "config.json")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(content), s.live+"/log", writable)), 0o444); err != nil {
		t.Fatal(err)
	}
	refusedFor(map[string]string{"WATA_CONFIG_PATH": path}, "can be written")
	refusedFor(map[string]string{"WATA_SHADOW_DIR": filepath.Dir(s.live)}, "one in the other")

	b, err := s.open(t, nil)
	if err != nil {
		t.Fatal("once all is as it should be: ", err)
	}
	b.Close()
}
