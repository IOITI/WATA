package backtests

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestARunThatCannotBeWrittenLeavesNoFolder(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 11, 4, 21, 0, 0, 0, time.UTC) }
	r := New(Options{Folder: t.TempDir(), Log: slog.New(slog.DiscardHandler), Now: now, Random: bytes.NewReader(make([]byte, 3))})
	made := filepath.Join(r.runsRoot(), "20261104-210000-000000")
	// A folder stands where its request is to be written.
	if err := os.MkdirAll(filepath.Join(made, requestFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.queue(&draft{request: pyjson.Obj("kind", "run")}); err == nil {
		t.Fatal("asked for a run that cannot be written")
	}
	if _, err := os.Stat(made); !os.IsNotExist(err) || !r.Idle() {
		t.Error("something of it is left:", err)
	}
}
