package pytime

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pytext"
)

// Python's date.fromisoformat and datetime.fromisoformat, which read most of ISO 8601, followed line by line in CPython
// 3.14's _datetimemodule.c. Its oddities are kept (12:00+05:90 is an offset of 6:30, 1200004 is noon and four tenths):
// what a caller of the admin may send is taken, or refused, as it was.

func notISO(text string) error { return errors.New("Invalid isoformat string: " + pytext.Repr(text)) }

// iso is a text read as C reads one: a zero follows its end.
type iso string

func (s iso) at(i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

func (s iso) digit(i int) bool { return s.at(i) >= '0' && s.at(i) <= '9' }

// digits reads count of them from i on, and says where they end.
func (s iso) digits(i, count int) (value, end int, ok bool) {
	for ; count > 0; count-- {
		if !s.digit(i) {
			return 0, i, false
		}
		value = value*10 + int(s[i]-'0')
		i++
	}
	return value, i, true
}

// date reads 2026-10-19, 20261019, 2026-W43-1, 2026W431, 2026-W43 or 2026W43, which must end at end. Whether there is
// such a day is not asked.
func (s iso) date(end int) (year, month, day int, ok bool) {
	year, i, ok := s.digits(0, 4)
	if !ok {
		return 0, 0, 0, false
	}
	separated := s.at(i) == '-'
	if separated {
		i++
	}
	if s.at(i) == 'W' {
		return s.week(year, i+1, end, separated)
	}
	if month, i, ok = s.digits(i, 2); !ok {
		return 0, 0, 0, false
	}
	if separated {
		if s.at(i) != '-' {
			return 0, 0, 0, false
		}
		i++
	}
	day, i, ok = s.digits(i, 2)
	return year, month, day, ok && i == end
}

func (s iso) week(year, i, end int, separated bool) (int, int, int, bool) {
	week, i, ok := s.digits(i, 2)
	if !ok {
		return 0, 0, 0, false
	}
	weekday := 1
	if i < end {
		if separated {
			if s.at(i) != '-' {
				return 0, 0, 0, false
			}
			i++
		}
		if weekday, i, ok = s.digits(i, 1); !ok {
			return 0, 0, 0, false
		}
	}
	if i != end || year < 1 || week < 1 || weekday < 1 || weekday > 7 {
		return 0, 0, 0, false
	}
	// 28 December is always in the last week of its year, and 4 January in the first.
	if _, last := NewDate(year, time.December, 28).ISOWeek(); week > last {
		return 0, 0, 0, false
	}
	fourth := NewDate(year, time.January, 4)
	monday := fourth.Add(-(int(fourth.Weekday()) + 6) % 7)
	y, m, d := monday.Add(7*(week-1) + weekday - 1).Parts()
	return y, int(m), d, true
}

// separator is where the date of a date and time ends, -1 when it cannot be told.
func (s iso) separator() int {
	switch {
	case len(s) == 7:
		return 7
	case s[4] == '-' && s[5] != 'W':
		return 10
	case s[4] == '-':
		switch {
		case s.at(8) != '-':
			return 8
		case len(s) == 9:
			return -1
		case s.digit(10): // 2026-W43-12: a time after a hyphen, rather than one after the figure 1
			return 8
		}
		return 10
	case s[4] == 'W':
		i := 7
		for s.digit(i) {
			i++
		}
		if i < 9 {
			return i
		}
		return 7 + i%2 // the figures of a time go by two: an odd one is the day of the week
	}
	return 8
}

type clock struct{ hour, minute, second, microsecond int }

// clock reads hours, minutes, seconds and what follows them from i to end, with or without their colons. all says whether
// the text ends there.
func (s iso) clock(i, end int) (c clock, all, ok bool) {
	colons := true
reading:
	for part, value := range [3]*int{&c.hour, &c.minute, &c.second} {
		if *value, i, ok = s.digits(i, 2); !ok {
			return c, false, false
		}
		mark := s.at(i)
		i++
		if part == 0 {
			colons = mark == ':'
		}
		switch {
		case mark == '.' || mark == ',':
			if part < 2 || i >= end {
				return c, false, false
			}
			break reading
		case i >= end:
			return c, mark == 0, true
		case !colons:
			i--
		case mark != ':' || part == 2:
			return c, false, false
		}
	}
	count := min(end-i, 6)
	if c.microsecond, i, ok = s.digits(i, count); !ok {
		return c, false, false
	}
	for range 6 - count {
		c.microsecond *= 10
	}
	for s.digit(i) {
		i++
	}
	return c, s.at(i) == 0, true
}

// time reads what follows a date and its separator, from i on: a clock, and how far from UTC it is when it says so.
func (s iso) time(i int) (c clock, offset time.Duration, aware, ok bool) {
	zone := i
	for zone < len(s) && !strings.ContainsRune("Z+-", rune(s[zone])) {
		zone++
	}
	c, all, ok := s.clock(i, zone)
	switch {
	case !ok:
		return c, 0, false, false
	case zone == len(s):
		return c, 0, false, all
	case s[zone] == 'Z':
		return c, 0, true, s.at(zone+1) == 0
	}
	away, all, ok := s.clock(zone+1, len(s))
	offset = time.Duration(away.hour)*time.Hour + time.Duration(away.minute)*time.Minute +
		time.Duration(away.second)*time.Second + time.Duration(away.microsecond)*time.Microsecond
	if s[zone] == '-' {
		offset = -offset
	}
	return c, offset, true, ok && all
}

// Parse is datetime.fromisoformat(text). aware says whether the text gave an offset from UTC: without one, Python's
// datetime has no zone, and this moment is the one a clock in UTC would show. Go's offsets are of whole seconds: the
// millionths Python would keep in one are left out.
func Parse(text string) (t time.Time, aware bool, err error) {
	s := iso(text)
	if len(s) < 7 {
		return time.Time{}, false, notISO(text)
	}
	end := s.separator()
	if end < 0 {
		return time.Time{}, false, notISO(text)
	}
	year, month, day, ok := s.date(end)
	if !ok {
		return time.Time{}, false, notISO(text)
	}
	var c clock
	var offset time.Duration
	if len(s) > end {
		_, size := utf8.DecodeRuneInString(text[end:]) // any character separates them
		if c, offset, aware, ok = s.time(end + size); !ok {
			return time.Time{}, false, notISO(text)
		}
	}
	if offset <= -24*time.Hour || offset >= 24*time.Hour {
		return time.Time{}, false, fmt.Errorf("offset must be a timedelta strictly between -timedelta(hours=24) and timedelta(hours=24), not %s", timedelta(offset))
	}
	if c.hour == 24 && month >= 1 && month <= 12 && day >= 1 && day <= daysIn(year, month) {
		if c != (clock{hour: 24}) {
			return time.Time{}, false, errors.New("minute, second, and microsecond must be 0 when hour is 24")
		}
		next, following, first := NewDate(year, time.Month(month), day+1).Parts()
		year, month, day, c.hour = next, int(following), first, 0
	}
	zone := time.UTC
	if seconds := int(offset / time.Second); seconds != 0 {
		zone = time.FixedZone("", seconds)
	}
	t, err = moment(year, month, day, c, zone)
	return t, aware, err
}

// timedelta is Python's repr() of one.
func timedelta(d time.Duration) string {
	const day = 24 * time.Hour
	days := d / day
	if d%day < 0 {
		days--
	}
	d -= days * day
	var parts []string
	for _, part := range []struct {
		name  string
		value int64
	}{{"days", int64(days)}, {"seconds", int64(d / time.Second)}, {"microseconds", int64(d % time.Second / time.Microsecond)}} {
		if part.value != 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", part.name, part.value))
		}
	}
	if parts == nil {
		parts = []string{"0"}
	}
	return "datetime.timedelta(" + strings.Join(parts, ", ") + ")"
}

// moment is datetime(...), which refuses a day that does not exist, then an hour that does not.
func moment(year, month, day int, c clock, zone *time.Location) (time.Time, error) {
	date, err := checkedDate(year, month, day)
	if err != nil {
		return time.Time{}, err
	}
	switch {
	case c.hour > 23:
		return time.Time{}, fmt.Errorf("hour must be in 0..23, not %d", c.hour)
	case c.minute > 59:
		return time.Time{}, fmt.Errorf("minute must be in 0..59, not %d", c.minute)
	case c.second > 59:
		return time.Time{}, fmt.Errorf("second must be in 0..59, not %d", c.second)
	}
	y, m, d := date.Parts()
	return time.Date(y, m, d, c.hour, c.minute, c.second, c.microsecond*1000, zone), nil
}
