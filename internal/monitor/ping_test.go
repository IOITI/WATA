package monitor

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// hearing is a stream that says what it is told to of itself.
type hearing struct {
	connected bool
	last      time.Time
}

func (h *hearing) Connected() bool         { return h.connected }
func (h *hearing) LastHeard() time.Time    { return h.last }
func (*hearing) Forget(...string) []string { return nil }

// The watcher outside is told that the monitor lives only while Saxo's stream is connected and was heard within the last
// two minutes: its silence is what raises the alert.
func TestTheWatcherOutsideIsToldOnlyWhileSaxoIsHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, c := range []struct {
			connected bool
			ago       time.Duration // 0 for never heard
			hears     bool
		}{
			{true, time.Second, true}, {true, 2*time.Minute - time.Second, true}, {true, 2 * time.Minute, false},
			{false, time.Second, false}, {true, 0, false},
		} {
			stream := &hearing{connected: c.connected}
			if c.ago > 0 {
				stream.last = time.Now().Add(-c.ago)
			}
			if m := (&monitor{stream: stream}); m.hears() != c.hears {
				t.Errorf("connected %v, heard %s ago: %v", c.connected, c.ago, m.hears())
			}
		}
	})
}

// The address of the watcher is a secret of its own: what is logged and what is kept of a ping that fails give none of it.
func TestAPingThatFailsNeverSaysItsAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		said, told := &bytes.Buffer{}, []string{}
		m := &monitor{stream: &hearing{connected: true, last: time.Now().Add(time.Hour)}, main: slog.New(slog.NewTextHandler(said, nil))}
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			m.ping(ctx, "http://127.0.0.1:9/ping/made-up-secret", func(ok bool, detail string) {
				told = append(told, detail)
				if ok {
					t.Error("a ping that reached nobody is said to be fine")
				}
			})
		}()
		time.Sleep(3*time.Minute + time.Second)
		stop()
		<-ended
		if len(told) != 3 || !strings.Contains(said.String(), "The heartbeat ping failed: ") {
			t.Fatalf("%d pings, logged: %s", len(told), said)
		}
		if all := said.String() + strings.Join(told, " "); strings.Contains(all, "made-up-secret") || strings.Contains(all, "127.0.0.1:9") {
			t.Error(all)
		}
	})
}
