package market

import (
	"cmp"
	"slices"
)

// Upcoming is the window of the first release the rule names that is not over at a moment, looked for over so many days:
// the one moment is in, or the next one.
func (r NewsRule) Upcoming(calendar *NewsCalendar, moment float64, days int) (NewsWindow, bool) {
	yesterday := NewYorkDay(moment).Add(-1)
	for offset := range days + 2 {
		releases := slices.Clone(calendar.On(yesterday.Add(offset)))
		slices.SortStableFunc(releases, func(a, b Release) int { return cmp.Compare(a.Moment, b.Moment) })
		for _, release := range releases {
			if window := r.Window(release); window.End > moment && slices.Contains(r.Kinds, release.Kind) {
				return window, true
			}
		}
	}
	return NewsWindow{}, false
}
