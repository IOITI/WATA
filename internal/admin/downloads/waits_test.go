package downloads

import (
	"log/slog"
	"testing"

	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/pyjson"
)

// One day the server left hours unanswered is enough to leave it alone longer, whatever the days after it.
func TestOneUnansweredDayLengthensTheWait(t *testing.T) {
	d := &Downloads{History: providers.NewHistory(t.TempDir()), Log: slog.New(slog.DiscardHandler)}
	report := pyjson.Obj("days", []any{
		pyjson.Obj("day", "2026-10-01", "status", "partial", "unanswered_hours", []any{int64(3)}),
		pyjson.Obj("day", "2026-10-02", "status", "ready"),
	})
	for _, want := range []int64{1, 2} {
		if err := d.afterFetch("done", report, "other"); err != nil {
			t.Fatal(err)
		}
		if failures, _ := pyjson.Whole(d.object("keeper.json").Get("failures")); failures != want {
			t.Errorf("%d failure(s), want %d", failures, want)
		}
	}
}
