package postgrestest

import (
	"net/url"
	"strings"
	"testing"
)

// Address is its address, as postgresql.dsn holds one: for what opens a database by itself.
func (d *Database) Address() string {
	with := "?"
	if strings.Contains(d.dsn, "?") {
		with = "&"
	}
	return d.dsn + with + url.Values{"search_path": {d.schema}, "application_name": {d.schema}}.Encode()
}

// Connections is how many are open through its address.
func (d *Database) Connections(t testing.TB) (open int) {
	t.Helper()
	const sql = "SELECT count(*) FROM pg_stat_activity WHERE application_name = $1"
	if err := d.Connect(t).QueryRow(t.Context(), sql, d.schema).Scan(&open); err != nil {
		t.Fatal(err)
	}
	return open
}
