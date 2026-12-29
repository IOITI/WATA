package nightly

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
)

// A nightly run is kept by the next while another bar size of it is there.
func TestTheBaseOfAFamilyOfSizesIsKept(t *testing.T) {
	made := New(Options{Runs: backtests.New(backtests.Options{Folder: t.TempDir(), Config: "../../../etc/config_example.json", Log: slog.New(slog.DiscardHandler)}),
		Log: slog.New(slog.DiscardHandler)})
	base := &listed{Object: pyjson.Obj("id", "20261201-080000-aaaaaa")}
	other := &listed{Object: pyjson.Obj("id", "20261201-090000-aaaaaa", "sizes_of", "20261201-080000-aaaaaa")}
	found := made.rests([]*listed{base, other})
	if kept := found.on(base); !slices.Equal(kept, []string{"judged"}) {
		t.Errorf("the base is kept for %v", kept)
	}
	if kept := found.on(other); len(kept) != 0 {
		t.Errorf("the other is kept for %v", kept)
	}
	// Another size is a run of its own: it may be a nightly run's template.
	if other.derived() != "" {
		t.Error("it is taken for a run made from another")
	}
}
