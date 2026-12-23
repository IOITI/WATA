// Package pytime reads and writes days and moments as Python's datetime does.
//
// WATA's files, rows and messages are full of them, and their text is what other code compares: a moment is written
// with its microseconds only when it has some, with +00:00 or with Z depending on who writes it, and never with Go's
// nanoseconds.
//
// Two habits of Python are worth remembering when code is ported. A datetime with a zone moves on that zone's clocks
// (adding an hour across a change of the clocks gives an hour later on the wall, which may be two), and so does the
// difference of two datetimes of one ZoneInfo. And a moment is a whole number of microseconds.
package pytime

import (
	"math"
	"time"
)

// Zulu is the layout of strftime("%Y-%m-%dT%H:%M:%SZ"), the way WATA writes most moments, which are in UTC.
const Zulu = "2006-01-02T15:04:05Z"

// Now is datetime.now(timezone.utc): this moment, to the microsecond.
func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// ISO is moment.isoformat() of a datetime that has a zone: 2026-10-19T14:30:05.120000+02:00, the microseconds left out
// when there are none.
func ISO(t time.Time) string {
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05-07:00")
	}
	return t.Format("2006-01-02T15:04:05.000000-07:00")
}

// ISOSeconds is moment.isoformat(timespec="seconds") of a datetime that has a zone.
func ISOSeconds(t time.Time) string { return t.Format("2006-01-02T15:04:05-07:00") }

// ISONaive is moment.isoformat() of a datetime without a zone: what its clock shows, and no offset.
func ISONaive(t time.Time) string {
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05")
	}
	return t.Format("2006-01-02T15:04:05.000000")
}

// Text is str(moment) of a datetime that has a zone: its isoformat() with a space in the middle.
func Text(t time.Time) string {
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02 15:04:05-07:00")
	}
	return t.Format("2006-01-02 15:04:05.000000-07:00")
}

// FromTimestamp is datetime.fromtimestamp(seconds, zone): the nearest microsecond, a tie going to the even one.
func FromTimestamp(seconds float64, zone *time.Location) time.Time {
	whole, fraction := math.Modf(seconds)
	return time.UnixMicro(int64(whole)*1_000_000 + int64(math.RoundToEven(fraction*1e6))).In(zone)
}

// Timestamp is moment.timestamp(): the seconds since 1970, with the microseconds. Exact until the year 2255.
func Timestamp(t time.Time) float64 { return float64(t.UnixMicro()) / 1e6 }

// Seconds is (a - b).total_seconds() of two moments, or a timedelta's: a whole number of microseconds, in seconds.
func Seconds(d time.Duration) float64 { return float64(d.Microseconds()) / 1e6 }
