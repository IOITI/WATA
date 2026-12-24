package monitor

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/postgres"
)

// shownValues is the table of the live values, as it was asked to hold them.
type shownValues struct {
	rows
	mu      sync.Mutex
	written [][]postgres.LiveValue
	refuses int // the writes it fails, from the first
}

func (s *shownValues) ReplaceLiveValues(_ context.Context, values []postgres.LiveValue) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, values)
	if len(s.written) <= s.refuses {
		return errors.New("no database")
	}
	return nil
}

// The values are written when they changed, and once at the start whatever they are: a service of before may have left its
// own. A write that failed is made again.
func TestTheLiveValuesArePublishedWhenTheyChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		table := &shownValues{refuses: 1}
		m := &monitor{rows: table, watched: map[string]*watched{}, main: slog.New(slog.DiscardHandler)}
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			m.publishValues(ctx, time.Second)
		}()
		after := func(seconds int, writes, held int) {
			t.Helper()
			time.Sleep(time.Duration(seconds) * time.Second)
			synctest.Wait()
			table.mu.Lock()
			defer table.mu.Unlock()
			if len(table.written) != writes || len(table.written[writes-1]) != held {
				t.Fatalf("%d writes, not %d holding %d: %v", len(table.written), writes, held, table.written)
			}
		}
		time.Sleep(500 * time.Millisecond)
		after(1, 1, 0) // refused
		after(1, 2, 0) // made again, and it clears what was there
		after(5, 2, 0) // nothing changed
		m.mu.Lock()
		m.watched["p1"] = &watched{live: &postgres.LiveValue{PositionID: "p1", Bid: 10.1, Percent: 1}}
		m.mu.Unlock()
		after(5, 3, 1)
		m.mu.Lock()
		delete(m.watched, "p1")
		m.mu.Unlock()
		after(5, 4, 0)
		stop()
		<-ended
	})
}
