package trader

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

func signalAt(id string, received time.Time) *pyjson.Object {
	return pyjson.Obj("signal_uuid", id, "action", "long", "indice", "us100", "received_timestamp", received.UTC().Format("2006-01-02T15:04:05Z"))
}

func idsOf(signals []*pyjson.Object) []string {
	ids := []string{}
	for _, one := range signals {
		ids = append(ids, one.Text("signal_uuid"))
	}
	return ids
}

// A trader that starts handles nothing that was stored before it did, and only then: a restart must not replay what the web
// server still holds, a close least of all, which says nothing of its age.
func TestWhatWasStoredBeforeTheStartIsNotReplayed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		kept := map[string]string{} // the rows are written beside one another
		journal := newJournal(func(_ context.Context, d postgres.Decision) error {
			mu.Lock()
			defer mu.Unlock()
			kept[d.SignalUUID] = d.Outcome + ": " + d.Reason
			return nil
		}, slog.New(slog.DiscardHandler))
		c, err := config.Load("../../tests/test_config.json")
		if err != nil {
			t.Fatal(err)
		}
		in := newInbox(c, journal, slog.New(slog.DiscardHandler))
		now := time.Now()
		old, fresh := signalAt("stale-close", now.Add(-time.Hour)), signalAt("fresh", now.Add(-10*time.Second))
		unreadable := pyjson.Obj("signal_uuid", "unknown-age", "action", "long")
		if got := idsOf(in.fresh([]*pyjson.Object{old, fresh, unreadable})); !slices.Equal(got, []string{"fresh"}) {
			t.Errorf("at the first poll %q are handled", got)
		}
		journal.wait()
		const why = "ignored: Stored before the trader started: not replayed"
		if len(kept) != 2 || kept["stale-close"] != why || kept["unknown-age"] != why {
			t.Errorf("what was left is journaled as %+v", kept)
		}
		if got := idsOf(in.fresh([]*pyjson.Object{old, signalAt("slow-delivery", now.Add(-time.Hour))})); !slices.Equal(got, []string{"slow-delivery"}) {
			t.Errorf("after it %q are handled", got)
		}
	})
}

// The web server goes on serving the last signal of each index for as long as no other replaces it: however many come
// meanwhile, it is not handled twice.
func TestASignalStillServedIsNotForgotten(t *testing.T) {
	in := &inbox{log: slog.New(slog.DiscardHandler), polled: true, seen: recent{most: 256}}
	held := pyjson.Obj("signal_uuid", "held")
	if got := idsOf(in.fresh([]*pyjson.Object{held})); !slices.Equal(got, []string{"held"}) {
		t.Fatal(got)
	}
	for n := range 600 {
		id := "new-" + strconv.Itoa(n)
		if got := idsOf(in.fresh([]*pyjson.Object{held, pyjson.Obj("signal_uuid", id)})); !slices.Equal(got, []string{id}) {
			t.Fatalf("with %s come %q", id, got)
		}
	}
}
