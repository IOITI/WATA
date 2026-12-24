package store

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestPruningKeepsWhatIsAtWork(t *testing.T) {
	s := New(t.TempDir(), slog.New(slog.DiscardHandler))
	var want []string
	for i, status := range []string{"idle", "queued", "running", "waiting"} {
		id := "20250101-000000-00000" + string(rune('0'+i))
		if err := s.Create(pyjson.Obj("id", id, "status", status, "updated_at", "2025-01-01T00:00:00Z")); err != nil {
			t.Fatal(err)
		}
		if status == "idle" {
			want = []string{id}
		}
	}
	removed, err := s.Prune(1_796_000_000, 30)
	if err != nil || !slices.Equal(removed, want) {
		t.Error(removed, err)
	}
}
