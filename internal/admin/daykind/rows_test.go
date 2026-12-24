package daykind_test

import (
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
)

type rowsOf struct{ bars.Rows }

// add makes one row of a recipe: minute, open, rise, fall, close (in tenths), quotes, and which side lacks what.
func (r *rowsOf) add(one []any, start int64) {
	whole := func(i int) int64 {
		n, _ := pyjson.Whole(one[i])
		return n
	}
	minute, o, up, down, c, sides := whole(0), whole(1), whole(2), whole(3), whole(4), whole(6)
	value := func(ticks int64) float64 { return 20000.0 + float64(float64(ticks)*0.1) }
	bid := [4]float64{value(o), value(max(o, c) + up), value(min(o, c) - down), value(c)}
	ask := [4]float64{}
	for i, x := range bid {
		ask[i] = x + 1.3
		if sides == 1 {
			ask[i] = bars.Missing()
		}
	}
	if sides == 2 {
		bid[0] = bars.Missing()
	}
	if sides == 3 {
		ask[2] = bars.Missing()
	}
	r.Start = append(r.Start, start+minute*60)
	r.Bid.Open, r.Bid.High = append(r.Bid.Open, bid[0]), append(r.Bid.High, bid[1])
	r.Bid.Low, r.Bid.Close = append(r.Bid.Low, bid[2]), append(r.Bid.Close, bid[3])
	r.Ask.Open, r.Ask.High = append(r.Ask.Open, ask[0]), append(r.Ask.High, ask[1])
	r.Ask.Low, r.Ask.Close = append(r.Ask.Low, ask[2]), append(r.Ask.Close, ask[3])
	r.Updates = append(r.Updates, whole(5))
}
