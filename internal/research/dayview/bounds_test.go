package dayview

import (
	"reflect"
	"testing"
)

// Where a figure stands exactly on a limit, which made-up days seldom do.
func TestOnTheLimits(t *testing.T) {
	opens := []int64{0, 10_000, 20_000, 30_000}
	for _, one := range []struct {
		rows, bar, want int
	}{{4, 10, 0}, {3, 10, 20}, {3, 20, 30}, {1, 0, 60}} {
		if got := StepFor(opens, one.rows, one.bar); got != one.want {
			t.Errorf("StepFor(%d rows, bars of %d s) = %d, not %d", one.rows, one.bar, got, one.want)
		}
	}
	// A turn is one as soon as price left its extreme by the threshold, not only past it.
	for name, one := range map[string]struct {
		closes []float64
		want   []turn
	}{
		"up then down": {[]float64{10, 12, 12, 10}, []turn{{0, "low"}, {2, "high"}, {3, "low"}}},
		"down then up": {[]float64{10, 8, 8, 10}, []turn{{0, "high"}, {2, "low"}, {3, "high"}}},
	} {
		if got := zigzag(one.closes, 2); !reflect.DeepEqual(got, one.want) {
			t.Errorf("%s: %v, not %v", name, got, one.want)
		}
	}
	all := Cut{Listed: 0, Plots: 0, Coarser: 1, Swings: 0}
	if said, _ := all.Said().([]any); len(said) != 4 {
		t.Errorf("all cut: %v", all.Said())
	}
	if none := (Cut{Listed: -1, Plots: -1, Swings: -1}).Said(); none != nil {
		t.Errorf("nothing cut: %v", none)
	}
}
