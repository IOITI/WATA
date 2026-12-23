package pytime

import (
	"fmt"
	"time"
)

// Date is a day of the calendar, without an hour or a place, as Python's datetime.date. Dates compare with == and may
// be the keys of a map. The zero value is 1 January 1970.
type Date struct{ number int32 } // days since 1 January 1970

const secondsADay = 24 * 60 * 60

// NewDate is the day of a year, a month and a day of the month that exist: 30 February is 2 March, as time.Date has it.
func NewDate(year int, month time.Month, day int) Date {
	return DateOf(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

// DateOf is the day of a moment, in the moment's own zone.
func DateOf(t time.Time) Date {
	_, offset := t.Zone()
	seconds := t.Unix() + int64(offset)
	days := seconds / secondsADay
	if seconds%secondsADay < 0 {
		days--
	}
	return Date{int32(days)}
}

// midnight is the start of the day in UTC.
func (d Date) midnight() time.Time { return time.Unix(int64(d.number)*secondsADay, 0).UTC() }

// Parts are its year, its month and its day of the month.
func (d Date) Parts() (year int, month time.Month, day int) { return d.midnight().Date() }

// String is its isoformat(), 2026-10-19, which is Python's str() of it too.
func (d Date) String() string { return d.midnight().Format(time.DateOnly) }

// Format writes it by a layout of the time package.
func (d Date) Format(layout string) string { return d.midnight().Format(layout) }

// Weekday is its day of the week. Python counts them from Monday, 0, and Go from Sunday.
func (d Date) Weekday() time.Weekday { return d.midnight().Weekday() }

// Weekend says whether it is a Saturday or a Sunday.
func (d Date) Weekend() bool { return d.Weekday() == time.Saturday || d.Weekday() == time.Sunday }

// ISOWeek is its week, and the year that week belongs to: the first two of Python's isocalendar().
func (d Date) ISOWeek() (year, week int) { return d.midnight().ISOWeek() }

// Add is the day so many days later, or earlier.
func (d Date) Add(days int) Date { return Date{d.number + int32(days)} }

// Sub is how many days after other it is.
func (d Date) Sub(other Date) int { return int(d.number - other.number) }

// Before says whether it is an earlier day than other.
func (d Date) Before(other Date) bool { return d.number < other.number }

// After says whether it is a later day than other.
func (d Date) After(other Date) bool { return d.number > other.number }

// Compare is -1, 0 or 1: earlier than other, the same day, later. For slices.SortFunc.
func (d Date) Compare(other Date) int {
	switch {
	case d.number < other.number:
		return -1
	case d.number > other.number:
		return 1
	}
	return 0
}

// At is the moment the clocks of a zone say hour and minute on that day. Where the clocks change that day, an hour that
// comes twice is the first one, and one that never comes is counted from the hour before it: Python's
// datetime(..., tzinfo=ZoneInfo(zone)).
func (d Date) At(hour, minute, second int, zone *time.Location) time.Time {
	return d.at(hour, minute, second, zone, false)
}

// Localize is At for the code that asked pytz, zone.localize(datetime(...)): of an hour that comes twice, the second
// one, once the clocks are back on standard time.
func (d Date) Localize(hour, minute, second int, zone *time.Location) time.Time {
	return d.at(hour, minute, second, zone, true)
}

func (d Date) at(hour, minute, second int, zone *time.Location, standard bool) time.Time {
	read := int64(d.number)*secondsADay + int64(hour)*3600 + int64(minute)*60 + int64(second)
	offset := func(moment int64) int64 {
		_, seconds := time.Unix(moment, 0).In(zone).Zone()
		return int64(seconds)
	}
	before, after := offset(read-secondsADay), offset(read+secondsADay)
	is := func(shift int64) bool { return offset(read-shift) == shift }
	shift := before
	switch {
	case before == after:
	case is(before) && is(after):
		if standard {
			shift = min(before, after)
		}
	case is(after):
		shift = after
	}
	return time.Unix(read-shift, 0).In(zone)
}

// ParseDate is date.fromisoformat(text).
func ParseDate(text string) (Date, error) {
	if len(text) != 7 && len(text) != 8 && len(text) != 10 {
		return Date{}, notISO(text)
	}
	year, month, day, ok := iso(text).date(len(text))
	if !ok {
		return Date{}, notISO(text)
	}
	return checkedDate(year, month, day)
}

// daysIn is how many days a month has.
func daysIn(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// checkedDate is the day, or Python's refusal of one that does not exist.
func checkedDate(year, month, day int) (Date, error) {
	if year < 1 || year > 9999 {
		return Date{}, fmt.Errorf("year must be in 1..9999, not %d", year)
	}
	if month < 1 || month > 12 {
		return Date{}, fmt.Errorf("month must be in 1..12, not %d", month)
	}
	if last := daysIn(year, month); day < 1 || day > last {
		return Date{}, fmt.Errorf("day %d must be in range 1..%d for month %d in year %d", day, last, month, year)
	}
	return NewDate(year, time.Month(month), day), nil
}
