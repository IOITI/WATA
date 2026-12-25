package market

import (
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

//go:embed data/macro_calendar.csv
var newsFile string

// Kinds are the releases the calendar knows, the strongest first.
var Kinds = []string{"FOMC", "CPI", "NFP", "PCE", "PPI", "RETAIL", "GDP", "JOLTS"}

// DefaultKinds are what a macro_news rule that names none keeps entries away from, and what a day is known by in the
// backtests' kinds of day: the four the calendar holds since 2024.
var DefaultKinds = []string{"FOMC", "CPI", "NFP", "PCE"}

const (
	maxMinutes          = 120
	maxMinutesAfterFOMC = 180
)

// Release is one of the US macro news that move the Nasdaq 100.
type Release struct {
	Day     pytime.Date
	NewYork string // the hour it comes out, in New York
	Kind    string
	Covers  string
	Moment  float64 // when it comes out
}

// NewsCalendar holds the releases kept, by day.
type NewsCalendar struct {
	Digest string
	byDay  map[pytime.Date][]Release
	// The first and the last day each kind is known to: outside them, a day is not known to have none.
	since, until map[string]pytime.Date
}

// News is the calendar the program was built with.
var News = sync.OnceValue(func() *NewsCalendar {
	calendar, err := ReadNews(newsFile)
	if err != nil {
		panic("market: the calendar of US releases: " + err.Error())
	}
	return calendar
})

// ReadNews reads a calendar of releases.
func ReadNews(content string) (*NewsCalendar, error) {
	rows, err := table(content)
	if err != nil {
		return nil, err
	}
	c := &NewsCalendar{
		Digest: digest(content), byDay: map[pytime.Date][]Release{},
		since: map[string]pytime.Date{}, until: map[string]pytime.Date{},
	}
	for _, row := range rows {
		day, err := pytime.ParseDate(row["date"])
		if err != nil {
			return nil, err
		}
		release := Release{Day: day, NewYork: row["time_new_york"], Kind: row["event"], Covers: row["covers"]}
		if release.Moment, err = inNewYork(day, release.NewYork); err != nil {
			return nil, err
		}
		c.byDay[day] = append(c.byDay[day], release)
		if last, known := c.until[release.Kind]; !known || day.After(last) {
			c.until[release.Kind] = day
		}
		if first, known := c.since[release.Kind]; !known || day.Before(first) {
			c.since[release.Kind] = day
		}
	}
	return c, nil
}

// All are the releases it holds, those of the first day first.
func (c *NewsCalendar) All() []Release {
	all := slices.Concat(slices.Collect(maps.Values(c.byDay))...)
	slices.SortStableFunc(all, func(a, b Release) int { return a.Day.Compare(b.Day) })
	return all
}

// On are the releases of a day.
func (c *NewsCalendar) On(day pytime.Date) []Release { return c.byDay[day] }

// KnownUntil is the last day all of these kinds are known to; false when the calendar holds none of them.
func (c *NewsCalendar) KnownUntil(kinds []string) (pytime.Date, bool) {
	return furthest(c.until, kinds, pytime.Date.Before)
}

// KnownFrom is the first day all of these kinds are known from; false when the calendar holds none of them.
func (c *NewsCalendar) KnownFrom(kinds []string) (pytime.Date, bool) {
	return furthest(c.since, kinds, pytime.Date.After)
}

func furthest(of map[string]pytime.Date, kinds []string, better func(a, b pytime.Date) bool) (found pytime.Date, any bool) {
	for _, kind := range kinds {
		if day, known := of[kind]; known && (!any || better(day, found)) {
			found, any = day, true
		}
	}
	return found, any
}

// Upkeep is what to say of the calendar of these kinds from 30 days before its last known day, "" before.
func (c *NewsCalendar) Upkeep(today pytime.Date, kinds []string) string {
	until, known := c.KnownUntil(kinds)
	if !known {
		return "The calendar of US releases is empty: no window is kept around them"
	}
	left := until.Sub(today)
	if left > warnDays {
		return ""
	}
	// The kinds that end first, when not all of them do.
	var ending []string
	held := 0
	for _, kind := range kinds {
		if last, is := c.until[kind]; is {
			held++
			if last == until {
				ending = append(ending, kind)
			}
		}
	}
	which := ""
	if len(ending) < held {
		which = " (" + strings.Join(ending, ", ") + ")"
	}
	if left < 0 {
		return fmt.Sprintf("The calendar of US releases%s ended on %s: no window is kept around them since. "+
			"Add the next ones to internal/market/data/macro_calendar.csv, then deploy", which, until)
	}
	return fmt.Sprintf("The calendar of US releases%s ends on %s, in %d day(s): "+
		"add the next ones to internal/market/data/macro_calendar.csv, then deploy", which, until, left)
}

// NewsRule is the macro_news rule of trade.rules: which releases, and how long before and after each no entry is made.
type NewsRule struct {
	Kinds            []string
	MinutesBefore    int
	MinutesAfter     int
	MinutesAfterFOMC int // longer: its press conference starts 30 minutes later
	// From how long before a release the monitor sells what is held; 0 keeps open positions.
	FlattenMinutesBefore int
}

// DefaultNewsRule is a macro_news rule that says nothing.
func DefaultNewsRule() NewsRule {
	return NewsRule{Kinds: slices.Clone(DefaultKinds), MinutesBefore: 5, MinutesAfter: 15, MinutesAfterFOMC: 45}
}

// NewsRuleFrom reads the rule from its rule_config, or says what is wrong with it.
func NewsRuleFrom(value any) (NewsRule, error) {
	rule := DefaultNewsRule()
	settings, is := value.(*pyjson.Object)
	if !is {
		return rule, errors.New("macro_news: rule_config must be an object")
	}
	minutes := []struct {
		name    string
		highest int64
		into    *int
	}{
		{"minutes_before", maxMinutes, &rule.MinutesBefore},
		{"minutes_after", maxMinutes, &rule.MinutesAfter},
		{"minutes_after_fomc", maxMinutesAfterFOMC, &rule.MinutesAfterFOMC},
		{"flatten_minutes_before", maxMinutes, &rule.FlattenMinutesBefore},
	}
	var unknown []string
	for key := range settings.Keys() {
		known := key == "events"
		for _, one := range minutes {
			known = known || key == one.name
		}
		if !known {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return rule, fmt.Errorf("macro_news: unknown field(s) %s", strings.Join(unknown, ", "))
	}
	if settings.Has("events") {
		named, is := settings.Get("events").([]any)
		wrong := !is || len(named) == 0
		var kinds []string
		for _, kind := range named {
			text, _ := kind.(string)
			wrong = wrong || !slices.Contains(Kinds, text)
			kinds = append(kinds, text)
		}
		if wrong {
			return rule, fmt.Errorf("macro_news: events is a list of some of %s", strings.Join(Kinds, ", "))
		}
		rule.Kinds = nil
		for _, kind := range Kinds {
			if slices.Contains(kinds, kind) {
				rule.Kinds = append(rule.Kinds, kind)
			}
		}
	}
	for _, one := range minutes {
		// Absent or null: the default (the admin's form saves an emptied field as null).
		given := settings.Get(one.name)
		if given == nil {
			continue
		}
		n, whole := pyjson.Whole(given)
		if !whole || n < 0 || n > one.highest {
			return rule, fmt.Errorf("macro_news: %s is a whole number of minutes from 0 to %d", one.name, one.highest)
		}
		*one.into = int(n)
	}
	return rule, nil
}

// NewsWindow is the time around a release when no entry is made: from Start, until End.
type NewsWindow struct {
	Release    Release
	Start, End float64
}

// Window is the time the rule keeps around a release, whether or not it names its kind. It starts at the earlier of the
// entries' and the sales' starts: a position bought between the two would be sold at once.
func (r NewsRule) Window(release Release) NewsWindow {
	after := r.MinutesAfter
	if release.Kind == "FOMC" {
		after = r.MinutesAfterFOMC
	}
	before := max(r.MinutesBefore, r.FlattenMinutesBefore)
	return NewsWindow{release, release.Moment - float64(before*60), release.Moment + float64(after*60)}
}

// windows are those of the releases the rule names, of the New York day of moment and the days either side.
func (r NewsRule) windows(calendar *NewsCalendar, moment float64) []NewsWindow {
	day := pytime.DateOf(pytime.FromTimestamp(moment, newYork))
	var found []NewsWindow
	for offset := -1; offset <= 1; offset++ {
		for _, release := range calendar.On(day.Add(offset)) {
			if slices.Contains(r.Kinds, release.Kind) {
				found = append(found, r.Window(release))
			}
		}
	}
	return found
}

// WindowAt is the window moment is in, if any: from its start included to its end excluded.
func (r NewsRule) WindowAt(calendar *NewsCalendar, moment float64) (NewsWindow, bool) {
	for _, window := range r.windows(calendar, moment) {
		if window.Start <= moment && moment < window.End {
			return window, true
		}
	}
	return NewsWindow{}, false
}

// FlatWindowAt is the window of the release whose positions are to be sold at moment: from FlattenMinutesBefore the
// release until the window's end. None when the rule keeps open positions.
func (r NewsRule) FlatWindowAt(calendar *NewsCalendar, moment float64) (NewsWindow, bool) {
	if r.FlattenMinutesBefore <= 0 {
		return NewsWindow{}, false
	}
	for _, window := range r.windows(calendar, moment) {
		if window.Release.Moment-float64(r.FlattenMinutesBefore*60) <= moment && moment < window.End {
			return window, true
		}
	}
	return NewsWindow{}, false
}

// Flats are the windows positions are sold before, over a stretch of time: FlatWindowAt for the code that asks it at
// each ten seconds of a day.
type Flats struct {
	windows []NewsWindow
	before  float64
}

// Flats gathers the windows of the releases from one moment until another; none when the rule keeps open positions.
func (r NewsRule) Flats(calendar *NewsCalendar, from, until float64) Flats {
	if r.FlattenMinutesBefore <= 0 {
		return Flats{}
	}
	flats := Flats{before: float64(r.FlattenMinutesBefore * 60)}
	last := pytime.DateOf(pytime.FromTimestamp(until, newYork)).Add(1)
	for day := pytime.DateOf(pytime.FromTimestamp(from, newYork)).Add(-1); !day.After(last); day = day.Add(1) {
		for _, release := range calendar.On(day) {
			if slices.Contains(r.Kinds, release.Kind) {
				flats.windows = append(flats.windows, r.Window(release))
			}
		}
	}
	return flats
}

// At is the window of the release whose positions are to be sold at a moment.
func (f *Flats) At(moment float64) (NewsWindow, bool) {
	for _, window := range f.windows {
		if window.Release.Moment-f.before <= moment && moment < window.End {
			return window, true
		}
	}
	return NewsWindow{}, false
}

// NextWindow is the window moment is in, or the next one to start within a day.
func (r NewsRule) NextWindow(calendar *NewsCalendar, moment float64) (next NewsWindow, found bool) {
	for _, window := range r.windows(calendar, moment) {
		if window.End > moment && (!found || window.Start < next.Start) {
			next, found = window, true
		}
	}
	return next, found
}

// FlatReason is why the monitor sold a position before the window's release, its hour in the trading timezone.
func (w NewsWindow) FlatReason(trading *time.Location) string {
	return fmt.Sprintf("Flat before %s (%s)", w.Release.Kind, clockAt(w.Release.Moment, trading))
}

// Refusal is what the trader says of an entry refused in the window, in the trading timezone.
func (w NewsWindow) Refusal(trading *time.Location) string {
	return fmt.Sprintf("Breaking trading rule: no entry around %s (%s) from %s to %s.", w.Release.Kind,
		clockAt(w.Release.Moment, trading), clockAt(w.Start, trading), clockAt(w.End, trading))
}

// clockAt is what a zone's clocks say at a moment: 14:30.
func clockAt(moment float64, zone *time.Location) string {
	return pytime.FromTimestamp(moment, zone).Format("15:04")
}
