package trader

import (
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"
)

// The trader handles one signal after the other: a queue that takes nothing is given up after 5 s.
func TestAHandOverWaitsForTheQueueNoLonger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := toMonitor(func(ctx context.Context, _ []byte) error { <-ctx.Done(); return ctx.Err() }, slog.New(slog.DiscardHandler))
		from := time.Now()
		if silent(t.Context(), "5001", "Explicit Close (All)") || time.Since(from) != 5*time.Second {
			t.Errorf("waited %s", time.Since(from))
		}
	})
}
