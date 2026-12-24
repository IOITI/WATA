package daykind

import (
	"math"
	"slices"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// FeaturesVersion is that of the sessions as they are kept: one kept under another is computed again.
const FeaturesVersion = 2

const (
	stepSeconds      = 300
	staleSeconds     = 300
	leastBars        = 10
	firstHourMinutes = 60
	// crossBand is how far from the average price a close must be to have crossed it, in percent.
	crossBand        = 0.02
	referenceMinutes = 30
)

// EarlyMinutes are the first minutes of a window that are measured on their own.
var EarlyMinutes = []int{30, 60}

var reversalLadder = []float64{0.1, 0.15, 0.2, 0.3, 0.4, 0.5, 0.75, 1.0}

// The US market's day.
const (
	USOpenDay  = "open"
	USClosed   = "closed"
	EarlyClose = "early_close"
)

// Bar is a minute of the index at the middle of bid and ask.
type Bar struct {
	T                      int64
	Open, High, Low, Close float64
	Updates                int64
}

// MidBars are the bars at the middle of the two sides, at the bid where there is no ask, those without a bid left out.
func MidBars(rows bars.Rows) []Bar {
	found := make([]Bar, 0, len(rows.Start))
	for i, t := range rows.Start {
		bid, ask := rows.Bid, rows.Ask
		if bars.IsMissing(bid.Open[i]) || bars.IsMissing(bid.Close[i]) {
			continue
		}
		one := Bar{T: t, Open: bid.Open[i], High: bid.High[i], Low: bid.Low[i], Close: bid.Close[i], Updates: rows.Updates[i]}
		if !bars.IsMissing(ask.Open[i]) && !bars.IsMissing(ask.High[i]) && !bars.IsMissing(ask.Low[i]) && !bars.IsMissing(ask.Close[i]) {
			one.Open, one.High = (bid.Open[i]+ask.Open[i])/2, (bid.High[i]+ask.High[i])/2
			one.Low, one.Close = (bid.Low[i]+ask.Low[i])/2, (bid.Close[i]+ask.Close[i])/2
		}
		found = append(found, one)
	}
	return found
}

// from is the place of the first bar at or after a moment.
func from(found []Bar, at float64) int {
	place, _ := slices.BinarySearchFunc(found, at, func(b Bar, at float64) int {
		if float64(b.T) < at {
			return -1
		}
		return 1
	})
	return place
}

func within(found []Bar, start, end float64) []Bar {
	first, last := from(found, start), from(found, end-minute+1)
	return found[first:max(first, last)]
}

// ReferenceClose is the last price of the half hour before a moment, false when it holds no bar.
func ReferenceClose(found []Bar, at float64) (float64, bool) {
	before := within(found, at-referenceMinutes*minute, at)
	if len(before) == 0 {
		return 0, false
	}
	return before[len(before)-1].Close, true
}

// turns are how often the price turned by threshold at least.
func turns(closes []float64, threshold float64) int {
	count, trend, extreme, lowest, highest := 0, 0, 0, 0, 0
	for place := 1; place < len(closes); place++ {
		value := closes[place]
		switch trend {
		case 0:
			if value < closes[lowest] {
				lowest = place
			}
			if value > closes[highest] {
				highest = place
			}
			if value-closes[lowest] >= threshold {
				count, trend, extreme = count+1, 1, place
			} else if closes[highest]-value >= threshold {
				count, trend, extreme = count+1, -1, place
			}
		case 1:
			if value >= closes[extreme] {
				extreme = place
			} else if closes[extreme]-value >= threshold {
				count, trend, extreme = count+1, -1, place
			}
		default:
			if value <= closes[extreme] {
				extreme = place
			} else if value-closes[extreme] >= threshold {
				count, trend, extreme = count+1, 1, place
			}
		}
	}
	if trend != 0 {
		count++
	}
	return max(0, count-2)
}

// stepCloses are the price every five minutes, the boundaries without a fresh one left out, and those at zero.
func stepCloses(found []Bar, start, end float64) []float64 {
	var closes []float64
	keep := func(price float64) {
		if price != 0 {
			closes = append(closes, price)
		}
	}
	keep(found[0].Open)
	for boundary := start + stepSeconds; boundary <= end+1e-6; boundary += stepSeconds {
		place := from(found, boundary-minute+1) - 1
		if place >= 0 && boundary-float64(found[place].T+minute) <= staleSeconds {
			keep(found[place].Close)
		}
	}
	return closes
}

// Point is the average price of a window up to a bar.
type Point struct {
	T     int64
	Price float64
}

// AverageLine is the average price from the window's start, each bar weighted by its quotes when any has some.
func AverageLine(found []Bar, start, end float64) []Point {
	inside := within(found, start, end)
	weighted := updatesOf(inside) > 0
	var line []Point
	total, weight := 0.0, 0.0
	for _, b := range inside {
		share := 1.0
		if weighted {
			share = float64(b.Updates)
		}
		total += float64((b.High + b.Low + b.Close) / 3 * share)
		weight += share
		if weight > 0 {
			line = append(line, Point{b.T, total / weight})
		}
	}
	return line
}

func updatesOf(found []Bar) int64 {
	var sum int64
	for _, b := range found {
		sum += b.Updates
	}
	return sum
}

// rounded is round(value, digits), null for what is no number. A whole number stays one.
func rounded(value any, digits int) any {
	switch v := value.(type) {
	case nil:
		return nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}
		return pynum.Round(v, digits)
	}
	return value
}

