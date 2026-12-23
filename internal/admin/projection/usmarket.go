package projection

import (
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pytime"
)

// The days the US market will close, or close early, by NYSE's own rules, for the years its calendar does not hold yet.
// The calendar is what the trader reads, from NYSE's announcements; these rules only stand in for a year it does not
// have, and what they give is said to be estimated. A test holds them to every row of the calendar.

// An early close is at one in the afternoon in New York, every one NYSE announced so far.
const earlyCloseTime = "13:00"

// marketDay is a day the US market is closed or closes early.
type marketDay struct {
	early bool
	name  string
	clock string // the hour of an early close, in New York
}

// easter is Easter Sunday of a year (the anonymous Gregorian algorithm).
func easter(year int) pytime.Date {
	a, b, c := year%19, year/100, year%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	el := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*el) / 451
	return pytime.NewDate(year, time.Month((h+el-7*m+114)/31), (h+el-7*m+114)%31+1)
}

// weekday counts from Monday, 0.
func weekday(day pytime.Date) int { return (int(day.Weekday()) + 6) % 7 }

// nthWeekday is the nth weekday (0 Monday) of a month, -1 for its last.
func nthWeekday(year int, month time.Month, of, n int) pytime.Date {
	if n > 0 {
		first := pytime.NewDate(year, month, 1)
		return first.Add((of-weekday(first)+7)%7 + 7*(n-1))
	}
	last := pytime.NewDate(year, month+1, 1).Add(-1)
	return last.Add(-((weekday(last) - of + 7) % 7))
}

// observed keeps a holiday on a Saturday the Friday before, one on a Sunday the Monday after.
func observed(day pytime.Date) pytime.Date {
	switch weekday(day) {
	case 5:
		return day.Add(-1)
	case 6:
		return day.Add(1)
	}
	return day
}

// nyseDays are NYSE's closed days and early closes of a year, by its rules (Rule 7.2 of its trading rules).
func nyseDays(year int) map[pytime.Date]marketDay {
	days := map[pytime.Date]marketDay{}
	closed := func(day pytime.Date, name string, moved bool) {
		kept := day
		if moved {
			kept = observed(day)
		}
		if kept != day {
			name += " (observed)"
		}
		days[kept] = marketDay{name: name}
	}

	newYear := pytime.NewDate(year, time.January, 1)
	// A New Year's Day on a Saturday is not kept on the Friday before: that Friday closes the year before's books.
	if weekday(newYear) != 5 {
		closed(newYear, "New Year's Day", true)
	}
	closed(nthWeekday(year, time.January, 0, 3), "Martin Luther King, Jr. Day", false)
	closed(nthWeekday(year, time.February, 0, 3), "Washington's Birthday", false)
	closed(easter(year).Add(-2), "Good Friday", false)
	closed(nthWeekday(year, time.May, 0, -1), "Memorial Day", false)
	if year >= 2022 { // a market holiday since 2022
		closed(pytime.NewDate(year, time.June, 19), "Juneteenth National Independence Day", true)
	}
	closed(pytime.NewDate(year, time.July, 4), "Independence Day", true)
	closed(nthWeekday(year, time.September, 0, 1), "Labor Day", false)
	thanksgiving := nthWeekday(year, time.November, 3, 4)
	closed(thanksgiving, "Thanksgiving Day", false)
	closed(pytime.NewDate(year, time.December, 25), "Christmas Day", true)

	early := func(day pytime.Date, name string) {
		if _, taken := days[day]; weekday(day) < 5 && !taken {
			days[day] = marketDay{early: true, name: name, clock: earlyCloseTime}
		}
	}
	early(thanksgiving.Add(1), "The day after Thanksgiving")
	// The day before Independence Day and Christmas Eve close early when they fall Monday to Thursday: on a Friday the
	// holiday itself falls on a Saturday and is kept that Friday.
	if day := pytime.NewDate(year, time.July, 3); weekday(day) <= 3 {
		early(day, "The day before Independence Day")
	}
	if day := pytime.NewDate(year, time.December, 24); weekday(day) <= 3 {
		early(day, "Christmas Eve")
	}
	return days
}

// usMarket says what the US market does on a day: the calendar's day when it holds that year, else the rules'.
type usMarket struct {
	known map[int]map[pytime.Date]marketDay // the calendar's years
	rules map[int]map[pytime.Date]marketDay
}

func newUSMarket(calendar *market.DaysCalendar) *usMarket {
	u := &usMarket{map[int]map[pytime.Date]marketDay{}, map[int]map[pytime.Date]marketDay{}}
	if calendar == nil {
		return u
	}
	for _, day := range calendar.All() {
		year, _, _ := day.Day.Parts()
		if u.known[year] == nil {
			u.known[year] = map[pytime.Date]marketDay{}
		}
		u.known[year][day.Day] = marketDay{early: day.Close != 0, name: day.Name, clock: day.NewYork}
	}
	return u
}

// on gives the day when it is not an ordinary one, and whether what is said of it was estimated (the rules').
func (u *usMarket) on(day pytime.Date) (found marketDay, special, estimated bool) {
	year, _, _ := day.Parts()
	days, known := u.known[year]
	if !known {
		if days = u.rules[year]; days == nil {
			days = nyseDays(year)
			u.rules[year] = days
		}
		estimated = true
	}
	found, special = days[day]
	return found, special, estimated
}
