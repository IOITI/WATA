package charts

import (
	"fmt"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A chart is sent the page whole: one over 64 kB is refused, saying how to make it smaller.
func TestAChartOver64kBIsRefused(t *testing.T) {
	points := make([]any, 2000)
	for i := range points {
		points[i] = pyjson.Obj("t", fmt.Sprintf("2026-10-13T10:%02d:00", i%60), "run", 1.123456789, "random", 2.123456789)
	}
	_, err := Checked(pyjson.Obj("kind", "line", "title", "Run", "unit", "%", "source", "s", "series",
		[]any{pyjson.Obj("key", "run", "label", "Run"), pyjson.Obj("key", "random", "label", "Random")}, "points", points))
	if err == nil || !strings.Contains(err.Error(), "over 64 kB") {
		t.Error(err)
	}
}
