// Package charts checks a chart the agent draws under its answer (show_chart), from figures its tools gave: a line over
// time or bars by category, four series at most (the compare colours the pages validated for colour-blind readers), drawn
// by the admin's own charts. Numbers finite, moments ISO, each point's keys its series', the whole small enough to keep
// with the request.
package charts

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// What a chart, and one request's charts, may hold.
const (
	Line          = "line"
	Bar           = "bar"
	MaxSeries     = 4
	MaxPoints     = 2000
	MaxCategories = 200
	MaxReferences = 4
	// MaxCharts is what one request may draw, and MaxBytes the size of one chart as kept with it.
	MaxCharts = 4
	MaxBytes  = 64_000
)

// Refused is why a chart cannot be drawn, in a sentence for the agent.
type Refused struct{ Said string }

func (r *Refused) Error() string { return r.Said }

func refused(format string, values ...any) error {
	return &Refused{Said: fmt.Sprintf(format, values...)}
}

// Checked is the chart as the pages draw it, of show_chart's arguments, which its schema has checked; or a *Refused.
func Checked(arguments *pyjson.Object) (*pyjson.Object, error) {
	kind := arguments.Text("kind")
	series := arguments.Objects("series")
	var keys []string
	for _, entry := range series {
		keys = append(keys, entry.Text("key"))
	}
	once := slices.Compact(slices.Sorted(slices.Values(keys)))
	if len(once) != len(keys) || slices.Contains(keys, "t") || slices.Contains(keys, "label") {
		return nil, refused("Each series has a key of its own, other than t and label")
	}
	var unit any
	if text := pytext.Strip(arguments.Text("unit")); text != "" {
		unit = text
	}
	named := []any{}
	for _, entry := range series {
		named = append(named, pyjson.Obj("key", entry.Text("key"), "label", pytext.Strip(entry.Text("label"))))
	}
	chart := pyjson.Obj("kind", kind, "title", pytext.Strip(arguments.Text("title")), "unit", unit, "series", named,
		"source", pytext.Strip(arguments.Text("source")))
	var err error
	if kind == Line {
		err = line(chart, arguments, keys)
	} else {
		err = bars(chart, arguments, keys)
	}
	if err != nil {
		return nil, err
	}
	references := []any{}
	for _, entry := range arguments.Objects("references") {
		value, err := number(entry.Get("value"), "A reference")
		if err != nil {
			return nil, err
		}
		references = append(references, pyjson.Obj("value", value, "label", entry.Get("label")))
	}
	chart.Set("references", references)
	written, err := pyjson.Marshal(chart, pyjson.Style{})
	if err != nil {
		return nil, err
	}
	if len(written) > MaxBytes {
		return nil, refused("The chart is over %d kB: fewer points, or a coarser step", MaxBytes/1000)
	}
	return chart, nil
}

func line(chart, arguments *pyjson.Object, keys []string) error {
	points := arguments.Objects("points")
	if len(points) < 2 {
		return refused("A line needs points: two at least, each {t, <series key>: value}")
	}
	drawn := make([]*pyjson.Object, 0, len(points))
	for index, point := range points {
		if extra := others(point, "t", keys); extra != "" {
			return refused("Point %d has keys no series has: %s", index, extra)
		}
		if !point.Has("t") {
			return refused("Point %d has no moment t", index)
		}
		t, err := moment(point.Get("t"), fmt.Sprintf("t of point %d", index))
		if err != nil {
			return err
		}
		one := pyjson.Obj("t", t)
		for _, key := range keys {
			value, err := number(point.Get(key), fmt.Sprintf("%s of point %d", key, index))
			if err != nil {
				return err
			}
			one.Set(key, value)
		}
		drawn = append(drawn, one)
	}
	slices.SortStableFunc(drawn, func(a, b *pyjson.Object) int { return strings.Compare(a.Text("t"), b.Text("t")) })
	listed := make([]any, len(drawn))
	for i, one := range drawn {
		listed[i] = one
	}
	chart.Set("points", listed)
	chart.Set("zero", pyjson.Truthy(arguments.Get("zero")))
	return nil
}

func bars(chart, arguments *pyjson.Object, keys []string) error {
	categories := arguments.Objects("categories")
	if len(categories) == 0 {
		return refused("Bars need categories: each {label, <series key>: value}")
	}
	drawn := []any{}
	for index, category := range categories {
		if extra := others(category, "label", keys); extra != "" {
			return refused("Category %d has keys no series has: %s", index, extra)
		}
		label, is := category.Get("label").(string)
		if !is || pytext.Strip(label) == "" {
			return refused("Category %d has no label", index)
		}
		one := pyjson.Obj("label", pytext.Strip(label))
		for _, key := range keys {
			value, err := number(category.Get(key), key+" of "+pytext.Repr(label))
			if err != nil {
				return err
			}
			one.Set(key, value)
		}
		drawn = append(drawn, one)
	}
	chart.Set("categories", drawn)
	if pyjson.Truthy(arguments.Get("references")) {
		return refused("References are lines across a line chart: say them in words beside bars")
	}
	var tone any = "series"
	if arguments.Has("tone") {
		tone = arguments.Get("tone")
	}
	if tone == "sign" && len(keys) != 1 {
		return refused("Bars coloured by their sign are one series")
	}
	chart.Set("tone", tone)
	return nil
}

// others names the keys of a point that are neither its own nor a series'.
func others(point *pyjson.Object, own string, keys []string) string {
	var extra []string
	for key := range point.Keys() {
		if key != own && !slices.Contains(keys, key) {
			extra = append(extra, key)
		}
	}
	slices.Sort(extra)
	return strings.Join(extra, ", ")
}

func number(value any, where string) (any, error) {
	if value == nil {
		return nil, nil
	}
	if _, is := value.(bool); !is {
		if x, ok := pyjson.Number(value); ok && !math.IsNaN(x) && !math.IsInf(x, 0) {
			return value, nil
		}
	}
	return nil, refused("%s is not a number: give finite numbers, or null for a gap", where)
}

func moment(value any, where string) (string, error) {
	parsed, aware, err := pytime.Parse(strings.ReplaceAll(pytext.Str(value), "Z", "+00:00"))
	if err != nil {
		return "", refused("%s is not a moment: give YYYY-MM-DD or an ISO date and time", where)
	}
	if text, is := value.(string); is {
		return text, nil
	}
	if aware {
		return pytime.ISO(parsed), nil
	}
	return pytime.ISONaive(parsed), nil
}
