package experiments

import (
	"math"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

func repr(text string) string { return pytext.Repr(text) }

func normalFamily(name string) string {
	return strings.Trim(notInFamily.ReplaceAllString(pytext.Lower(name), "-"), "-")
}

// CloseFamily is an existing family a new name looks like a misspelling of (the same once its case and separators are
// left aside, or nearly the same), "" when it is one of them or like none. A family spelt twice would start its trials
// again at nothing, and its sweeps would be corrected for fewer than were tried.
func CloseFamily(family string, families []string) string {
	if family != "" && slices.Contains(families, family) {
		return ""
	}
	wanted := normalFamily(family)
	best, score := "", 0.0
	for _, name := range families {
		if name == "" {
			continue
		}
		if normalFamily(name) == wanted {
			return name
		}
		if ratio := pytext.Alike(wanted, normalFamily(name)); ratio > score {
			best, score = name, ratio
		}
	}
	if score >= similarFamily {
		return best
	}
	return ""
}

// CheckedDays are the days an idea came from: distinct days of the past (today counts), in order, as ISO dates. days
// is nil or a list.
func CheckedDays(days any, today pytime.Date) ([]string, error) {
	if days == nil {
		return nil, nil
	}
	list, is := days.([]any)
	if !is {
		return nil, refuse("The days an idea came from are a list of days")
	}
	found := map[pytime.Date]bool{}
	for _, value := range list {
		day, isDay := value.(pytime.Date)
		if !isDay {
			var err error
			if day, err = pytime.ParseDate(pytext.Str(value)); err != nil {
				return nil, refuse("%s is not a day (YYYY-MM-DD)", pytext.ReprOf(value))
			}
		}
		if day.After(today) {
			return nil, refuse("%s is still to come: an idea comes from days already seen", day)
		}
		found[day] = true
	}
	if len(found) > maxMotivatingDays {
		return nil, refuse("%d days at most: name the days the idea came from, not a period", maxMotivatingDays)
	}
	ordered := make([]pytime.Date, 0, len(found))
	for day := range found {
		ordered = append(ordered, day)
	}
	slices.SortFunc(ordered, pytime.Date.Compare)
	written := make([]string, len(ordered))
	for i, day := range ordered {
		written[i] = day.String()
	}
	return written, nil
}

// Criterion is a figure an experiment bounds before any run.
type Criterion struct {
	Figure, Bound string
	Value         any // int64 or float64, as it was given
}

// Object is the criterion as it is written.
func (c Criterion) Object() *pyjson.Object {
	return pyjson.Obj("figure", c.Figure, "bound", c.Bound, "value", c.Value)
}

// CheckedCriteria checks the shape of what an experiment sets itself before any run: criteria is nil or a list of
// {figure, bound, value}. Which figures there are is the caller's.
func CheckedCriteria(criteria any) ([]Criterion, error) {
	if criteria == nil {
		return nil, nil
	}
	list, is := criteria.([]any)
	if !is {
		return nil, refuse("Criteria are a list of {figure, bound, value}")
	}
	if len(list) > maxCriteria {
		return nil, refuse("%d criteria at most", maxCriteria)
	}
	var found []Criterion
	for _, entry := range list {
		criterion, is := entry.(*pyjson.Object)
		if is {
			for key := range criterion.Keys() {
				is = is && (key == "figure" || key == "bound" || key == "value")
			}
		}
		if !is {
			return nil, refuse("A criterion is {figure, bound, value}")
		}
		figure, named := criterion.Get("figure").(string)
		if !named || !criterionFigure.MatchString(figure) {
			return nil, refuse("%s is not a figure's name", pytext.ReprOf(criterion.Get("figure")))
		}
		bound, _ := criterion.Get("bound").(string)
		if bound != AtLeast && bound != AtMost {
			return nil, refuse("A criterion's bound is %s or %s", AtLeast, AtMost)
		}
		value := criterion.Get("value")
		if x, is := pyjson.Number(value); !is || math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, refuse("The value of %s is a number", figure)
		}
		found = append(found, Criterion{figure, bound, value})
	}
	return found, nil
}
