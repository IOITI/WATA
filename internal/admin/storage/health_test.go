package storage

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/disk"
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

func TestWhatTheMadeUpCasesDoNotMeet(t *testing.T) {
	folder := t.TempDir()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	watch := watching(folder, at)
	line := `{"at":"2026-11-16T12:00:00+00:00"}` + "\n"
	put(t, folder, "disk/samples.jsonl", line)
	if n := len(watch.samples()); n != 1 {
		t.Fatal(n)
	}
	put(t, folder, "disk/samples.jsonl", line+line)
	if n := len(watch.samples()); n != 2 {
		t.Error("the file that changed is not read again", n)
	}
	if _, err := watch.Projection(&pyjson.Object{}, []int64{1, 2, 3, 4, 5, 6, 7, 8, 9}); err == nil {
		t.Error("nine horizons taken")
	}
	aDayLate := []disk.Kept{{At: at.Add(24 * time.Hour), Sample: &pyjson.Object{}}}
	if sampleNear(aDayLate, at) == nil || sampleNear(aDayLate, at.Add(-time.Second)) != nil {
		t.Error("a sample a day after is the last one taken")
	}
	put(t, folder, "disk/latest.json", aSampleOfElevenHoursAgo)
	if entry, _ := watch.Health(t.Context()); entry.Status != health.Warning {
		t.Error("a stopped timer is a warning", entry)
	}
	status, err := pyjson.UnmarshalString(`{"installed":["0.9.0","0.8.0","0.7.0","0.6.0","0.5.0","0.4.0","0.3.0"],
		"containers":[{"version":"0.6.0"}],"last":{"steps":[{"before":"wata-base:0.5.0","after":"wata-base:0.4.0"}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := written(releasesToGo(status.(*pyjson.Object), &pyjson.Object{})); got != `[{"version": "0.3.0", "bytes": null}]` {
		t.Error(got)
	}
}

func TestAStoppedTimerIsSaidOnTelegram(t *testing.T) {
	folder := t.TempDir()
	watch := watching(folder, time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC))
	var told []string
	watch.Notify = func(_ context.Context, text string) error { told = append(told, text); return nil }
	put(t, folder, "disk/latest.json", aSampleOfElevenHoursAgo)
	for range 2 {
		if err := watch.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || !strings.HasPrefix(told[0], "⚠️ WATA: Disk: No sample of the disk for 11 h") {
		t.Error(told)
	}
}

const aSampleOfElevenHoursAgo = `{"at":"2026-11-16T01:00:00+00:00","filesystems":[{"total":96000000000,"available":40000000000,"wata":true}]}`
