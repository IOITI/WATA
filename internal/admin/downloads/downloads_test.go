package downloads

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// A download is a real child: what it prints is kept, how it ends is read, and the admin that stops takes it with it
// without writing anything more of it.
func TestADownloadIsAChildOfTheConsole(t *testing.T) {
	root := t.TempDir()
	now := func() time.Time { return time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC) }
	ended := make(chan *pyjson.Object, 1)
	d := &Downloads{
		History: providers.NewHistory(root), Log: slog.New(slog.DiscardHandler), Now: now,
		// The words of a download come after the script, which reads none of them.
		Launch:  Program(root, "/bin/sh", "-c", `echo "two days"; exit 1`, "downloader"),
		Publish: func(_ string, data *pyjson.Object) { ended <- data },
	}
	day := pytime.NewDate(2026, 10, 12)
	if _, err := d.Start(day, day, false, ""); err != nil {
		t.Fatal(err)
	}
	select {
	case data := <-ended:
		if data.Get("state") != incomplete {
			t.Fatal(data.Get("state"))
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the download did not end")
	}
	status := d.Status()
	if lines, _ := status.Get("lines").([]string); status.Get("exit_code") != int64(1) || len(lines) != 1 || lines[0] != "two days" {
		t.Fatal(status.Get("exit_code"), status.Get("lines"))
	}
	d.mu.Lock()
	first := d.task
	d.mu.Unlock()
	<-first // it still counts as under way as it is told, and there is one at a time

	d.Launch = Program(root, "/bin/sh", "-c", `exec sleep 30`, "downloader")
	if _, err := d.Start(day, day, false, ""); err != nil {
		t.Fatal(err)
	}
	d.Close()
	d.mu.Lock()
	task := d.task
	d.mu.Unlock()
	select {
	case <-task:
	case <-time.After(20 * time.Second):
		t.Fatal("closing did not stop the download")
	}
	if len(ended) != 0 || d.Status().Get("state") != interrupted {
		t.Fatal("a download of an admin that stopped is said interrupted by the next one", d.Status().Get("state"))
	}

	d.Launch = Program(root, filepath.Join(root, "no-such-program"))
	d.closed = false
	if _, err := d.Start(day, day, false, ""); err != nil {
		t.Fatal(err)
	}
	if data := <-ended; data.Get("state") != failed {
		t.Fatal(data.Get("state"))
	}
}

func TestTheKeeperStopsWithTheConsole(t *testing.T) {
	d := &Downloads{History: providers.NewHistory(t.TempDir()), Log: slog.New(slog.DiscardHandler)}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	d.Keep(ctx)
	d.LookOnce() // nothing is switched on: nothing is started
	if d.Fetching() {
		t.Fatal("a download was started")
	}
	// A setting nobody wrote by hand is said and not guessed.
	if err := os.MkdirAll(d.folder(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.file("keep.json"), []byte(`{"days": "many"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.KeepStatus(); err == nil {
		t.Fatal("days that are no number")
	}
	d.LookOnce()
}

// It looks a minute after it began and each minute from there: what cannot be read is said at each look.
func TestTheKeeperLooksEachMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		d := &Downloads{History: providers.NewHistory(t.TempDir()), Log: slog.New(slog.NewTextHandler(&log, nil))}
		if err := errors.Join(os.MkdirAll(d.folder(), 0o700), os.WriteFile(d.file("keep.json"), []byte(`{"days": "many"}`), 0o600)); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(t.Context(), 3*keepTick+keepTick/2)
		defer stop()
		d.Keep(ctx)
		if looks := strings.Count(log.String(), "Could not keep the prices up to date"); looks != 3 {
			t.Errorf("%d looks in three minutes and a half", looks)
		}
	})
}
