package rulecheck

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Alert is one a run raised on a bar, as live and a backtest must both give it. ID, Title, Type and Message are as the
// script handed them over: a text, or nil.
type Alert struct {
	Open, Close              int64 // of its bar, in milliseconds
	ID, Title, Type, Message any
	Confidence               *float64 // that its rule would read in it
}

// Key is what two runs must agree on.
type Key struct {
	Bar               int64
	Call, Title, Said any
	Confidence        float64
	Confident         bool
}

// KeyAt is an alert's, at the bar that opened then.
func (a *Alert) KeyAt(open int64) Key {
	k := Key{Bar: open, Call: plain(a.ID), Title: plain(a.Title), Said: plain(a.Message)}
	if a.Confidence != nil {
		k.Confidence, k.Confident = *a.Confidence, true
	}
	return k
}

// plain is a value as a key of a set can hold it: what cannot be one is its text.
func plain(value any) any {
	switch value.(type) {
	case []any, *pyjson.Object:
		return pytext.ReprOf(value)
	}
	return value
}

// text is Python's str of the key's tuple, which the differences are ordered by.
func (k Key) text() string {
	var confidence any
	if k.Confident {
		confidence = k.Confidence
	}
	parts := []string{pytext.ReprOf(k.Bar), pytext.ReprOf(k.Call), pytext.ReprOf(k.Title), pytext.ReprOf(k.Said), pytext.ReprOf(confidence)}
	return "(" + strings.Join(parts, ", ") + ")"
}

// Label is what an alert is counted under: its title, or its call for alert().
func (a *Alert) Label() string {
	for _, value := range []any{a.Title, a.ID, a.Type} {
		if pyjson.Truthy(value) {
			return pytext.Str(value)
		}
	}
	return "alert"
}

// Plan are the bars a run is ended at, by their places among opens (the open times of a day's bars), most at most, never
// the day's last (the day's run ends there too), in order: half where live may alert (live, the bars the probe alerted
// at), then half of the rest where the day's run alerted, then spread evenly. An alert only live raises, behind
// barstate.isrealtime say, is never where the day's run alerted: without the probe, only chance ends a run there.
func Plan(opens []int64, alerted, live map[int64]bool, most int) []int {
	if most <= 0 || len(opens) < 2 {
		return []int{}
	}
	chosen := make([]bool, len(opens)-1)
	count := 0
	take := func(places []int, wanted int) {
		for _, place := range spread(places, wanted) {
			if !chosen[place] {
				chosen[place] = true
				count++
			}
		}
	}
	where := func(keep func(place int) bool) []int {
		var places []int
		for place := range chosen {
			if !chosen[place] && keep(place) {
				places = append(places, place)
			}
		}
		return places
	}
	take(where(func(place int) bool { return live[opens[place]] }), most/2)
	take(where(func(place int) bool { return alerted[opens[place]] }), (most-count)/2)
	take(where(func(int) bool { return true }), most-count)
	plan := make([]int, 0, count)
	for place, is := range chosen {
		if is {
			plan = append(plan, place)
		}
	}
	return plan
}

func spread(items []int, count int) []int {
	if count <= 0 || len(items) == 0 {
		return nil
	}
	if count >= len(items) {
		return items
	}
	step := float64(len(items)) / float64(count)
	picked := make([]int, count)
	for i := range picked {
		picked[i] = items[min(len(items)-1, int(float64(step*float64(i))+step/2))]
	}
	return picked
}

// Differences are what a run ending at a bar has that the day's run does not, and the other way round.
type Differences struct {
	LiveOnly, BacktestOnly []Key // at the bars closing when it ends
	Earlier                []Key // at the bars before, what changed
}

// CompareAt sets a run ending at end (in milliseconds: prefix, its alerts) against the day's run.
func CompareAt(day, prefix []Alert, end int64) Differences {
	keys := func(alerts []Alert, atEnd bool) map[Key]bool {
		found := map[Key]bool{}
		for _, alert := range alerts {
			if (alert.Close == end) == atEnd && alert.Close <= end {
				found[alert.KeyAt(alert.Open)] = true
			}
		}
		return found
	}
	live, backtest := keys(prefix, true), keys(day, true)
	before := Without(keys(prefix, false), keys(day, false))
	return Differences{
		LiveOnly:     ordered(Without(live, backtest)),
		BacktestOnly: ordered(Without(backtest, live)),
		Earlier:      ordered(append(before, Without(keys(day, false), keys(prefix, false))...)),
	}
}

// Without are the keys of one set that another lacks.
func Without(one, other map[Key]bool) []Key {
	var found []Key
	for key := range one {
		if !other[key] {
			found = append(found, key)
		}
	}
	return found
}

func ordered(keys []Key) []Key {
	slices.SortFunc(keys, func(a, b Key) int { return cmp.Compare(a.text(), b.text()) })
	return keys
}

// Day are the bars of an engine day, by when they opened, and the alerts of its run.
type Day struct {
	Bars   []int64
	Alerts []Alert
}

