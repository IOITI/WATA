package edgeguard

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/edgewatch"
)

// Python's task is cancelled where the message is sent: no verdict is kept as said.
func TestAVerdictWhoseMessageAStopCutIsSaidAtTheNextStart(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	told := 0
	watch := &Watch{Runs: &backtests.Runs{Folder: t.TempDir()}, Log: slog.New(slog.DiscardHandler), Notify: func(ctx context.Context, _ string) error {
		told++
		stop()
		return ctx.Err()
	}}
	_ = watch.say(ctx, &Judgements{Live: &Entry{Owner: "live", Paper: &Track{Judgement: &edgewatch.Judgement{Verdict: "broken"}}}})
	if told != 1 {
		t.Fatalf("%d messages", told)
	}
	if _, err := os.Stat(filepath.Join(watch.folder(), saidFile)); err == nil {
		t.Error("the verdict is kept as said")
	}
}
