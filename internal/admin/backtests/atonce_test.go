package backtests_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
)

const example = "../../../etc/config_example.json"

// quick stands for a program that made its run, or was told to stop, a moment after it began.
type quick struct {
	ended  chan struct{}
	once   sync.Once
	exit   process.Exit
	active *atomic.Int64
}

func (q *quick) Ended() <-chan struct{} { return q.ended }
func (q *quick) Exit() process.Exit     { return q.exit }
func (q *quick) Terminate()             { q.end(-15, nil) }
func (q *quick) Kill()                  { q.end(-9, nil) }

// end ends it, once it left what it made: nothing when it was told to stop before.
func (q *quick) end(exit process.Exit, made func()) {
	q.once.Do(func() {
		if made != nil {
			made()
		}
		q.exit = exit
		q.active.Add(-1)
		close(q.ended)
	})
}

func TestAFaultInARunOrInWhatFollowsItLeavesTheLine(t *testing.T) {
	var active, started atomic.Int64
	runs := backtests.New(backtests.Options{
		Folder: t.TempDir(), Prices: t.TempDir(), Config: example, Code: "today", Workers: 1, Queued: 10, Longest: 365,
		Log: slog.New(slog.DiscardHandler), Publish: func(string, *pyjson.Object) {},
		Start: func(string, []string, string) (backtests.Child, error) {
			if started.Add(1) == 1 {
				panic("no such program")
			}
			active.Add(1)
			child := &quick{ended: make(chan struct{}), active: &active}
			child.end(1, nil)
			return child, nil
		},
	})
	told := make(chan string, 10)
	runs.OnFinished(func(id string, _ backtests.State, _ *pyjson.Object) error { told <- id; panic("no such hook") })
	go runs.Work(t.Context())
	var asked []string
	for range 3 {
		run, err := runs.Create(journal(t), backtests.Given{Signals: []*pyjson.Object{entry()}})
		if err != nil {
			t.Fatal(err)
		}
		asked = append(asked, run.Text("id"))
	}
	settled(t, runs)
	for i, why := range []string{"no such program", "ended with code 1", "ended with code 1"} {
		run, err := runs.Listed(asked[i])
		status := run.In("status")
		if err != nil || status.Get("state") != string(backtests.Failed) || !strings.Contains(status.Text("error"), why) {
			t.Errorf("run %d is %v, %q (%v), and not failed for %q", i, status.Get("state"), status.Text("error"), err, why)
		}
	}
	// Those that a program made, and not the first. A run is told of after it has left the line: the last one maybe not yet.
	for _, id := range asked[1:] {
		select {
		case got := <-told:
			if got != id {
				t.Errorf("run %s was told of, and not %s", got, id)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("run %s was never told of", id)
		}
	}
}

// journal is a run of the signals of two days.
func journal(t *testing.T) *pyjson.Object {
	t.Helper()
	body, err := pyjson.UnmarshalString(`{"from": "2026-10-13", "to": "2026-10-14", "indice": "us100", "source": {"kind": "journal"},
		"chart": {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "time", "timeframe": "1"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	return body.(*pyjson.Object)
}

func entry() *pyjson.Object {
	return pyjson.Obj("id", 1, "signal_uuid", "s", "action", "long", "indice", "us100", "signal_timestamp", "2026-10-13T09:00:00Z",
		"received_timestamp", "2026-10-13T09:00:01Z", "decided_at", nil, "outcome", "executed")
}

// settled waits for the line to be empty.
func settled(t *testing.T, runs *backtests.Runs) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !runs.Idle(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			running, waiting := runs.Line()
			t.Fatalf("still %d made and %d waiting", len(running), len(waiting))
		}
	}
}

// Many ask, read, name, stop, let go and make again at once, as the pages, the agents and what asks for runs by itself do:
// no run is lost, no more are made at a time than there are workers, and each ends as something.
func TestManyAskAtOnce(t *testing.T) {
	const workers, askers, each = 2, 6, 12
	var active, most, told, asked atomic.Int64
	runs := backtests.New(backtests.Options{
		Folder: t.TempDir(), Prices: t.TempDir(), Config: example, Code: "today", Workers: workers, Queued: 1000, Longest: 365,
		Log: slog.New(slog.DiscardHandler), Publish: func(string, *pyjson.Object) {},
		Start: func(_ string, arguments []string, _ string) (backtests.Child, error) {
			now := active.Add(1)
			for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
			}
			child := &quick{ended: make(chan struct{}), active: &active}
			go func() {
				time.Sleep(2 * time.Millisecond)
				child.end(0, func() {
					summary := `{"made_with": {"code": "yesterday", "version": "0.1.0"}, "days": [], "figures": {"trades": 0}}`
					if err := os.WriteFile(filepath.Join(arguments[1], "summary.json"), []byte(summary), 0o600); err != nil {
						t.Error(err)
					}
				})
			}()
			return child, nil
		},
	})
	runs.OnFinished(func(id string, _ backtests.State, _ *pyjson.Object) error {
		told.Add(1)
		runs.Idle() // a hook may ask anything of the service
		_, err := runs.Listed(id)
		if errors.Is(err, backtests.ErrUnknown) { // let go meanwhile
			return nil
		}
		return err
	})
	go runs.Work(t.Context())

	body, signal := journal(t), entry()
	var asking sync.WaitGroup
	for asker := range askers {
		asking.Go(func() {
			for number := range each {
				run, err := runs.Create(body, backtests.Given{Signals: []*pyjson.Object{signal}})
				if err != nil {
					t.Errorf("asker %d: %v", asker, err)
					return
				}
				asked.Add(1)
				id := run.Text("id")
				name := fmt.Sprintf("%d of %d", number, asker)
				_, named := runs.Update(id, backtests.Changes{Name: &name})
				var stopped, made, gone error
				switch number % 4 {
				case 0:
					_, stopped = runs.Cancel(id)
				case 1:
					_, stopped = runs.Cancel(id)
					_, made = runs.Remake([]string{id})
				case 2:
					_, stopped = runs.Cancel(id)
					gone = runs.Delete(id)
				}
				runs.List(backtests.Filter{}, 0, 50)
				runs.Paper(true)
				runs.Storage()
				// What is too late, or too early, is refused in words; nothing else goes wrong.
				for _, err := range []error{named, stopped, made, gone} {
					if err != nil && !refuse.Is(err, refuse.NotPossible) && !refuse.Is(err, refuse.Invalid) && !refuse.Is(err, refuse.NotFound) {
						t.Errorf("asker %d: %v", asker, err)
					}
				}
			}
		})
	}
	asking.Wait()
	settled(t, runs)
	if got := most.Load(); got > workers {
		t.Errorf("%d were made at once, by %d workers", got, workers)
	}
	if asked.Load() != askers*each || told.Load() == 0 {
		t.Errorf("%d runs were asked for, and %d told of", asked.Load(), told.Load())
	}
	ended := map[backtests.State]int{}
	for _, run := range runs.List(backtests.Filter{}, 0, 1000) {
		state := backtests.State(run.In("status").Text("state"))
		ended[state]++
		var request struct{ Name string }
		content, err := os.ReadFile(filepath.Join(runs.Folder, "runs", run.Text("id"), "request.json"))
		if err != nil || json.Unmarshal(content, &request) != nil || request.Name == "" {
			t.Errorf("%s: its request cannot be read: %v", run.Text("id"), err)
		}
	}
	if ended[backtests.Done] == 0 || ended[backtests.Cancelled] == 0 || len(ended) != 2 {
		t.Errorf("they ended so: %v", ended)
	}
}
