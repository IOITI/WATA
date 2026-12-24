package daykind

import (
	"cmp"
	"math"
	"slices"
	"sort"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Two sessions are compared on what a window measured whole, or on what was known some minutes into it.
const (
	Whole = "whole"
	Start = "start"
)

type group struct {
	name  string
	names []string
}

var groups = map[string][]group{
	Whole: {
		{"size", []string{"range_percent", "relative_range", "volatility_percent"}},
		{"straightness", []string{"efficiency_walk", "body_share"}},
		{"direction", []string{"change_percent", "close_location", "above_average_share"}},
		{"choppiness", []string{"reversals", "average_crosses"}},
		{"timing", []string{"high_fraction", "low_fraction", "first_hour_share"}},
		{"gap", []string{"gap_percent"}},
		{"activity", []string{"relative_activity"}},
	},
	Start: {
		{"gap", []string{"gap_percent"}},
		{"before", []string{"before_relative_range"}},
		{"size", []string{"range_percent", "relative_range"}},
		{"straightness", []string{"efficiency_walk", "body_share"}},
		{"direction", []string{"change_percent", "close_location"}},
		{"choppiness", []string{"reversals", "average_crosses"}},
		{"timing", []string{"high_fraction", "low_fraction"}},
	},
}

const (
	clip          = 3.0
	leastGroups   = 3
	leastSessions = 10
	// Twins are how many of the closest sessions are said.
	Twins  = 5
	shared = 0.6
	differ = 1.5
)

func figure(value any) (float64, bool) {
	x, is := pyjson.Number(value)
	return x, is && !math.IsNaN(x) && !math.IsInf(x, 0)
}

// WholeFigures are the figures of a typed row, nil for one without a type.
func WholeFigures(row *pyjson.Object) *pyjson.Object {
	if !pyjson.Truthy(row.Get("type")) || !pyjson.Truthy(row.Get("features")) {
		return nil
	}
	figures := &pyjson.Object{}
	for i, value := range Vector(row) {
		figures.Set(VectorKeys[i], value)
	}
	if pyjson.Truthy(row.Get("borrowed")) {
		figures.Set("relative_activity", nil)
	}
	return figures
}

// StartFigures are each day's figures as they stood after its first minutes.
func StartFigures(rows []*pyjson.Object, pairs []Pair, minutes int) map[string]*pyjson.Object {
	looked := map[string]*pyjson.Object{}
	for _, pair := range pairs {
		looked[pair.Day] = pair.Look
	}
	found := map[string]*pyjson.Object{}
	var before any
	for _, row := range rows {
		cut := row.In("features").In("early").In(pynum.General(float64(minutes), 6))
		look := looked[row.Text("day")]
		if cut.Len() > 0 && look.Len() > 0 {
			length := float64(minutes)
			if pyjson.Truthy(cut.Get("minutes")) {
				length = at(cut, "minutes")
			}
			length = max(1, length)
			fraction := func(key string) any {
				if x, is := pyjson.Real(cut.Get(key)); is {
					return x / length
				}
				return nil
			}
			found[row.Text("day")] = pyjson.Obj("gap_percent", cut.Get("gap_percent"), "before_relative_range", before,
				"range_percent", cut.Get("range_percent"), "relative_range", look.Get("relative_range"),
				"efficiency_walk", cut.Get("efficiency_walk"), "body_share", cut.Get("body_share"),
				"change_percent", cut.Get("change_percent"), "close_location", cut.Get("close_location"),
				"reversals", look.Get("reversals"), "average_crosses", cut.Get("average_crosses"),
				"high_fraction", fraction("high_minute"), "low_fraction", fraction("low_minute"))
		}
		if pyjson.Truthy(row.Get("type")) {
			before = row.In("context").Get("relative_range")
		}
	}
	return found
}

type scale struct{ middle, spread float64 }

func scaleOf(values []float64) (scale, bool) {
	if len(values) < 2 {
		return scale{}, false
	}
	middle := pynum.Median(values)
	away := make([]float64, len(values))
	for i, value := range values {
		away[i] = math.Abs(value - middle)
	}
	spread := float64(1.4826 * pynum.Median(away))
	if spread <= 0 {
		ordered := slices.Sorted(slices.Values(values))
		quarter := len(ordered) / 4
		spread = (ordered[len(ordered)-1-quarter] - ordered[quarter]) / 1.349
	}
	if spread <= 0 {
		spread = pynum.PStdev(values)
	}
	return scale{middle, spread}, spread > 0
}

// Figures are the figures of a day that is compared.
type Figures struct {
	Day     string
	Figures *pyjson.Object // nil for a day with none
}

// Prepared are the sessions of one way of comparing them, each figure scaled by how they spread.
type Prepared struct {
	way    string
	scales map[string]scale
	days   []string
	// Scored are the days that have figures, each figure in its spreads from the middle, clipped.
	Scored map[string]map[string]float64
	pairs  []float64 // the distances between every two of them, sorted
}

func (p *Prepared) scoredOf(figures *pyjson.Object) map[string]float64 {
	scores := map[string]float64{}
	for name, s := range p.scales {
		if value, is := figure(figures.Get(name)); is {
			scores[name] = max(-clip, min(clip, (value-s.middle)/s.spread))
		}
	}
	return scores
}

// Prepare scales the sessions compared one way, Whole or Start.
func Prepare(sessions []Figures, way string) *Prepared {
	p := &Prepared{way: way, scales: map[string]scale{}, Scored: map[string]map[string]float64{}}
	var known []Figures
	for _, s := range sessions {
		if s.Figures.Len() > 0 {
			known = append(known, s)
		}
	}
	for _, g := range groups[way] {
		for _, name := range g.names {
			var values []float64
			for _, s := range known {
				if value, is := figure(s.Figures.Get(name)); is {
					values = append(values, value)
				}
			}
			if found, is := scaleOf(values); is {
				p.scales[name] = found
			}
		}
	}
	for _, s := range known {
		if _, there := p.Scored[s.Day]; !there {
			p.days = append(p.days, s.Day)
		}
		p.Scored[s.Day] = p.scoredOf(s.Figures)
	}
	for place, first := range p.days {
		for _, second := range p.days[place+1:] {
			if found, _, is := p.distance(p.Scored[first], p.Scored[second]); is {
				p.pairs = append(p.pairs, found)
			}
		}
	}
	slices.Sort(p.pairs)
	return p
}

type apartness struct {
	group string
	value float64
}

// distance is how far apart two sessions are, and in each group of figures; false with too few groups to tell.
func (p *Prepared) distance(first, second map[string]float64) (float64, []apartness, bool) {
	of := groups[p.way]
	apart := make([]apartness, 0, len(of))
	for _, g := range of {
		var squares []float64
		for _, name := range g.names {
			x, is := first[name]
			y, also := second[name]
			if is && also {
				squares = append(squares, pynum.Pow(x-y, 2))
			}
		}
		if len(squares) > 0 {
			apart = append(apart, apartness{g.name, math.Sqrt(pynum.FMean(squares))})
		}
	}
	if len(apart) < min(leastGroups, len(of)) {
		return 0, apart, false
	}
	squares := make([]float64, len(apart))
	for i, a := range apart {
		squares[i] = float64(a.value * a.value)
	}
	return math.Sqrt(pynum.FMean(squares)), apart, true
}

// Nearest are the sessions closest to a day. figures, when not nil, are the day's own, for one the sessions do not
// hold.
func (p *Prepared) Nearest(day string, figures *pyjson.Object) *pyjson.Object {
	own := p.Scored[day]
	if figures != nil {
		own = p.scoredOf(figures)
	}
	enough := len(p.days) >= leastSessions
	twins := []*pyjson.Object{}
	answer := pyjson.Obj("way", p.way, "twins", twins, "compared", 0, "nearest", nil, "enough", enough)
	if own == nil || !enough {
		return answer
	}
	type found struct {
		distance float64
		day      string
		said     *pyjson.Object
		close    bool
	}
	var all []found
	for _, other := range p.days {
		if other == day {
			continue
		}
		apart, byGroup, is := p.distance(own, p.Scored[other])
		if !is {
			continue
		}
		var standing, closeness any
		if len(p.pairs) > 0 {
			place := sort.Search(len(p.pairs), func(i int) bool { return p.pairs[i] > apart })
			share := float64(place) / float64(len(p.pairs))
			standing = pynum.Round(share, 4)
			switch {
			case share <= 0.05:
				closeness = "very_alike"
			case share <= 0.2:
				closeness = "alike"
			case share <= 0.5:
				closeness = "loosely_alike"
			}
		}
		shares, differs := []string{}, []string{}
		sorted := slices.Clone(byGroup)
		slices.SortStableFunc(sorted, func(a, b apartness) int { return cmp.Compare(a.value, b.value) })
		for _, a := range sorted {
			if a.value <= shared {
				shares = append(shares, a.group)
			}
		}
		slices.SortStableFunc(byGroup, func(a, b apartness) int { return cmp.Compare(b.value, a.value) })
		for _, a := range byGroup {
			if a.value >= differ {
				differs = append(differs, a.group)
			}
		}
		rounded := pynum.Round(apart, 3)
		all = append(all, found{rounded, other, pyjson.Obj("day", other, "distance", rounded, "standing", standing,
			"closeness", closeness, "shares", shares, "differs", differs), closeness != nil})
	}
	slices.SortStableFunc(all, func(a, b found) int {
		return cmp.Or(cmp.Compare(a.distance, b.distance), cmp.Compare(a.day, b.day))
	})
	for _, f := range all {
		if f.close && len(twins) < Twins {
			twins = append(twins, f.said)
		}
	}
	if len(all) > 0 {
		answer.Set("nearest", all[0].said)
	}
	return answer.Set("twins", twins).Set("compared", len(all))
}
