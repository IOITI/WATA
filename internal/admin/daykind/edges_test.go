package daykind

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Only a move with a sign is up or down: a move of nothing is neither.
func TestUpAndDownAreReadFromAMovesSign(t *testing.T) {
	for _, c := range []struct{ change, want any }{
		{0.4, "up"}, {-0.01, "down"}, {int64(0), nil}, {0.0, nil}, {nil, nil}, {"up", nil},
	} {
		if got := wayOf(c.change); got != c.want {
			t.Errorf("%v: %v", c.change, got)
		}
	}
}

// A window that an early close cuts is there down to ten minutes, and not under them.
func TestAWindowWithLessThanTenMinutesLeftIsNotThere(t *testing.T) {
	window := Window{Name: "us", Start: "09:30", End: "16:00", Timezone: "America/New_York"}
	day, err := pytime.ParseDate("2026-11-27")
	if err != nil {
		t.Fatal(err)
	}
	start, _, _, err := window.Bounds(day, 0)
	if err != nil {
		t.Fatal(err)
	}
	for after, want := range map[float64]bool{5 * 60: false, leastBars * 60: true} {
		if _, _, is, _ := window.Bounds(day, start+after); is != want {
			t.Errorf("%v s after the start: %v", after, is)
		}
	}
}

// The activity of a window is its quotes a minute, set against that of the sessions before.
func TestTheActivityIsTheQuotesAMinute(t *testing.T) {
	if got := activityOf(pyjson.Obj("updates", int64(300), "bars", int64(60))); got != 5 {
		t.Fatal(got)
	}
}

// A figure that hardly ever moves is still weighed by how far its rare moves go.
func TestAFigureThatRarelyMovesKeepsASpread(t *testing.T) {
	if _, kept := scaleOf([]float64{1, 1, 1, 1, 1, 1, 1, 1, 9}); !kept {
		t.Fatal("left out")
	}
	if _, kept := scaleOf([]float64{1, 1, 1}); kept {
		t.Fatal("a figure that never moves is kept")
	}
}
