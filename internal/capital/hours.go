package capital

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Hours are when a market is open, week after week, on the clocks of a place.
type Hours struct {
	zone *time.Location
	open [7][]stretch // from Sunday, as time.Weekday counts, each day's in order
}

// stretch is a part of a day, in seconds of it: from one to the other, which is not in it.
type stretch struct{ from, until int }

const wholeDay = 24 * 60 * 60

// ReadHours reads the opening hours of an instrument's description:
//
//	{"mon": ["00:00 - 21:59", "23:05 - 00:00"], ..., "sat": [], "zone": "UTC"}
//
// As Capital.com's own platform shows them, the last minute named is open (21:59 is until 22:00), and an end at 00:00 is
// the midnight that ends the day. There are none, nil, when they are missing or in another form. The error is that of a
// zone which is no text.
func ReadHours(said *pyjson.Object) (*Hours, error) {
	if said == nil {
		return nil, nil
	}
	name := said.Get("zone")
	if !pyjson.Truthy(name) {
		name = "UTC"
	}
	text, is := name.(string)
	if !is {
		return nil, errors.New("'" + pyjson.TypeName(name) + "' object has no attribute 'upper'")
	}
	zone, err := pytime.Zone(text)
	if err != nil {
		return nil, nil //nolint:nilerr // one that is not known is another form
	}
	hours := &Hours{zone: zone}
	for day := range hours.open {
		if hours.open[day], is = readDay(said.Get(weekdays[day])); !is {
			return nil, nil
		}
	}
	return hours, nil
}

// weekdays are the names Capital.com gives them, in time.Weekday's order.
var weekdays = [7]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func readDay(said any) (open []stretch, is bool) {
	parts, is := said.([]any)
	if !is {
		return nil, !pyjson.Truthy(said)
	}
	for _, part := range parts {
		text, _ := part.(string)
		if pytext.Strip(text) == "" {
			continue
		}
		first, last, _ := strings.Cut(text, "-")
		from, begins := timeOfDay(first)
		until, ends := timeOfDay(last)
		if until += 60; until == 60 {
			until = wholeDay
		}
		if !begins || !ends || until <= from {
			return nil, false
		}
		open = append(open, stretch{from, until})
	}
	slices.SortFunc(open, func(a, b stretch) int { return cmp.Or(a.from-b.from, a.until-b.until) })
	return open, true
}

// timeOfDay reads 23:05, in seconds of the day.
func timeOfDay(text string) (seconds int, is bool) {
	hour, minute, _ := strings.Cut(text, ":")
	h, err := strconv.Atoi(pytext.Strip(hour))
	if err != nil || h < 0 || h > 23 {
		return 0, false
	}
	m, err := strconv.Atoi(pytext.Strip(minute))
	return h*3600 + m*60, err == nil && m >= 0 && m <= 59
}

// Open says whether the market is open at a moment.
func (h *Hours) Open(at time.Time) bool {
	at = at.In(h.zone)
	seconds := at.Hour()*3600 + at.Minute()*60 + at.Second()
	return slices.ContainsFunc(h.open[at.Weekday()], func(s stretch) bool { return s.from <= seconds && seconds < s.until })
}

// Next is the next moment the market opens, the one given if it opens then. There is none when it never does.
func (h *Hours) Next(after time.Time) (opens time.Time, is bool) {
	today := pytime.DateOf(after.In(h.zone))
	for ahead := range 8 {
		day := today.Add(ahead)
		eve := h.open[day.Add(-1).Weekday()]
		for _, s := range h.open[day.Weekday()] {
			// What goes on from the day before does not open.
			if s.from == 0 && slices.ContainsFunc(eve, func(before stretch) bool { return before.until == wholeDay }) {
				continue
			}
			if opens = day.Localize(s.from/3600, s.from%3600/60, 0, h.zone); !opens.Before(after) {
				return opens.UTC(), true
			}
		}
	}
	return time.Time{}, false
}
