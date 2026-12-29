package nightly

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
)

// A nightly run is kept by the next while another bar size of it, or its twin, is there.
func TestTheBaseOfASizeOrOfATwinIsKept(t *testing.T) {
	made := New(Options{Runs: backtests.New(backtests.Options{Folder: t.TempDir(), Config: "../../../etc/config_example.json", Log: slog.New(slog.DiscardHandler)}),
		Log: slog.New(slog.DiscardHandler)})
	base := &listed{Object: pyjson.Obj("id", "20261201-080000-aaaaaa")}
	// Another size of it, or the same with a rule of its own.
	for _, key := range []string{"sizes_of", "switched_of"} {
		other := &listed{Object: pyjson.Obj("id", "20261201-090000-aaaaaa", key, "20261201-080000-aaaaaa")}
		found := made.rests([]*listed{base, other})
		if kept := found.on(base); !slices.Equal(kept, []string{"judged"}) {
			t.Errorf("%s: the base is kept for %v", key, kept)
		}
		if kept := found.on(other); len(kept) != 0 {
			t.Errorf("%s: the other is kept for %v", key, kept)
		}
		// It is a run of its own: it may be a nightly run's template.
		if other.derived() != "" {
			t.Errorf("%s: it is taken for a run made from another", key)
		}
	}
}