func round4(x float64) any { return rounded(x, 4) }

func addAverage(figures *pyjson.Object, found []Bar, start, end float64) {
	line := map[int64]float64{}
	for _, p := range AverageLine(found, start, end) {
		line[p.T] = p.Price
	}
	crosses, side, above, counted := 0, 0, 0, 0
	for _, b := range found {
		average, there := line[b.T]
		if !there {
			continue
		}
		counted++
		if b.Close > average {
			above++
		}
		band := float64(average*crossBand) / 100
		now := side
		if b.Close > average+band {
			now = 1
		} else if b.Close < average-band {
			now = -1
		}
		if side != 0 && now != 0 && now != side {
			crosses++
		}
		side = now
	}
	var price, share any
	if len(found) > 0 {
		if last, there := line[found[len(found)-1].T]; there {
			price = round4(last)
		}
	}
	if counted > 0 {
		share = round4(float64(above) / float64(counted))
	}
	figures.Set("average_price", price).Set("average_weighted", updatesOf(found) > 0).
		Set("average_crosses", crosses).Set("above_average_share", share)
}

// addFigures measures bars from start to limit; previousClose is 0 when there is none.
func addFigures(figures *pyjson.Object, found []Bar, start, limit, previousClose float64) {
	opened, closed := found[0].Open, found[len(found)-1].Close
	highPlace, lowPlace := 0, 0
	for i, b := range found {
		if b.High > found[highPlace].High {
			highPlace = i
		}
		if b.Low < found[lowPlace].Low {
			lowPlace = i
		}
	}
	high, low := found[highPlace].High, found[lowPlace].Low
	spread := high - low
	steps := stepCloses(found, start, limit)
	var moves, squares []float64
	path := 0.0
	{
		var sizes []float64
		for i := 1; i < len(steps); i++ {
			before, after := steps[i-1], steps[i]
			moves = append(moves, after-before)
			sizes = append(sizes, math.Abs(after-before))
			change := pynum.Log(after / before)
			squares = append(squares, float64(change*change))
		}
		path = pynum.Sum(sizes)
	}
	efficiency := 0.0
	if path > 0 {
		efficiency = math.Abs(steps[len(steps)-1]-steps[0]) / path
	}
	var volatility, kept, walk any
	if len(moves) > 0 {
		volatility = round4(float64(math.Sqrt(pynum.Sum(squares)) * 100))
		kept = round4(efficiency)
		walk = round4(float64(efficiency * math.Sqrt(float64(len(moves)))))
	}
	location, body := 0.5, 0.0
	if spread > 0 {
		location, body = (closed-low)/spread, math.Abs(closed-opened)/spread
	}
	figures.Set("open", round4(opened)).Set("high", round4(high)).Set("low", round4(low)).Set("close", round4(closed)).
		Set("high_minute", int64(pynum.FloorDiv(float64(found[highPlace].T)-start, minute))).
		Set("low_minute", int64(pynum.FloorDiv(float64(found[lowPlace].T)-start, minute))).
		Set("change_percent", round4(float64((closed-opened)/opened*100))).
		Set("range_percent", round4(float64(spread/opened*100))).
		Set("volatility_percent", volatility).Set("steps", len(moves)).Set("efficiency", kept).
		Set("efficiency_walk", walk).Set("close_location", round4(location)).Set("body_share", round4(body)).
		Set("updates", updatesOf(found))
	addAverage(figures, found, start, limit)
	var gap, touched any
	if previousClose != 0 {
		gap = round4(float64((opened - previousClose) / previousClose * 100))
		for _, b := range found {
			if b.Low <= previousClose && previousClose <= b.High {
				touched = int64(pynum.FloorDiv(float64(b.T)-start, minute))
				break
			}
		}
	}
	figures.Set("gap_percent", gap).Set("gap_touched_minute", touched)
}

