package recorded

import (
	"math"
	"time"

	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Step is how long a bar lasts, in seconds. Bars begin at its multiples.
const Step = 10

// Boundary is the first moment at or after this one a price is read at.
func Boundary(moment float64) int64 { return int64(math.Ceil(pynum.Round(moment, 6)/Step)) * Step }

// UTC is a moment as the files say it, the second it falls in: 2026-10-12T08:00:00Z.
func UTC(moment float64) string {
	return time.Unix(int64(math.Floor(pynum.Round(moment, 6))), 0).UTC().Format(pytime.Zulu)
}

// Bounds are a day's local midnight and the next one: 23 or 25 hours apart on the days the clocks change.
func Bounds(day pytime.Date, zone *time.Location) (start, end int64) {
	return day.Localize(0, 0, 0, zone).Unix(), day.Add(1).Localize(0, 0, 0, zone).Unix()
}
