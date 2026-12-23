package recorded

import (
	"slices"

	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

// Day is a day of an index's turbos.
type Day struct {
	Date       pytime.Date
	Start, End int64
	Indice     string
	// The turbos recorded, in the trader's order: the nearest to their knock-out level first.
	Long, Short []*Series
	Asset       *Asset // the asset the run's chart is of, when it could be read
	Index       *Index // the index the monitor follows between the turbos' quotes, when the run has one

	listened []bool // by ten seconds from Start
	shares   map[[2]int64]float64
}

// NewDay is a day of these turbos. listened are the moments the recorder says it was listening from, nil when it says
// nothing of that day: any moment a turbo had a bar was then listened to.
func NewDay(date pytime.Date, start, end int64, indice string, turbos []*Series, listened []int64) *Day {
	day := &Day{Date: date, Start: start, End: end, Indice: indice}
	for _, one := range turbos {
		if one.Turbo.Direction == turbo.Short {
			day.Short = append(day.Short, one)
		} else {
			day.Long = append(day.Long, one)
		}
	}
	for _, direction := range turbo.Directions {
		slices.SortStableFunc(day.Of(direction), func(a, b *Series) int {
			return turbo.ByLevel(direction, a.Turbo.Level, b.Turbo.Level)
		})
	}
	day.listened = make([]bool, max(0, (end-start+Step-1)/Step))
	mark := func(moment int64) {
		if moment >= start && moment < end && (moment-start)%Step == 0 {
			day.listened[(moment-start)/Step] = true
		}
	}
	for _, moment := range listened {
		mark(moment)
	}
	if listened == nil {
		for one := range day.Turbos {
			for i := range one.Bars {
				mark(one.Bars[i].At)
			}
		}
	}
	return day
}

// Of are the turbos of a direction.
func (d *Day) Of(direction turbo.Direction) []*Series {
	if direction == turbo.Short {
		return d.Short
	}
	return d.Long
}

// Turbos goes through all of them, the long ones first.
func (d *Day) Turbos(yield func(*Series) bool) {
	for _, direction := range turbo.Directions {
		for _, one := range d.Of(direction) {
			if !yield(one) {
				return
			}
		}
	}
}

// Empty says whether no turbo was recorded.
func (d *Day) Empty() bool { return len(d.Long)+len(d.Short) == 0 }

// Listened says whether the recorder was listening at a boundary.
func (d *Day) Listened(boundary int64) bool {
	return boundary >= d.Start && boundary < d.End && (boundary-d.Start)%Step == 0 && d.listened[(boundary-d.Start)/Step]
}

// ListenedBetween says whether it was at any boundary from one until another.
func (d *Day) ListenedBetween(from, until int64) bool {
	for boundary := from; boundary < until; boundary += Step {
		if d.Listened(boundary) {
			return true
		}
	}
	return false
}

// ListenedShare is the share of the boundaries from one until another the recorder was listening at; false when there
// is none.
func (d *Day) ListenedShare(from, until int64) (float64, bool) {
	if from >= until {
		return 0, false
	}
	asked := [2]int64{from, until}
	if share, known := d.shares[asked]; known {
		return share, true
	}
	heard, all := 0, 0
	for boundary := from; boundary < until; boundary += Step {
		all++
		if d.Listened(boundary) {
			heard++
		}
	}
	if d.shares == nil {
		d.shares = map[[2]int64]float64{}
	}
	d.shares[asked] = pynum.Round(float64(heard)/float64(all), 3)
	return d.shares[asked], true
}

// Minutes is how long the recorder listened.
func (d *Day) Minutes() int {
	count := 0
	for _, heard := range d.listened {
		if heard {
			count++
		}
	}
	return count * Step / 60
}

// Span goes from the first bar of any turbo to the end of the last; false when there is none.
func (d *Day) Span() (first, last int64, found bool) {
	for one := range d.Turbos {
		if len(one.Bars) == 0 {
			continue
		}
		begins, ends := one.Bars[0].At, one.Bars[len(one.Bars)-1].At+Step
		if !found {
			first, last, found = begins, ends, true
			continue
		}
		first, last = min(first, begins), max(last, ends)
	}
	return first, last, found
}
