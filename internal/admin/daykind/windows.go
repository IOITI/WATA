// Package daykind is what a session of the index was like: its windows of the day measured on minute bars, the type each
// is given against the sessions before it, what could be said of it early on, and the sessions that resembled it most. It
// is read from prices alone: nothing of it knows what was traded.
package daykind

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The US session is read on New York's clocks, whichever side changed its own.
const (
	NewYork = "America/New_York"
	usOpen  = "09:30"
	usClose = "16:00"
)

const minute = 60

// BadSettings is a window or a threshold the operator wrote that cannot be, said as it is to them.
type BadSettings struct{ said string }

func (e *BadSettings) Error() string { return e.said }

func bad(said string, values ...any) error { return &BadSettings{fmt.Sprintf(said, values...)} }

// IsBadSettings says whether an error is a setting that cannot be.
func IsBadSettings(err error) bool {
	_, is := errors.AsType[*BadSettings](err)
	return is
}

// Window is a part of the day that is typed on its own, from one hour to another, each read in its zone.
type Window struct {
	Name, Label, Start, End, Timezone string
	// EndTimezone is the zone its end is read in, "" for that of its start.
	EndTimezone string
}

func (w Window) endZone() string {
	if w.EndTimezone != "" {
		return w.EndTimezone
	}
	return w.Timezone
}

// Object is the window as the settings keep it.
func (w Window) Object() *pyjson.Object {
	var end any
	if w.EndTimezone != "" {
		end = w.EndTimezone
	}
	return pyjson.Obj("name", w.Name, "label", w.Label, "start", w.Start, "end", w.End, "timezone", w.Timezone, "end_timezone", end)
}

// clock reads "HH:MM", 24:00 being the end of the day.
func clock(text string) (hour, minutes int, err error) {
	parts := strings.Split(text, ":")
	var read [2]int
	valid := len(parts) == 2
	for i := 0; valid && i < 2; i++ {
		read[i], valid = wholeText(parts[i])
	}
	if !valid {
		return 0, 0, bad("A time is HH:MM, not %s", pytext.Repr(text))
	}
	hour, minutes = read[0], read[1]
	if minutes < 0 || minutes >= 60 || (hour < 0 || hour >= 24) && (hour != 24 || minutes != 0) {
		return 0, 0, bad("A time is 00:00 to 24:00, not %s", pytext.Repr(text))
	}
	return hour, minutes, nil
}

// wholeText is int(text): spaces around, a sign, and single underscores between digits are taken.
func wholeText(text string) (int, bool) {
	text = pytext.Strip(text)
	digits := strings.TrimLeft(text, "+-")
	if len(text)-len(digits) > 1 || digits == "" || strings.HasPrefix(digits, "_") || strings.HasSuffix(digits, "_") ||
		strings.Contains(digits, "__") {
		return 0, false
	}
	n, err := strconv.Atoi(strings.ReplaceAll(digits, "_", ""))
	if err != nil {
		return 0, false
	}
	if strings.HasPrefix(text, "-") {
		n = -n
	}
	return n, true
}

// zoneOf is ZoneInfo(name), which takes a zone's name in its own capitals only.
func zoneOf(name string) (*time.Location, error) {
	zone, err := pytime.Zone(name)
	if err != nil || zone.String() != name {
		return nil, bad("No timezone named %s", pytext.Repr(name))
	}
	return zone, nil
}

func moment(day pytime.Date, text, zone string) (float64, error) {
	hour, minutes, err := clock(text)
	if err != nil {
		return 0, err
	}
	location, err := zoneOf(zone)
	if err != nil {
		return 0, err
	}
	if hour == 24 {
		day, hour = day.Add(1), 0
	}
	return float64(day.At(hour, minutes, 0, location).Unix()), nil
}

// DefaultWindows are the trading hours, what comes before the US opens, and the US session.
func DefaultWindows(zone string, startHour, endHour int) []Window {
	start, end := fmt.Sprintf("%02d:00", startHour), fmt.Sprintf("%02d:00", min(endHour, 24))
	return []Window{
		{Name: "day", Label: "Trading hours", Start: start, End: end, Timezone: zone},
		{Name: "before_us", Label: "Before the US open", Start: start, End: usOpen, Timezone: zone, EndTimezone: NewYork},
		{Name: "us", Label: "US session", Start: usOpen, End: usClose, Timezone: NewYork},
	}
}

