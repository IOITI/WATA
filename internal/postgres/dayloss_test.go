package postgres_test

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pytime"
)

// What an order sized to the day's loss counts from: what the day's trades made, and the account as it began.
func TestTheDaysStartIsReadFromTheRows(t *testing.T) {
	database := postgrestest.New(t)
	db, rows := database.Open(t, nil), database.Connect(t)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := pytime.DateOf(now)
	made := func(want float64) {
		t.Helper()
		if got, err := db.ProfitToday(t.Context()); err != nil || got != want {
			t.Errorf("the day made %v (%v), not %v", got, err, want)
		}
	}
	before := func(want any) {
		t.Helper()
		got, err := db.BalanceBefore(t.Context(), today)
		if err != nil || (got == nil) != (want == nil) || got != nil && *got != want {
			t.Errorf("the account was worth %v before today (%v), not %v", got, err, want)
		}
	}
	made(0)
	before(nil)
	for id, one := range map[string]struct {
		closed time.Time
		status string
		profit any
	}{
		"a loss": {now, "Closed", -40.5}, "a gain": {now, "Closed", 15.25}, "without its result": {now, "Closed", nil},
		"yesterday's": {now.Add(-24 * time.Hour), "Closed", 900.0}, "still open": {now, "Open", 70.0},
	} {
		if _, err := rows.Exec(t.Context(), `INSERT INTO turbo_data_position (position_id, action, position_status, execution_time_close,
			position_profit_loss) VALUES ($1, 'long', $2, $3, $4)`, id, one.status, one.closed, one.profit); err != nil {
			t.Fatal(err)
		}
	}
	made(-25.25)
	db.RecordBalance(t.Context(), today, 500)
	before(nil)
	db.RecordBalance(t.Context(), today.Add(-3), 1000)
	db.RecordBalance(t.Context(), today.Add(-1), 975.5)
	before(975.5)
}
