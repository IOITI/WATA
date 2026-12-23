package disk

import (
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// secondsADay makes days of seconds.
const secondsADay = 86_400

// Moment reads when a sample was taken (ISO 8601). placed says whether it gave how far from UTC its clock is, and read
// whether it is a moment at all.
func Moment(value any) (at time.Time, placed, read bool) {
	at, placed, err := pytime.Parse(strings.ReplaceAll(pytext.Str(value), "Z", "+00:00"))
	return at, placed, err == nil
}

// Point is a figure at a moment.
type Point struct {
	At    time.Time
	Value float64
}

// PerDay is how much a figure moves in a day, by least squares; not known when the points are fewer than three or span
// less than leastDays.
func PerDay(points []Point, leastDays float64) (float64, bool) {
	if len(points) < 3 {
		return 0, false
	}
	first := slices.MinFunc(points, func(a, b Point) int { return a.At.Compare(b.At) }).At
	xs, ys := make([]float64, len(points)), make([]float64, len(points))
	for i, p := range points {
		xs[i], ys[i] = pytime.Seconds(p.At.Sub(first))/secondsADay, p.Value
	}
	if slices.Max(xs)-slices.Min(xs) < leastDays {
		return 0, false
	}
	meanX := pynum.Sum(xs) / float64(len(xs))
	meanY := pynum.Sum(ys) / float64(len(ys))
	squares, products := make([]float64, len(xs)), make([]float64, len(xs))
	for i := range xs {
		squares[i] = pynum.Pow(xs[i]-meanX, 2)
		products[i] = float64((xs[i] - meanX) * (ys[i] - meanY))
	}
	spread := pynum.Sum(squares)
	if spread == 0 {
		return 0, false
	}
	return pynum.Sum(products) / spread, true
}
