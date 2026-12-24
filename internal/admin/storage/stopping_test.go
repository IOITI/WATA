package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Python's task is cancelled where the message is sent: the level is not kept as said.
func TestALevelWhoseMessageAStopCutIsSaidAtTheNextStart(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	watch := watching(t.TempDir(), time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC))
	// A sample of a disk nearly full.
	put(t, watch.Root, "latest.json", `{"at": "2026-12-23T09:30:00+00:00", "root": {"total": 1000, "free": 10, "used": 990}}`)
	told := 0
	watch.Notify = func(ctx context.Context, _ string) error {
		told++
		stop()
		return ctx.Err()
	}
	_ = watch.Tick(ctx)
	if told != 1 {
		t.Fatalf("%d messages for %s", told, watch.Judged().Level)
	}
	if _, err := os.Stat(filepath.Join(watch.State, saidFile)); err == nil {
		t.Error("the level is kept as said")
	}
}