// Stat is how often an alert fires, on how many bars, and how often again on the next bar.
type Stat struct {
	Title                   string
	Count, Repeats, Longest int
	Share                   *float64 // of the bars
}

// Object is the stat as a report keeps it.
func (s Stat) Object() *pyjson.Object {
	return pyjson.Obj("title", s.Title, "count", s.Count, "repeats", s.Repeats, "longest", s.Longest, "share", pyjson.OrNull(s.Share))
}

// Stats are the alerts of the days, by their label, the most frequent first.
func Stats(days []Day) []Stat {
	var found []Stat
	places := map[string]int{}
	total := 0
	for _, day := range days {
		total += len(day.Bars)
		position := make(map[int64]int, len(day.Bars))
		for i, open := range day.Bars {
			position[open] = i
		}
		var names []string
		byName := map[string]map[int]bool{}
		for _, alert := range day.Alerts {
			name := alert.Label()
			if byName[name] == nil {
				names, byName[name] = append(names, name), map[int]bool{}
			}
			place, is := position[alert.Open]
			if !is {
				place = -1
			}
			byName[name][place] = true
		}
		for _, name := range names {
			at, is := places[name]
			if !is {
				at = len(found)
				places[name], found = at, append(found, Stat{Title: name})
			}
			entry, indices := &found[at], byName[name]
			entry.Count += len(indices)
			sorted := make([]int, 0, len(indices))
			for index := range indices {
				sorted = append(sorted, index)
				if indices[index-1] {
					entry.Repeats++
				}
			}
			slices.Sort(sorted)
			run := 0
			for _, index := range sorted {
				if indices[index-1] {
					run++
				} else {
					run = 1
				}
				entry.Longest = max(entry.Longest, run)
			}
		}
	}
	for i := range found {
		if total > 0 {
			found[i].Share = new(pynum.Round(float64(found[i].Count)/float64(total), 4))
		}
	}
	slices.SortStableFunc(found, func(a, b Stat) int { return cmp.Compare(b.Count, a.Count) })
	return found
}

// Pair are two alerts raised together on a bar, and on how many.
type Pair struct {
	Titles [2]string
	Bars   int
}

// SameBar are the alerts raised together on one bar, by pair, the most frequent first.
func SameBar(days []Day) []Pair {
	var found []Pair
	places := map[[2]string]int{}
	for _, day := range days {
		var opens []int64
		byBar := map[int64][]string{}
		for _, alert := range day.Alerts {
			if _, is := byBar[alert.Open]; !is {
				opens = append(opens, alert.Open)
			}
			byBar[alert.Open] = append(byBar[alert.Open], alert.Label())
		}
		for _, open := range opens {
			names := byBar[open]
			slices.Sort(names)
			names = slices.Compact(names)
			for i, first := range names {
				for _, second := range names[i+1:] {
					titles := [2]string{first, second}
					at, is := places[titles]
					if !is {
						at = len(found)
						places[titles], found = at, append(found, Pair{Titles: titles})
					}
					found[at].Bars++
				}
			}
		}
	}
	slices.SortStableFunc(found, func(a, b Pair) int { return cmp.Compare(b.Bars, a.Bars) })
	return found
}

// Marked is on how many bars a drawn event marks: true, or a value where it draws one (cond ? low : na).
func Marked(values ...any) int {
	count := 0
	for _, value := range values {
		if _, number := pyjson.Number(value); number || value == true {
			count++
		}
	}
	return count
}

// Moment is a bar's moment as the run test says it: 30 Oct 14:02 UTC.
func Moment(millis int64) string {
	return pytime.FromTimestamp(float64(millis)/1000, time.UTC).Format("2 Jan 15:04 UTC")
}

// Said is one difference of a checkpoint, in words: “Long” at 30 Oct 14:02 UTC only live.
func Said(entry Key, live bool) string {
	what := entry.Title
	if !pyjson.Truthy(what) {
		what = entry.Call
	}
	where := "in the backtest"
	if live {
		where = "live"
	}
	return "“" + pytext.Str(what) + "” at " + Moment(entry.Bar) + " only " + where
}

// SpokenDays are the days a test covered, by the day each engine day ends on (in seconds): “29 and 30 Oct”,
// “31 Oct and 3 Nov”.
func SpokenDays(ends []int64) string {
	if len(ends) == 0 {
		return "no day"
	}
	days := make([]time.Time, len(ends))
	oneMonth := true
	for i, end := range ends {
		days[i] = time.Unix(end, 0).UTC()
		oneMonth = oneMonth && days[i].Year() == days[0].Year() && days[i].Month() == days[0].Month()
	}
	names := make([]string, len(days))
	for i, day := range days {
		if oneMonth {
			names[i] = day.Format("2")
		} else {
			names[i] = day.Format("2 Jan")
		}
	}
	if oneMonth {
		return listed(names) + " " + days[0].Format("Jan")
	}
	return listed(names)
}
