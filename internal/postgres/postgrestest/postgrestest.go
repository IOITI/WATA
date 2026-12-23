// Package postgrestest gives a test a PostgreSQL of its own: a schema made for it, and dropped after it.
//
// The server is the one WATA_TEST_POSTGRES_DSN names, one that can be thrown away. Without it the test is passed over,
// unless WATA_TEST_REQUIRE_LIVE says that this run is meant to use one (CI's).
package postgrestest

import (
	"context"
	"crypto/rand"
	"log/slog"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/postgres"
)

// Database is a schema of a test's own.
type Database struct {
	dsn, schema string
}

// New makes one, empty.
func New(t testing.TB) *Database {
	t.Helper()
	dsn := os.Getenv("WATA_TEST_POSTGRES_DSN")
	if dsn == "" {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatal("WATA_TEST_POSTGRES_DSN names no PostgreSQL, and this run is meant to use one")
		}
		t.Skip("WATA_TEST_POSTGRES_DSN names no PostgreSQL")
	}
	d := &Database{dsn: dsn, schema: "wata_test_" + strings.ToLower(rand.Text()[:12])}
	d.setUp(t, "CREATE SCHEMA "+d.schema)
	t.Cleanup(func() { d.setUp(t, "DROP SCHEMA "+d.schema+" CASCADE") })
	return d
}

func (d *Database) setUp(t testing.TB, sql string) {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	if _, err := c.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
}

// Open gives a pool on it, closed with the test. settings are added to the session's.
func (d *Database) Open(t testing.TB, settings map[string]string) *postgres.DB {
	t.Helper()
	all := map[string]string{"search_path": d.schema}
	maps.Copy(all, settings)
	db, err := postgres.Open(d.dsn, postgres.Options{Min: 1, Max: 4, Settings: all}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// Connect gives a connection on it, for what a test asks of its own.
func (d *Database) Connect(t testing.TB) *pgx.Conn {
	t.Helper()
	settings, err := pgx.ParseConfig(d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	settings.RuntimeParams["search_path"] = d.schema
	c, err := pgx.ConnectConfig(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}
