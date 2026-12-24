package initiative

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pytime"
)

// A debrief costs money: a day is quiet only with no signal, no trade and no request to Saxo, and one that cannot be
// told is not taken for either.
func TestADayIsQuietWithNothingOfItsOwn(t *testing.T) {
	database := postgrestest.New(t)
	db := database.Open(t, nil)
	quiet := QuietIn(&book.Book{DB: db, Zone: time.UTC})
	day, err := pytime.ParseDate("2026-03-02")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := quiet(t.Context(), day); err == nil {
		t.Error("told a day with no table of positions")
	}
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	said := func(want bool, what string) {
		t.Helper()
		if got, err := quiet(t.Context(), day); err != nil || got != want {
			t.Errorf("%s: quiet %v, %v", what, got, err)
		}
	}
	said(true, "nothing")
	connection := database.Connect(t)
	for _, statement := range []string{
		"INSERT INTO signal_journal (signal_uuid, action, indice, outcome, decided_at) VALUES ('a', 'long', 'us100', 'refused', '2026-03-03T10:00:00Z')",
		"INSERT INTO turbo_data_position (position_id, position_status, execution_time_open) VALUES ('1', 'Open', '2026-03-02T10:00:00Z')",
	} {
		if _, err := connection.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	said(true, "another day's signal and a position still open")
	run := func(statement string) {
		t.Helper()
		if _, err := connection.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	run("UPDATE turbo_data_position SET position_status = 'Closed', execution_time_close = '2026-03-02T11:00:00Z'")
	said(false, "a position closed")
	run("DELETE FROM turbo_data_position")
	run("UPDATE signal_journal SET decided_at = '2026-03-02T10:00:00Z'")
	said(false, "a signal")
}
