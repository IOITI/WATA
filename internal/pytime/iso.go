package pytime

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pytext"
)

// Python's datetime.fromisoformat, which reads most of ISO 8601, followed as CPython's _datetimemodule.c does it: what a
// caller of the admin may send has never been refused for its form alone.

func notISO(text string) error { return errors.New("Invalid isoformat string: " + pytext.Repr(text)) }

func digit(text string, at int) bool { return at < len(text) && text[at] >= '0' && text[at] <= '9' }

// digits reads count of them at the start of text.
func digits(text string, count int) (value int, rest string, ok bool) {
	for i := range count {
		if !digit(text, i) {
			return 0, text, false
		}
		value = value*10 + int(text[i]-'0')
	}
	return value, text[count:], true
}

// isoDate reads 2026-10-19, 20261019, 2026-W43-1, 2026W431, 2026-W43 or 2026W43.
func isoDate(text string) (year, month, day int, ok bool) {
	year, rest, ok := digits(text, 4)
	if !ok {
		return 0, 0, 0, false
	}
	separated := strings.HasPrefix(rest, "-")
	if separated {
		rest = rest[1:]
	}
	if strings.HasPrefix(rest, "W") {
		return isoWeek(year, rest[1:], separated)
	}
	if month, rest, ok = digits(rest, 2); !ok {
		return 0, 0, 0, false
	}
	if separated {
		if !strings.HasPrefix(rest, "-") {
			return 0, 0, 0, false
		}
		rest = rest[1:]
	}
	day, _, ok = digits(rest, 2)
	return year, month, day, ok
}

func isoWeek(year int, text string, separated bool) (int, int, int, bool) {
	week, rest, ok := digits(text, 2)
	if !ok {
		return 0, 0, 0, false
	}
	weekday := 1
	if rest != "" {
		if separated {
			if rest[0] != '-' {
				return 0, 0, 0, false
			}
			rest = rest[1:]
		}
		if weekday, _, ok = digits(rest, 1); !ok {
			return 0, 0, 0, false
		}
	}
	if year < 1 || week < 1 || weekday < 1 || weekday > 7 {
		return 0, 0, 0, false
	}
	// The first week of a year is the one its 4 January is in.
	fourth := NewDate(year, time.January, 4)
	monday := fourth.Add(-(int(fourth.Weekday()) + 6) % 7)
	if of, last := NewDate(year, time.December, 28).ISOWeek(); of != year || week > last {
		return 0, 0, 0, false
	}
	y, m, d := monday.Add(7*(week-1) + weekday - 1).Parts()
	return y, int(m), d, true
}

// separator is where the date of a date and time ends.
func separator(text string) int {
	switch {
	case len(text) == 7:
		return 7
	case text[4] == '-':
		if text[5] != 'W' {
			return 10
		}
		if len(text) > 8 && text[8] == '-' {
			if len(text) == 9 {
				return -1
			}
			if len(text) > 10 && digit(text, 10) {
				return 8
			}
			return 10
		}
		return 8
	case text[4] == 'W':
		at := 7
		for digit(text, at) {
			at++
		}
		if at < 9 {
			return at
		}
		if at%2 == 0 {
			return 7
		}
		return 8
	}
	return 8
}

// clock reads hours, minutes, seconds and what follows them, with or without their colons. all says whether the whole
// text was read.
func clock(text string) (hour, minute, second, microsecond int, all, ok bool) {
	parts := [3]*int{&hour, &minute, &second}
	rest := text
	colons := true
	for i, part := range parts {
		if *part, rest, ok = digits(rest, 2); !ok {
			return 0, 0, 0, 0, false, false
		}
		if rest == "" {
			return hour, minute, second, 0, true, true
		}
		c := rest[0]
		if i == 0 {
			colons = c == ':'
		}
		if len(rest) == 1 {
			return hour, minute, second, 0, false, true
		}
		switch {
		case colons && c == ':':
			if i == 2 {
				return 0, 0, 0, 0, false, false
			}
			rest = rest[1:]
		case c == '.' || c == ',':
			if i < 2 {
				return 0, 0, 0, 0, false, false
			}
			rest = rest[1:]
		case colons:
			return 0, 0, 0, 0, false, false
		}
	}
	count := min(len(rest), 6)
	if microsecond, rest, ok = digits(rest, count); !ok {
		return 0, 0, 0, 0, false, false
	}
	for range 6 - count {
		microsecond *= 10
	}
	for digit(rest, 0) {
		rest = rest[1:]
	}
	return hour, minute, second, microsecond, rest == "", true
}

// Parse is datetime.fromisoformat(text). aware says whether the text gave an offset from UTC: without one, Python's
// datetime has no zone, and this moment is the one a clock in UTC would show.
func Parse(text string) (t time.Time, aware bool, err error) {
	if len(text) < 7 {
		return time.Time{}, false, notISO(text)
	}
	end := separator(text)
	if end < 0 || end > len(text) {
		return time.Time{}, false, notISO(text)
	}
	year, month, day, ok := isoDate(text[:end])
	if !ok {
		return time.Time{}, false, notISO(text)
	}
	var hour, minute, second, microsecond, offset int
	if rest := text[end:]; rest != "" {
		_, size := utf8.DecodeRuneInString(rest)
		rest = rest[size:]
		local, zone := rest, ""
		if at := strings.IndexAny(rest, "+-Z"); at >= 0 {
			local, zone = rest[:at], rest[at:]
		}
		var all bool
		if hour, minute, second, microsecond, all, ok = clock(local); !ok || !all && zone == "" {
			return time.Time{}, false, notISO(text)
		}
		if zone != "" {
			aware = true
			if offset, ok = isoOffset(zone); !ok {
				return time.Time{}, false, notISO(text)
			}
		}
	}
	return moment(year, month, day, hour, minute, second, microsecond, offset, aware)
}

func isoOffset(text string) (seconds int, ok bool) {
	if text[0] == 'Z' {
		return 0, text == "Z"
	}
	hour, minute, second, _, all, ok := clock(text[1:])
	if !ok || !all || hour > 23 || minute > 59 || second > 59 {
		return 0, false
	}
	seconds = hour*3600 + minute*60 + second
	if text[0] == '-' {
		seconds = -seconds
	}
	return seconds, true
}

func moment(year, month, day, hour, minute, second, microsecond, offset int, aware bool) (time.Time, bool, error) {
	date, err := checkedDate(year, month, day)
	if err != nil {
		return time.Time{}, false, err
	}
	if hour == 24 {
		if minute != 0 || second != 0 || microsecond != 0 {
			return time.Time{}, false, errors.New("minute, second, and microsecond must be 0 when hour is 24")
		}
		date, hour = date.Add(1), 0
	}
	switch {
	case hour > 23:
		return time.Time{}, false, fmt.Errorf("hour must be in 0..23, not %d", hour)
	case minute > 59:
		return time.Time{}, false, fmt.Errorf("minute must be in 0..59, not %d", minute)
	case second > 59:
		return time.Time{}, false, fmt.Errorf("second must be in 0..59, not %d", second)
	}
	zone := time.UTC
	if offset != 0 {
		zone = time.FixedZone("", offset)
	}
	y, m, d := date.Parts()
	return time.Date(y, m, d, hour, minute, second, microsecond*1000, zone), aware, nil
}
