package routines

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// slow is an agent that takes its time to begin a task.
type slow struct {
	madeAgent
	begins, goesOn chan struct{}
}

func (s *slow) CreateTask(ctx context.Context, task Task) (string, error) {
	s.begins <- struct{}{}
	<-s.goesOn
	return s.madeAgent.CreateTask(ctx, task)
}

// Each start is a task that is paid for.
func TestARoutineAskedByHandAsItsHourComesStartsOnce(t *testing.T) {
	folder := t.TempDir()
	config := filepath.Join(folder, "config.json")
	if err := os.WriteFile(config, []byte(`{"trade": {"config": {"general": {"timezone": "Europe/Paris"}},
		"rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22}}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 8, 23, 0, 0, 0, time.UTC) } // a Tuesday, the market closed
	made := &slow{madeAgent{conversations: map[string]*pyjson.Object{}}, make(chan struct{}, 2), make(chan struct{})}
	routines := &Routines{Store: NewStore(folder, now), Agent: made, Config: config, Now: now, Log: slog.New(slog.DiscardHandler)}
	settings := agent.Settings{TaskDollars: 5, TaskBacktests: 5, TaskHours: 5}
	fields, err := CheckedFields(pyjson.Obj("name", "Each day", "goal", "Look.", "schedule", pyjson.Obj("every", "trading_day"),
		"budget", pyjson.Obj("usd", 1.0, "backtests", 1, "hours", 1.0)), settings)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := routines.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	_, routine, err := routines.Store.Save(fields, loaded.Text("revision"), "operator", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	turn, byHand := make(chan string, 1), make(chan error, 1)
	go func() { started, _ := routines.CatchUp(t.Context()); turn <- started }()
	<-made.begins
	go func() { _, err := routines.RunNow(t.Context(), routine.Text("id")); byHand <- err }()
	select {
	case <-made.begins:
		t.Error("a second task is begun")
	case <-time.After(50 * time.Millisecond):
	}
	close(made.goesOn)
	if started, err := <-turn, <-byHand; started != "c1" || err == nil || !strings.Contains(err.Error(), "still works") {
		t.Errorf("its turn began %q, and by hand: %v", started, err)
	}
	if made.count != 1 {
		t.Errorf("%d tasks were made", made.count)
	}
}
