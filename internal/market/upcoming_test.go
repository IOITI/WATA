package market

import (
	"cmp"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pytime"
)

// The window asked for is held to the first one of the whole calendar put in the order of its moments.
func TestTheUpcomingWindowIsTheFirstNotOver(t *testing.T) {
	calendar := News()
	until, _ := calendar.KnownUntil(Kinds)
	var releases []Release
	for day := pytime.NewDate(2026, 9, 1); !day.After(until.Add(400)); day = day.Add(1) {
		releases = append(releases, calendar.On(day)...)
	}
	slices.SortStableFunc(releases, func(a, b Release) int { return cmp.Compare(a.Moment, b.Moment) })

	const days = 20
	found, none := 0, 0
	for _, rule := range []NewsRule{
		DefaultNewsRule(),
		{Kinds: Kinds, MinutesBefore: 5, MinutesAfter: 15, MinutesAfterFOMC: 45},
		{Kinds: []string{"FOMC"}, MinutesBefore: 0, MinutesAfter: 0, MinutesAfterFOMC: 0, FlattenMinutesBefore: 30},
	} {
		for _, near := range releases {
			for _, beside := range []float64{-3 * 86400, -3600, -300, -1, 0, 1, 899, 900, 2699, 2700, 86400, 40 * 86400} {
				moment := near.Moment + beside
				last := NewYorkDay(moment).Add(days)
				first := slices.IndexFunc(releases, func(one Release) bool {
					return slices.Contains(rule.Kinds, one.Kind) && rule.Window(one).End > moment
				})
				window, is := rule.Upcoming(calendar, moment, days)
				if first < 0 || releases[first].Day.After(last) {
					if none++; is {
						t.Errorf("%v at %v: %v, where none comes within %d days", rule.Kinds, moment, window.Release, days)
					}
					continue
				}
				if found++; !is || window != rule.Window(releases[first]) {
					t.Errorf("%v at %v: %v, not %v", rule.Kinds, moment, window.Release, releases[first])
				}
			}
		}
	}
	if found < 1000 || none < 100 {
		t.Errorf("only %d windows found and %d looked for in vain", found, none)
	}
}