// CheckedWindows are the windows as written, refused when one cannot be.
func CheckedWindows(written any) ([]Window, error) {
	list, is := written.([]any)
	if !is || len(list) < 1 || len(list) > 6 {
		return nil, bad("One to six windows")
	}
	var windows []Window
	names := map[string]bool{}
	text := func(value any) string {
		if !pyjson.Truthy(value) {
			return ""
		}
		return pytext.Str(value)
	}
	for _, one := range list {
		entry, is := one.(*pyjson.Object)
		if !is {
			return nil, bad("A window is an object")
		}
		name, label := text(entry.Get("name")), pytext.Strip(text(entry.Get("label")))
		if !lowerName(name) || pytext.Len(name) > 24 || names[name] {
			return nil, bad("A window's name is lower-case letters, digits and _, each once: %s", pytext.Repr(name))
		}
		if label == "" || pytext.Len(label) > 40 {
			return nil, bad("A window has a label of 40 characters at most")
		}
		names[name] = true
		window := Window{
			Name: name, Label: label, Start: pytext.Str(entry.Get("start")), End: pytext.Str(entry.Get("end")),
			Timezone: pytext.Str(entry.Get("timezone")), EndTimezone: text(entry.Get("end_timezone")),
		}
		if _, err := zoneOf(window.Timezone); err != nil {
			return nil, err
		}
		if window.EndTimezone != "" {
			if _, err := zoneOf(window.EndTimezone); err != nil {
				return nil, err
			}
		}
		winter := pytime.NewDate(2026, time.January, 7)
		start, err := moment(winter, window.Start, window.Timezone)
		if err != nil {
			return nil, err
		}
		end, err := moment(winter, window.End, window.endZone())
		if err != nil {
			return nil, err
		}
		if end-start < leastBars*minute {
			return nil, bad("The window %s ends before it has %d minutes", pytext.Repr(name), leastBars)
		}
		windows = append(windows, window)
	}
	return windows, nil
}

// lowerName is name.replace("_", "").isalnum() and name.islower().
func lowerName(name string) bool {
	rest, lower := 0, false
	for _, r := range name {
		if unicode.IsUpper(r) || unicode.IsTitle(r) {
			return false
		}
		lower = lower || unicode.IsLower(r)
		if r == '_' {
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			return false
		}
		rest++
	}
	return rest > 0 && lower
}

// WindowsDigest names the hours the windows cover: a session kept under another is computed again.
func WindowsDigest(windows []Window) string {
	said := make([]string, len(windows))
	for i, w := range windows {
		said[i] = w.Name + "=" + w.Start + "@" + w.Timezone + ">" + w.End + "@" + w.endZone()
	}
	return strings.Join(said, "|")
}

// Bounds are when a window of a session starts and ends, the end no later than an early close (0 for none); false when
// that leaves it too short to be one. The windows must be ones that were checked, or made by DefaultWindows of the
// configuration's hours.
func (w Window) Bounds(session pytime.Date, earlyClose float64) (start, end float64, is bool, err error) {
	if start, err = moment(session, w.Start, w.Timezone); err != nil {
		return 0, 0, false, err
	}
	if end, err = moment(session, w.End, w.endZone()); err != nil {
		return 0, 0, false, err
	}
	if earlyClose != 0 {
		end = min(end, earlyClose)
	}
	return start, end, end-start >= leastBars*minute, nil
}

func newYorkMoment(session pytime.Date, text string) float64 {
	at, err := moment(session, text, NewYork)
	if err != nil {
		panic("daykind: " + err.Error())
	}
	return at
}

// USClose is when the US session of a day ends, earlyClose when that is not 0.
func USClose(session pytime.Date, earlyClose float64) float64 {
	if earlyClose != 0 {
		return earlyClose
	}
	return newYorkMoment(session, usClose)
}

// USOpen is when the US session of a day opens.
func USOpen(session pytime.Date) float64 { return newYorkMoment(session, usOpen) }

// SessionOf is the day a moment falls on in a zone.
func SessionOf(at float64, zone string) (pytime.Date, error) {
	location, err := zoneOf(zone)
	if err != nil {
		return pytime.Date{}, err
	}
	return pytime.DateOf(pytime.FromTimestamp(at, location)), nil
}

// IsSession says whether the index has a session on a day, holidays aside.
func IsSession(day pytime.Date) bool { return !day.Weekend() }

// UTCISO writes a moment to the second, in UTC.
func UTCISO(at float64) string {
	return pytime.FromTimestamp(at, time.UTC).Format("2006-01-02T15:04:05Z")
}
