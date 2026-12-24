package initiative

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

const paris = `{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 9, "trading_end_hour": 21}}]}}`

// made is what starts itself over a made-up agent, in Paris's hours, on a clock of the test's.
func made(t *testing.T, at *time.Time) (Jobs, *madeAgent) {
	t.Helper()
	folder := t.TempDir()
	config := filepath.Join(folder, "config.json")
	if err := os.WriteFile(config, []byte(paris), 0o600); err != nil {
		t.Fatal(err)
	}
	asked := &madeAgent{ready: true, conversations: map[string]*pyjson.Object{}}
	return Jobs{Agent: asked, Config: config, Folder: folder, Now: func() time.Time { return *at }}, asked
}

func TestAnAlertIsTriagedOnceAnHourAndADayHasItsMost(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) // a Tuesday
	jobs, asked := made(t, &at)
	jobs.Settings.Triage.On, jobs.Settings.PerDay = true, 2
	busy, seen := false, []int{}
	triage := &Triage{Jobs: jobs, Log: slog.New(slog.DiscardHandler), Busy: func() bool { return busy },
		Prompt: func(_ string, _ *pyjson.Object, again int) string { seen = append(seen, again); return "look" }}
	down := func(id string) *pyjson.Object {
		return pyjson.Obj("type", "service_status", "id", id, "status", "down")
	}
	// look gives whether the event started a triage, the one before being over.
	look := func(event *pyjson.Object, want bool, what string) {
		t.Helper()
		for _, conversation := range asked.conversations {
			conversation.Set("status", "idle")
		}
		got, err := triage.Look(t.Context(), event)
		if err != nil || (got != "") != want {
			t.Errorf("%s: %q, %v", what, got, err)
		}
	}
	busy = true
	look(down("trader"), false, "while a deploy applies")
	busy = false
	at = at.Add(quietAfter - time.Second)
	look(down("trader"), false, "just after it")
	at = at.Add(time.Second)
	look(down("trader"), true, "once it has been quiet")
	at = at.Add(onceEvery - time.Second)
	look(down("trader"), false, "again within the hour")
	look(down("trader"), false, "and once more")
	at = at.Add(time.Second)
	look(down("trader"), true, "an hour after")
	look(down("scheduler"), false, "a third of a day of two")
	if len(seen) != 2 || seen[0] != 0 || seen[1] != 2 {
		t.Error("told it came again", seen, "times")
	}
	at = at.Add(24 * time.Hour)
	look(down("scheduler"), true, "the next day")
}

func TestABriefingIsWrittenFromItsMinutesBeforeUntilAnHourAfter(t *testing.T) {
	config, err := pyjson.UnmarshalString(paris)
	if err != nil {
		t.Fatal(err)
	}
	// The start is 09:00 in Paris, 08:00 UTC in December.
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		from time.Duration
		want bool
	}{{-31 * time.Minute, false}, {-30*time.Minute - time.Second, false}, {-30 * time.Minute, true}, {time.Hour - time.Second, true}, {time.Hour, false}} {
		if _, _, got, err := window(config.(*pyjson.Object), start.Add(c.from), 30); err != nil || got != c.want {
			t.Errorf("%v from the start: %v, %v", c.from, got, err)
		}
	}
}
