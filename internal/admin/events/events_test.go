package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

var silent = slog.New(slog.DiscardHandler)

// world is WATA at one look.
type world struct {
	At        int
	Failing   string
	Positions string
	Closed    string
	Journal   string
	Paused    bool
	Statuses  map[string]health.Status
	Login     health.Login
	Told      []string
}

func (w *world) sources() Sources {
	failed := func(place string) error {
		if w.Failing == place {
			return errors.New("cannot be read")
		}
		return nil
	}
	return Sources{
		OpenPositions: func(context.Context) ([]*pyjson.Object, error) {
			read, _ := pyjson.UnmarshalString(w.Positions)
			var positions []*pyjson.Object
			for _, one := range read.([]any) {
				positions = append(positions, one.(*pyjson.Object))
			}
			return positions, failed("positions")
		},
		Position: func(_ context.Context, id string) (*pyjson.Object, error) {
			read, _ := pyjson.UnmarshalString(w.Closed)
			closed, _ := read.(*pyjson.Object).Get(id).(*pyjson.Object)
			return closed, failed("closed")
		},
		Decisions: func(context.Context, int) ([]*pyjson.Object, error) {
			var entries []*pyjson.Object
			for id := range strings.FieldsSeq(w.Journal) {
				entries = append(entries, pyjson.Obj("signal_uuid", id, "action", "short", "indice", "us100", "outcome", "executed", "other", 1))
			}
			return entries, failed("journal")
		},
		Paused: func(context.Context) (bool, error) { return w.Paused, failed("pause") },
		Health: func(context.Context) []health.Entry {
			var entries []health.Entry
			for _, id := range []string{"saxo", "web_server", "trader", "rabbitmq"} {
				name := map[string]string{"saxo": "Saxo", "web_server": "Web_Server", "trader": "Trader", "rabbitmq": "Rabbitmq"}[id]
				entries = append(entries, health.Entry{ID: id, Name: name, Status: w.Statuses[id], Detail: "is " + string(w.Statuses[id])})
			}
			return entries
		},
		Login: func(context.Context) (health.Login, error) { return w.Login, failed("login") },
	}
}

func TestWhatChangedBetweenTwoLooksIsTold(t *testing.T) {
	reference.Each(t, "looks", func(c struct{ Steps []*world }) error {
		var different error
		synctest.Test(t, func(t *testing.T) {
			hub, start := NewHub(), time.Now()
			happening, leave := hub.Listen()
			defer leave()
			watcher := Watcher{Hub: hub, Log: silent}
			for i, step := range c.Steps {
				time.Sleep(time.Until(start.Add(time.Duration(step.At) * time.Millisecond)))
				watcher.Sources = step.sources()
				watcher.look(t.Context())
				told := []string{}
				for len(happening) > 0 {
					told = append(told, string(pyjson.MustMarshal((<-happening).Object(), pyjson.Style{})))
				}
				slices.Sort(told)
				if !reflect.DeepEqual(told, step.Told) && different == nil {
					different = reference.Different(fmt.Sprintf("look %d (%s fails)", i, step.Failing), strings.Join(told, "\n"), strings.Join(step.Told, "\n"))
				}
			}
		})
		return different
	})
}

func TestTheWatcherOnlyLooksWhileSomeoneListens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		looks, paused := atomic.Int64{}, atomic.Bool{}
		w := world{Positions: "[]", Closed: "{}"}
		sources := w.sources()
		sources.Paused = func(context.Context) (bool, error) {
			looks.Add(1)
			return paused.Load(), nil
		}
		watcher := &Watcher{Hub: NewHub(), Sources: sources, Log: silent}
		done := make(chan struct{})
		go func() { watcher.Run(ctx); close(done) }()
		time.Sleep(time.Hour)
		if looks.Load() != 0 {
			t.Errorf("%d looks with nobody there", looks.Load())
		}
		happening, leave := watcher.Hub.Listen()
		synctest.Wait()
		if looks.Load() != 1 {
			t.Errorf("%d looks as someone came", looks.Load())
		}
		paused.Store(true)
		time.Sleep(lookEvery)
		synctest.Wait()
		if event := <-happening; event.Kind != "entries_paused" || string(pyjson.MustMarshal(event.Object(), pyjson.Style{})) != `{"type": "entries_paused"}` {
			t.Errorf("told %v", event)
		}
		leave()
		leave() // twice is once
		time.Sleep(time.Hour)
		paused.Store(false)
		looks.Store(0)
		happening, leave = watcher.Hub.Listen()
		defer leave()
		time.Sleep(lookEvery)
		synctest.Wait()
		if looks.Load() != 2 || len(happening) != 0 {
			t.Errorf("%d looks, %d events: what changed while nobody was there is news to nobody", looks.Load(), len(happening))
		}
		stop()
		<-done
	})
}

func TestTheDecisionsAreToldInTheirOrder(t *testing.T) {
	w := world{Positions: "[]", Closed: "{}", Journal: "s1"}
	watcher := &Watcher{Hub: NewHub(), Sources: w.sources(), Log: silent}
	happening, leave := watcher.Hub.Listen()
	defer leave()
	watcher.look(t.Context())
	w.Journal = "s3 s2 s1"
	watcher.look(t.Context())
	if first, second := (<-happening).Data.Get("signal_uuid"), (<-happening).Data.Get("signal_uuid"); first != "s2" || second != "s3" {
		t.Errorf("told %v then %v", first, second)
	}
}

func TestAPageThatStoppedReadingLosesWhatComesAfter(t *testing.T) {
	hub := NewHub()
	happening, leave := hub.Listen()
	defer leave()
	for range waiting + 5 {
		hub.Publish("x", nil)
	}
	if len(happening) != waiting {
		t.Errorf("%d events wait", len(happening))
	}
}

// What was said of a position's refused sales goes with the position: nothing is kept of those that left.
func TestAPositionSoldAtLastIsForgotten(t *testing.T) {
	refused := `[{"position_id": "p1", "sell_refusals": {"count": 2}}]`
	w := world{Positions: refused, Closed: "{}"}
	watcher := &Watcher{Hub: NewHub(), Sources: w.sources(), Log: silent}
	watcher.look(t.Context())
	w.Positions = "[]"
	watcher.look(t.Context())
	if len(watcher.seen.refused) != 0 {
		t.Errorf("still kept: %v", watcher.seen.refused)
	}
}
