package livechecks

import (
	"fmt"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
)

// What a replay raised and the engine did not may be of the time before the engine started: its first ticks say when it did.
func TestWhenTheEngineStarted(t *testing.T) {
	server := postgrestest.New(t)
	db := server.Open(t, map[string]string{"timezone": "UTC"})
	if err := db.CreateEngineTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	read := Database{DB: db, Zone: time.UTC}
	from := time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)
	started := func(want string) {
		t.Helper()
		starts, kept, err := read.EngineStarts(t.Context(), from, from.AddDate(0, 0, 1))
		said := ""
		for _, at := range starts {
			said += at.(time.Time).UTC().Format("2T15:04 ")
		}
		if at, is := kept.(time.Time); is {
			said += "since " + at.UTC().Format("2T15:04")
		}
		if err != nil || said != want {
			t.Errorf("%v %q, and not %q", err, said, want)
		}
	}
	started("")
	for _, tick := range []struct{ at, figures string }{
		{"2026-11-17 13:00", `{"first": true}`}, {"2026-11-17 00:00", `{"first": true}`}, {"2026-11-17 12:00", `{"settle_ms": 4}`}, {"2026-11-17 08:00", `{"first": true}`},
		{"2026-11-18 00:00", `{"first": true}`}, {"2026-11-15 10:00", `{"first": true}`},
	} {
		if _, err := server.Connect(t).Exec(t.Context(), fmt.Sprintf(`INSERT INTO ta_engine_tick (tick_at, ended_at, milliseconds, rules_on, figures) VALUES ('%[1]s+00', '%[1]s+00', 1, 1, '%[2]s')`, tick.at, tick.figures)); err != nil {
			t.Fatal(err)
		}
	}
	started("17T00:00 17T08:00 17T13:00 since 15T10:00")
}
