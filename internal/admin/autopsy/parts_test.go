package autopsy

import (
	"math"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// Half of it was sold at 4 %: at its best of 10 %, the position as a whole made 7 %, and that is what a day's target sees.
func TestTheBestOfATradeInTwoPartsIsOfTheWhole(t *testing.T) {
	trade := pyjson.Obj("max_performance_percent", 10.0, "units", int64(4))
	if best := bestOf(trade); best != 10 {
		t.Errorf("sold whole: %v", best)
	}
	trade.Set("parts", []any{pyjson.Obj("units", int64(2), "performance_percent", 4.0), pyjson.Obj("units", int64(2), "performance_percent", 1.0)})
	if best := bestOf(trade); math.Abs(best-7) > 1e-9 {
		t.Errorf("sold in two parts: %v", best)
	}
}
