package storage

import (
	"context"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestTheHealthLineFollowsTheLevelAndKeepEndsWithItsContext(t *testing.T) {
	folder := t.TempDir()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	watch := watching(folder, at)
	if entry, shown := watch.Health(t.Context()); !shown || entry.Status != health.Unknown || entry.ID != "disk" || entry.Name != "Disk space" {
		t.Error(entry, shown)
	}
	for available, status := range map[int]health.Status{40: health.OK, 12: health.Warning, 3: health.Down} {
		put(t, folder, "disk/latest.json", written(pyjson.Obj(
			"at", "2026-11-16T12:00:00+00:00", "filesystems", []any{pyjson.Obj(
				"total", 96_000_000_000, "available", available*1_000_000_000, "wata", true)},
		)))
		if entry, _ := watch.Health(t.Context()); entry.Status != status || entry.Detail == "" {
			t.Error(available, entry)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	ended := make(chan struct{})
	go func() { watch.Keep(ctx); close(ended) }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("kept on")
	}
}
