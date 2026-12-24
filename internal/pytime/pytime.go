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
	"fmt"
	"math"
	"strings"
	"time"
)

// Zulu is the layout of strftime("%Y-%m-%dT%H:%M:%SZ"), the way WATA writes most moments, which are in UTC.
const Zulu = "2006-01-02T15:04:05Z"

// Now is datetime.now(timezone.utc): this moment, to the microsecond.
func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// ISO is moment.isoformat() of a datetime that has a zone: 2026-10-19T14:30:05.120000+02:00, the microseconds left out
// when there are none.
func ISO(t time.Time) string { return ISONaive(t) + offset(t) }

// offset is how far from UTC the clocks of a moment are, as Python writes it: its seconds only when it has some, as
// before the zones of 1911, or as a caller may send.
func offset(t time.Time) string {
	_, seconds := t.Zone()
	if seconds%60 == 0 {
		return t.Format("-07:00")
	}
	sign := "+"
	if seconds < 0 {
		sign, seconds = "-", -seconds
	}
	return fmt.Sprintf("%s%02d:%02d:%02d", sign, seconds/3600, seconds/60%60, seconds%60)
}

// ISOSeconds is moment.isoformat(timespec="seconds") of a datetime that has a zone.
func ISOSeconds(t time.Time) string { return t.Format("2006-01-02T15:04:05") + offset(t) }

// ISONaive is moment.isoformat() of a datetime without a zone: what its clock shows, and no offset.
func ISONaive(t time.Time) string {
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05")
	}
	return t.Format("2006-01-02T15:04:05.000000")
}

// Text is str(moment) of a datetime that has a zone: its isoformat() with a space in the middle.
func Text(t time.Time) string { return strings.Replace(ISO(t), "T", " ", 1) }

// FromTimestamp is datetime.fromtimestamp(seconds, zone): the nearest microsecond, a tie going to the even one.
func FromTimestamp(seconds float64, zone *time.Location) time.Time {
	whole, fraction := math.Modf(seconds)
	return time.UnixMicro(int64(whole)*1_000_000 + int64(math.RoundToEven(fraction*1e6))).In(zone)
}

// Modified is datetime.fromtimestamp(os.path.getmtime(path), timezone.utc) of a file whose time Go read: the seconds as
// Python holds them in a float, then the nearest microsecond. Cutting the nanoseconds off is a microsecond short of it
// half the time.
func Modified(written time.Time) time.Time {
	return FromTimestamp(float64(written.Unix())+float64(written.Nanosecond())*1e-9, time.UTC)
}

// Timestamp is moment.timestamp(): the seconds since 1970, with the microseconds. Exact until the year 2255.
func Timestamp(t time.Time) float64 { return float64(t.UnixMicro()) / 1e6 }

// Seconds is (a - b).total_seconds() of two moments, or a timedelta's: a whole number of microseconds, in seconds.
func Seconds(d time.Duration) float64 { return float64(d.Microseconds()) / 1e6 }
