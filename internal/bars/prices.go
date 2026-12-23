package bars

import (
	"fmt"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pynum"
)

const (
	// LongestInterval is the longest bar of time that is served, a day. The shortest is Seconds.
	LongestInterval = 86_400
	// LeastDecimals is what Saxo's prices in cents have at least, whose 9.0 is 9.00.
	LeastDecimals = 2
	// MostDecimals is what a price is quoted with at most: beyond, it is noise.
	MostDecimals = 5
)

// Intervals are the lengths in seconds that the page of an instrument offers.
var Intervals = []int64{10, 30, 60, 300, 900, 3600}

// Columns are the names of what a chart is given of a bar: the start of its bucket, then the bid, the ask and the
// activity.
var Columns = []string{
	"t", "bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close", "updates",
}

// Served says whether bars of so many seconds are: any length from ten seconds to a day. One that is no multiple of ten
// seconds joins the ten-second bars that begin in each bucket.
func Served(interval int64) bool { return interval >= Seconds && interval <= LongestInterval }

// Join gives the bars of so many seconds that ten-second bars make, limit of them at most: the first open, the highest
// high, the lowest low and the last close of each bucket, each price of the ask from the bars that have it, and the
// changes of the quote added up.
func Join(rows Rows, interval int64, limit int) (Rows, error) {
	if !Served(interval) {
		return Rows{}, fmt.Errorf("Unsupported interval: %d", interval)
	}
	var joined Rows
	var bid, ask OHLC
	var bucket, updates int64
	fills := false
	for i, at := range rows.Start {
		start := floor(at, interval)
		if fills && start == bucket {
			bid.join(rows.Bid.At(i))
			ask.join(rows.Ask.At(i))
			updates += rows.Updates[i]
			continue
		}
		if fills {
			joined.Add(bucket, bid, ask, updates)
		}
		if joined.Len() == limit {
			return joined, nil
		}
		bucket, bid, ask, updates, fills = start, rows.Bid.At(i), rows.Ask.At(i), rows.Updates[i], true
	}
	if fills {
		joined.Add(bucket, bid, ask, updates)
	}
	return joined, nil
}

// Decimals is how many decimals prices are quoted with, least of them at least. One unit of the last is the tick: the
// smallest step the price takes, and what "1R" is in TradingView. The least is LeastDecimals for Saxo's prices, and 0
// for a feed whose prices carry all their decimals.
func Decimals(least int, series ...[]float64) int {
	decimals, scale := least, scaleOf(least)
	var buffer [32]byte
	for _, prices := range series {
		for _, price := range prices {
			// What so many decimals write exactly needs no more of them, and nearly every price is so. A whole one still
			// has the one that Python writes, 23000.0.
			if decimals > 0 && math.RoundToEven(price*scale)/scale == price {
				continue
			}
			text := pynum.AppendRepr(buffer[:0], price)
			point := slices.Index(text, '.')
			if point < 0 || slices.Contains(text, 'e') {
				continue // nan, inf, or one written as 1.5e-07: there are no decimals to read
			}
			if has := len(text) - point - 1; has > decimals {
				decimals, scale = has, scaleOf(has)
			}
			if decimals >= MostDecimals {
				return MostDecimals
			}
		}
	}
	return decimals
}

// scaleOf is how many ticks a point is.
func scaleOf(decimals int) float64 { return math.Pow10(decimals) }

// Tick is one step of a price quoted with so many decimals: what a range of R60 counts sixty of. It is the instrument's
// own, so one R differs from a feed to another: Capital.com's US100 has a tick of 0.1 (R60 is 6 points), Dukascopy's one
// of 0.001 (R60 is 0.06 points, and 6 points are R6000).
func Tick(decimals int) float64 { return pynum.Round(pynum.Pow(10, float64(-decimals)), decimals) }

// Points is the size of range bars of so many ticks, in the instrument's own points.
func Points(ticks int64, decimals int) float64 {
	return pynum.Round(float64(ticks)*pynum.Pow(10, float64(-decimals)), decimals)
}
