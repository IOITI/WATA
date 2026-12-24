package memory

import (
	"log/slog"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// Claude outside WATA keeps and changes entries, and forgets, restores, locks and pauses nothing, its own included.
func TestClaudeForgetsLocksAndPausesNothing(t *testing.T) {
	store := New(t.TempDir(), func() time.Time { return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC) },
		func(text string) string { return text }, slog.New(slog.DiscardHandler))
	claude := Claude("desk")
	if _, _, err := store.Save(claude, "mine", Change{Kind: "lesson", Description: "d", Body: "b", Create: true}); err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]func() (any, error){
		"forget":  func() (any, error) { return store.Forget(claude, "mine", int64(1), "") },
		"restore": func() (any, error) { return store.Restore(claude, 1) },
		"lock":    func() (any, error) { return store.SetLock(claude, "mine", true) },
		"pause":   func() (any, error) { return store.SetPause(claude, true) },
	} {
		if _, err := change(); err == nil {
			t.Error(what, "not refused")
		}
	}
	entries, err := store.Entries("")
	if err != nil || len(entries) != 1 || pyjson.Truthy(entries[0].Get("locked")) {
		t.Error(entries, err)
	}
}