func measure(figures *pyjson.Object, found []Bar, start, limit, previousClose float64) {
	hole, before := 0.0, start-minute
	for i := 0; i <= len(found); i++ {
		after := limit
		if i < len(found) {
			after = float64(found[i].T)
		}
		if i == 0 || after-before > hole {
			hole = after - before
		}
		before = after
	}
	figures.Set("longest_hole", int64(pynum.FloorDiv(hole, minute))-1)
	addFigures(figures, found, start, limit, previousClose)
	high, _ := pyjson.Number(figures.Get("high"))
	low, _ := pyjson.Number(figures.Get("low"))
	opened, spread := found[0].Open, high-low
	var firstHour any
	first := within(found, start, start+firstHourMinutes*minute)
	if len(first) > 0 && limit-start >= firstHourMinutes*minute {
		top, bottom := first[0].High, first[0].Low
		for _, b := range first {
			top, bottom = max(top, b.High), min(bottom, b.Low)
		}
		firstRange := top - bottom
		var share any
		if spread > 0 {
			share = round4(firstRange / spread)
		}
		firstHour = pyjson.Obj("range_percent", round4(float64(firstRange/opened*100)), "share", share,
			"change_percent", round4(float64((first[len(first)-1].Close-opened)/opened*100)))
	}
	figures.Set("first_hour", firstHour)
	closes := make([]float64, len(found))
	for i, b := range found {
		closes[i] = b.Close
	}
	reversals := &pyjson.Object{}
	for _, size := range reversalLadder {
		reversals.Set(pynum.General(size, 6), turns(closes, float64(opened*size)/100))
	}
	figures.Set("reversals", reversals)
	major := 0
	if spread > 0 {
		major = turns(closes, spread/2)
	}
	figures.Set("major_turns", major)
}

// windowFeatures measures one window; previousClose is 0 when there is none, upto nil for a window that is over.
func windowFeatures(found []Bar, start, end, previousClose float64, upto *float64) *pyjson.Object {
	limit := end
	if upto != nil {
		limit = max(start, min(end, *upto-pynum.Mod(*upto-start, minute)))
	}
	inside := within(found, start, limit)
	minutes := int64(pynum.FloorDiv(limit-start, minute))
	var coverage any = 0.0
	if minutes != 0 {
		coverage = round4(float64(len(inside)) / float64(minutes))
	}
	features := pyjson.Obj("start", UTCISO(start), "end", UTCISO(end), "minutes", minutes, "bars", len(inside), "coverage", coverage)
	if limit < end {
		features.Set("partial", true)
	}
	if len(inside) < leastBars {
		return features
	}
	measure(features, inside, start, limit, previousClose)
	early := &pyjson.Object{}
	for _, in := range EarlyMinutes {
		cut := start + float64(in)*minute
		head := within(inside, start, cut)
		if cut <= limit && len(head) >= leastBars {
			one := pyjson.Obj("minutes", in, "bars", len(head), "coverage", round4(float64(len(head))/float64(in)))
			measure(one, head, start, cut, previousClose)
			early.Set(pynum.General(float64(in), 6), one)
		}
	}
	return features.Set("early", early)
}

// Session is what a day is measured from, beside its bars.
type Session struct {
	Day     pytime.Date
	Windows []Window
	// Previous is the close before, {"close": price, ...}, nil when none is known.
	Previous *pyjson.Object
	US       string
	// EarlyClose is when the US closes early, 0 when it does not.
	EarlyClose float64
	// Upto is the moment a session under way is measured to, nil for one that is over.
	Upto *float64
}

// Entry is the session as it is kept: its windows measured and the price it closed at.
func (s Session) Entry(found []Bar) (*pyjson.Object, error) {
	before, _ := pyjson.Real(s.Previous.Get("close"))
	var previous any
	if s.Previous != nil {
		previous = s.Previous
	}
	windows := &pyjson.Object{}
	entry := pyjson.Obj("v", FeaturesVersion, "us", s.US, "previous", previous, "windows", windows)
	for _, window := range s.Windows {
		start, end, is, err := window.Bounds(s.Day, s.EarlyClose)
		if err != nil {
			return nil, err
		}
		if is {
			windows.Set(window.Name, windowFeatures(found, start, end, before, s.Upto))
		}
	}
	closing := USClose(s.Day, s.EarlyClose)
	var closed any
	if s.Upto == nil || *s.Upto >= closing {
		if price, is := ReferenceClose(found, closing); is {
			closed = pyjson.Obj("price", round4(price), "at", UTCISO(closing))
		}
	}
	return entry.Set("close", closed), nil
}
