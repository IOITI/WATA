package daykind

import (
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The sessions before a day that its context is read from, and how much of a window must be there to type it.
const (
	RangeSessions    = 10
	activitySessions = 20
	leastContext     = 5
	// MinCoverage is the share of its minutes a window needs, when the settings say none.
	MinCoverage = 0.9
	longestHole = 15
)

// The shapes, the sizes and the gaps a session is told apart by.
var (
	Shapes = []string{"trend_up", "trend_down", "reversal", "range", "mixed"}
	Sizes  = []string{"quiet", "normal", "expansion"}
	Gaps   = []string{"gap_down", "flat", "gap_up"}
)

var weekdays = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// Weekday is a day's name.
func Weekday(day pytime.Date) string { return weekdays[(int(day.Weekday())+6)%7] }

// What a session's row says of it.
const (
	Typed      = "typed"
	InProgress = "in_progress"
	NoBars     = "no_bars"
	Thin       = "thin"
	NoContext  = "no_context"
	Closed     = "closed"
)

// Threshold is one figure the types are told apart by, that the operator may change.
type Threshold struct {
	Name               string
	Default, Low, High pynum.Number
	What               string
}

func real(name string, usual, low, high float64, what string) Threshold {
	return Threshold{name, pynum.Real(usual), pynum.Real(low), pynum.Real(high), what}
}

func count(name string, usual, low, high int64, what string) Threshold {
	return Threshold{name, pynum.Whole(usual), pynum.Whole(low), pynum.Whole(high), what}
}

// Whole says whether it counts something.
func (t Threshold) Whole() bool { return t.Default.IsWhole() }

// Thresholds are them all, in the order they are shown.
var Thresholds = []Threshold{
	real("trend_walk", 2.0, 0.5, 10.0, "A trend went at least this straight (efficiency × √steps; 1 is a random walk)"),
	real("trend_body", 0.6, 0.1, 1.0, "A trend's move from open to close took at least this share of its range"),
	real("trend_close", 0.7, 0.5, 1.0, "A trend up closed at least this high in its range (a trend down, as low)"),
	real("range_walk", 0.6, 0.05, 5.0, "A range went at most this straight"),
	real("range_body", 0.3, 0.0, 1.0, "A range's move from open to close took at most this share of its range"),
	count("range_reversals", 3, 0, 50, "A range turned at least this many times"),
	real("reversal_excursion", 0.35, 0.05, 1.0, "A reversal first went this share of the range away from its open"),
	real("reversal_early", 0.5, 0.05, 1.0, "That first extreme came in this first share of the window"),
	real("reversal_close", 0.65, 0.5, 1.0, "It then closed at least this far across the range from that extreme"),
	real("reversal_retrace", 0.6, 0.1, 5.0, "And took back at least this share of its first move"),
	count("reversal_turns", 1, 0, 10, "And turned at most this many times by half of its own range: one turn, not a chop"),
	real("quiet_below", 0.7, 0.1, 1.0, "A quiet session's range is under this share of the median of the ten before"),
	real("expansion_above", 1.4, 1.0, 5.0, "An expansion's range is over this share of it"),
	real("gap_share", 0.25, 0.0, 2.0, "A gap is an open this share of that median range away from the close before"),
	real("reversal_size", 0.25, 0.05, 1.0, "Turns are counted at this share of that median range"),
}

func thresholdNamed(name string) (Threshold, bool) {
	i := slices.IndexFunc(Thresholds, func(t Threshold) bool { return t.Name == name })
	if i < 0 {
		return Threshold{}, false
	}
	return Thresholds[i], true
}

// CheckedThresholds are the thresholds the operator changed, refused when one cannot be.
func CheckedThresholds(written any) (*pyjson.Object, error) {
	checked := &pyjson.Object{}
	if written == nil {
		return checked, nil
	}
	object, is := written.(*pyjson.Object)
	if !is {
		return nil, bad("The thresholds are an object")
	}
	for name, value := range object.All() {
		threshold, known := thresholdNamed(name)
		if !known {
			return nil, bad("No threshold named %s", pytext.Repr(name))
		}
		number, is := pyjson.Number(value)
		whole := threshold.Whole()
		if whole {
			is = is && pyjson.IsInt(value)
		}
		low, high := threshold.Low.Float(), threshold.High.Float()
		if !is || !(low <= number && number <= high) {
			kind := ""
			if whole {
				kind = "a whole number "
			}
			return nil, bad("%s is %sfrom %s to %s", name, kind, pynum.General(low, 6), pynum.General(high, 6))
		}
		if whole {
			checked.Set(name, int64(number))
		} else {
			checked.Set(name, number)
		}
	}
	merged := ThresholdsOf(checked)
	if at(merged, "range_walk") >= at(merged, "trend_walk") {
		return nil, bad("A range goes less straight than a trend: range_walk is under trend_walk")
	}
	if at(merged, "quiet_below") >= at(merged, "expansion_above") {
		return nil, bad("quiet_below is under expansion_above")
	}
	return checked, nil
}

// ThresholdsOf are all of them, those changed in place of the usual ones.
func ThresholdsOf(overrides *pyjson.Object) *pyjson.Object {
	merged := &pyjson.Object{}
	for _, t := range Thresholds {
		merged.Set(t.Name, t.Default)
	}
	for name, value := range overrides.All() {
		merged.Set(name, value)
	}
	return merged
}

func at(o *pyjson.Object, key string) float64 {
	x, _ := pyjson.Number(o.Get(key))
	return x
}

// Complete says whether enough of a window is there to type it.
func Complete(features *pyjson.Object, minCoverage float64) bool {
	return features.Get("range_percent") != nil && !pyjson.Truthy(features.Get("partial")) &&
		at(features, "coverage") >= minCoverage && at(features, "longest_hole") <= longestHole
}

// Earlier is what a session before says to the context of those after it.
type Earlier struct {
	Range    float64 // its range in percent, 0 when it has none
	Activity float64 // its quotes a minute, 0 when unknown
	Borrowed bool    // measured on another index
}

func activityOf(features *pyjson.Object) float64 {
	if !pyjson.Truthy(features.Get("updates")) || !pyjson.Truthy(features.Get("bars")) {
		return 0
	}
	return at(features, "updates") / at(features, "bars")
}

func last[T any](values []T, n int) []T { return values[max(0, len(values)-n):] }

func withContext(features *pyjson.Object, earlier []Earlier, thresholds *pyjson.Object) *pyjson.Object {
	var ranges, rates []float64
	borrowed := false
	for _, e := range last(earlier, RangeSessions) {
		borrowed = borrowed || e.Borrowed
		if e.Range != 0 {
			ranges = append(ranges, e.Range)
		}
	}
	context := pyjson.Obj("median_range_percent", nil, "relative_range", nil, "relative_activity", nil, "reversals", nil,
		"reversal_size_percent", nil, "gap", nil, "borrowed", borrowed, "sessions_before", len(ranges))
	if features.Get("range_percent") == nil || len(ranges) < leastContext {
		return context
	}
	typical := pynum.Median(ranges)
	context.Set("median_range_percent", round4(typical))
	if typical > 0 {
		context.Set("relative_range", round4(at(features, "range_percent")/typical))
	}
	size, wanted := reversalLadder[0], float64(typical*at(thresholds, "reversal_size"))
	for _, step := range reversalLadder {
		if math.Abs(step-wanted) < math.Abs(size-wanted) {
			size = step
		}
	}
	context.Set("reversal_size_percent", size).Set("reversals", features.In("reversals").Get(pynum.General(size, 6)))
	if gap, is := pyjson.Real(features.Get("gap_percent")); is && typical > 0 {
		limit := float64(typical * at(thresholds, "gap_share"))
		found := Gaps[1]
		if gap > limit {
			found = Gaps[2]
		} else if gap < -limit {
			found = Gaps[0]
		}
		context.Set("gap", found)
	}
	for _, e := range last(earlier, activitySessions) {
		if e.Activity != 0 {
			rates = append(rates, e.Activity)
		}
	}
	if own := activityOf(features); own != 0 && len(rates) >= activitySessions {
		context.Set("relative_activity", round4(own/pynum.Median(rates)))
	}
	return context
}

// check is one rule's test: value nil is never met.
func check(name string, value any, bound string, limit any) *pyjson.Object {
	number, met := pyjson.Real(value)
	bounded, _ := pyjson.Real(limit)
	if met {
		if bound == "at_least" {
			met = number >= bounded
		} else {
			met = number <= bounded
		}
	}
	return pyjson.Obj("name", name, "value", rounded(value, 3), "bound", bound, "limit", limit, "met", met)
}

type rule struct {
	shape     string
	direction any
	checks    []*pyjson.Object
}

func (r rule) object() *pyjson.Object {
	return pyjson.Obj("shape", r.shape, "direction", r.direction, "checks", r.checks)
}

func classify(features, context, thresholds *pyjson.Object) *pyjson.Object {
	opened, closed := at(features, "open"), at(features, "close")
	high, low := at(features, "high"), at(features, "low")
	spread := high - low
	minutes := max(1.0, at(features, "minutes"))
	location, body, walk := features.Get("close_location"), features.Get("body_share"), features.Get("efficiency_walk")
	downFirst, upFirst := 0.0, 0.0
	if spread > 0 {
		downFirst, upFirst = (opened-low)/spread, (high-opened)/spread
	}
	other := 1 - at(features, "close_location")
	var backUp, backDown any
	if opened > low {
		backUp = (closed - low) / (opened - low)
	}
	if high > opened {
		backDown = (high - closed) / (high - opened)
	}
	reversal := func(direction string, excursion, fraction float64, across, retrace any) rule {
		return rule{"reversal", direction, []*pyjson.Object{
			check("first_move_share", excursion, "at_least", thresholds.Get("reversal_excursion")),
			check("extreme_at", fraction, "at_most", thresholds.Get("reversal_early")),
			check("close_across", across, "at_least", thresholds.Get("reversal_close")),
			check("taken_back", retrace, "at_least", thresholds.Get("reversal_retrace")),
			check("major_turns", features.Get("major_turns"), "at_most", thresholds.Get("reversal_turns")),
		}}
	}
	trend := func(direction string, toward any, sign float64) rule {
		return rule{"trend_" + direction, direction, []*pyjson.Object{
			check("efficiency_walk", walk, "at_least", thresholds.Get("trend_walk")),
			check("body_share", body, "at_least", thresholds.Get("trend_body")),
			check("close_toward", toward, "at_least", thresholds.Get("trend_close")),
			check("change_percent", float64(at(features, "change_percent")*sign), "at_least", 0),
		}}
	}
	rules := []rule{
		reversal("up", downFirst, at(features, "low_minute")/minutes, location, backUp),
		reversal("down", upFirst, at(features, "high_minute")/minutes, other, backDown),
		trend("up", location, 1),
		trend("down", other, -1),
		{"range", nil, []*pyjson.Object{
			check("efficiency_walk", walk, "at_most", thresholds.Get("range_walk")),
			check("body_share", body, "at_most", thresholds.Get("range_body")),
			check("reversals", context.Get("reversals"), "at_least", thresholds.Get("range_reversals")),
		}},
	}
	shape, direction := "mixed", any(nil)
	if closed > opened {
		direction = "up"
	} else if closed < opened {
		direction = "down"
	}
	said := make([]*pyjson.Object, len(rules))
	decided := false
	for i, r := range rules {
		said[i] = r.object()
		if !decided && !slices.ContainsFunc(r.checks, func(c *pyjson.Object) bool { return !pyjson.Truthy(c.Get("met")) }) {
			decided, shape, direction = true, r.shape, r.direction
		}
	}
	var size any
	if relative, is := pyjson.Real(context.Get("relative_range")); is {
		size = Sizes[1]
		if relative < at(thresholds, "quiet_below") {
			size = Sizes[0]
		} else if relative > at(thresholds, "expansion_above") {
			size = Sizes[2]
		}
	}
	return pyjson.Obj("shape", shape, "direction", direction, "size", size, "rules", said)
}

// VectorKeys are the figures two sessions are compared on.
var VectorKeys = []string{
	"gap_percent", "range_percent", "relative_range", "volatility_percent", "efficiency_walk", "close_location",
	"body_share", "change_percent", "first_hour_share", "high_fraction", "low_fraction", "above_average_share",
	"average_crosses", "reversals", "relative_activity",
}

// Vector is a row's figures in the order of VectorKeys, nil where it has none. The row must have features.
func Vector(row *pyjson.Object) []any {
	features, context := row.In("features"), row.In("context")
	minutes := 1.0
	if pyjson.Truthy(features.Get("minutes")) {
		minutes = max(1.0, at(features, "minutes"))
	}
	fraction := func(key string) any {
		if x, is := pyjson.Real(features.Get(key)); is {
			return x / minutes
		}
		return nil
	}
	values := make([]any, len(VectorKeys))
	for i, key := range VectorKeys {
		var value any
		switch key {
		case "relative_range", "relative_activity", "reversals":
			value = context.Get(key)
		case "first_hour_share":
			value = features.In("first_hour").Get("share")
		case "high_fraction":
			value = fraction("high_minute")
		case "low_fraction":
			value = fraction("low_minute")
		default:
			value = features.Get(key)
		}
		if _, is := pyjson.Real(value); is {
			values[i] = rounded(value, 4)
		}
	}
	return values
}

// Kept is a session as it was kept, of a day.
type Kept struct {
	Day   pytime.Date
	Entry *pyjson.Object
}

// Rows types one window of each session, in the days' order: each against those before it. seed are the ranges of
// another index, for the first days of one that has too few of its own.
func Rows(sessions []Kept, window string, thresholds *pyjson.Object, seed []float64, minCoverage float64) []*pyjson.Object {
	earlier := make([]Earlier, len(seed))
	for i, value := range seed {
		earlier[i] = Earlier{Range: value, Borrowed: true}
	}
	rows := make([]*pyjson.Object, 0, len(sessions))
	var before any
	for _, s := range sessions {
		features, _ := s.Entry.In("windows").Get(window).(*pyjson.Object)
		us := s.Entry.Get("us")
		if !pyjson.Truthy(us) {
			us = USOpenDay
		}
		var said any
		if features != nil {
			said = features
		}
		row := pyjson.Obj("day", s.Day.String(), "weekday", Weekday(s.Day), "us", us, "features", said,
			"context", nil, "type", nil, "before", before)
		var status string
		switch {
		case us == USClosed:
			status = Closed
		case features == nil || features.Get("range_percent") == nil:
			status = NoBars
			if pyjson.Truthy(features.Get("partial")) {
				status = InProgress
			}
		case pyjson.Truthy(features.Get("partial")):
			status = InProgress
			row.Set("context", withContext(features, earlier, thresholds))
		case !Complete(features, minCoverage):
			status = Thin
		default:
			context := withContext(features, earlier, thresholds)
			row.Set("context", context)
			if context.Get("relative_range") == nil {
				status = NoContext
			} else {
				status = Typed
				found := classify(features, context, thresholds)
				row.Set("type", found)
				before = pyjson.Obj("day", s.Day.String(), "shape", found.Get("shape"), "size", found.Get("size"))
			}
			if us == USOpenDay {
				earlier = append(earlier, Earlier{Range: at(features, "range_percent"), Activity: activityOf(features)})
			}
		}
		rows = append(rows, row.Set("status", status))
	}
	return rows
}

// percentile is between the two values around a share of the way through them.
func percentile(values []float64, share float64) float64 {
	ordered := slices.Sorted(slices.Values(values))
	place := float64(share * float64(len(ordered)-1))
	low, high := int(math.Floor(place)), int(math.Ceil(place))
	return ordered[low] + float64((ordered[high]-ordered[low])*(place-float64(low)))
}

// Frequencies counts the types of the rows that have one.
func Frequencies(rows []*pyjson.Object) *pyjson.Object {
	shapes, sizes := &pyjson.Object{}, &pyjson.Object{}
	for _, shape := range Shapes {
		shapes.Set(shape, 0)
	}
	for _, size := range Sizes {
		sizes.Set(size, 0)
	}
	typed := 0
	add := func(of *pyjson.Object, key string) {
		n, _ := pyjson.Whole(of.Get(key))
		of.Set(key, int(n)+1)
	}
	for _, row := range rows {
		found, is := row.Get("type").(*pyjson.Object)
		if !is {
			continue
		}
		typed++
		add(shapes, found.Text("shape"))
		if size := found.Text("size"); size != "" {
			add(sizes, size)
		}
	}
	return pyjson.Obj("typed", typed, "shapes", shapes, "sizes", sizes)
}

// LeastCalibration is the fewest sessions thresholds are suggested from.
const LeastCalibration = 40

// Suggested are thresholds that would split the typed rows evenly enough, nil when there are too few or what they give
// cannot be.
func Suggested(rows []*pyjson.Object) *pyjson.Object {
	var relative, walks, turned []float64
	known := 0
	for _, row := range rows {
		if _, is := row.Get("type").(*pyjson.Object); !is {
			continue
		}
		known++
		if x, is := pyjson.Real(row.In("context").Get("relative_range")); is {
			relative = append(relative, x)
		}
		if x, is := pyjson.Real(row.In("features").Get("efficiency_walk")); is {
			walks = append(walks, x)
		}
		if x, is := pyjson.Real(row.In("context").Get("reversals")); is {
			turned = append(turned, x)
		}
	}
	if known < LeastCalibration || len(walks) == 0 || len(relative) == 0 {
		return nil
	}
	reversals, _ := thresholdNamed("range_reversals")
	var turnsAt any = int64(reversals.Default.Float())
	if len(turned) > 0 {
		turnsAt = int64(pynum.RoundInt(pynum.Median(turned)))
	}
	suggested := pyjson.Obj(
		"quiet_below", pynum.Round(min(0.95, percentile(relative, 0.25)), 2),
		"expansion_above", pynum.Round(max(1.05, percentile(relative, 0.75)), 2),
		"trend_walk", pynum.Round(percentile(walks, 0.7), 2),
		"range_walk", pynum.Round(percentile(walks, 0.3), 2),
		"range_reversals", turnsAt)
	checked, err := CheckedThresholds(suggested)
	if err != nil {
		return nil
	}
	return checked
}
