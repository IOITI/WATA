package daykind

import (
	"math/big"
	"slices"
	"strconv"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// What a session is told early by: its size, its shape and the way it goes.
var dimensions = []string{"size", "shape", "direction"}

var endingsOf = map[string][]string{"size": Sizes, "shape": Shapes, "direction": {"up", "down"}}

// endedBy is what of a session's end answers a look: a direction looked early is judged on the rest of the session.
func endedBy(dimension string) string {
	if dimension == "direction" {
		return "rest"
	}
	return dimension
}

const (
	leastBefore  = 10
	leastAlike   = 3
	leastGuesses = 30
	alpha        = 0.05
)

func wayOf(change any) any {
	x, is := pyjson.Real(change)
	switch {
	case !is || x == 0:
		return nil
	case x > 0:
		return "up"
	}
	return "down"
}

func cutOf(features *pyjson.Object, minutes int) *pyjson.Object {
	cut := features.In("early").In(strconv.Itoa(minutes))
	if cut.Get("range_percent") == nil || !cut.Has("open") {
		return nil
	}
	return cut
}

func restOf(features, cut *pyjson.Object) any {
	end, is := pyjson.Number(features.Get("close"))
	at, also := pyjson.Number(cut.Get("close"))
	if !is || !also {
		return nil
	}
	return wayOf(end - at)
}

// Pair is a session as it looked after its first minutes and as it ended.
type Pair struct {
	Day string
	// Look is nil when the minutes could not be typed; Final when the session could not.
	Look, Final *pyjson.Object
	Borrowed    bool
}

// Looks types the first minutes of each row against the first minutes of those before it.
func Looks(rows []*pyjson.Object, minutes int, thresholds *pyjson.Object, minCoverage float64) []Pair {
	var earlier []Earlier
	found := make([]Pair, 0, len(rows))
	for _, row := range rows {
		features := row.In("features")
		cut := cutOf(features, minutes)
		pair := Pair{Day: row.Text("day"), Borrowed: pyjson.Truthy(row.Get("borrowed"))}
		if cut != nil && row.Get("us") != USClosed && Complete(cut, minCoverage) {
			context := withContext(cut, earlier, thresholds)
			if context.Get("relative_range") != nil {
				kind := classify(cut, context, thresholds)
				pair.Look = pyjson.Obj("shape", kind.Get("shape"), "size", kind.Get("size"),
					"direction", wayOf(cut.Get("change_percent")), "range_percent", cut.Get("range_percent"),
					"relative_range", context.Get("relative_range"),
					"median_range_percent", context.Get("median_range_percent"),
					"change_percent", cut.Get("change_percent"), "reversals", context.Get("reversals"),
					"sessions_before", context.Get("sessions_before"))
			}
			if row.Get("us") == USOpenDay {
				earlier = append(earlier, Earlier{Range: at(cut, "range_percent")})
			}
		}
		if kind, is := row.Get("type").(*pyjson.Object); is && kind.Len() > 0 {
			pair.Final = pyjson.Obj("shape", kind.Get("shape"), "size", kind.Get("size"),
				"direction", wayOf(features.Get("change_percent")), "rest", restOf(features, cut))
		}
		found = append(found, pair)
	}
	return found
}

// most is the ending counted the most often, the first of the order among equals; nil when none was.
func most(counts map[string]int, order []string) any {
	top := 0
	for _, n := range counts {
		top = max(top, n)
	}
	for _, label := range order {
		if top > 0 && counts[label] == top {
			return label
		}
	}
	return nil
}

// endings is how the sessions that looked like one ended, the day left out.
func endings(pairs []Pair, look *pyjson.Object, leave string) *pyjson.Object {
	found := &pyjson.Object{}
	for _, dimension := range dimensions {
		looked := look.Get(dimension)
		if looked == nil {
			continue
		}
		counts, sessions := map[string]int{}, 0
		for _, pair := range pairs {
			if pair.Day != leave && pair.Look != nil && pair.Final != nil && pyjson.Equal(pair.Look.Get(dimension), looked) {
				if ended, is := pair.Final.Get(endedBy(dimension)).(string); is {
					counts[ended]++
					sessions++
				}
			}
		}
		ended := &pyjson.Object{}
		for _, ending := range endingsOf[dimension] {
			ended.Set(ending, counts[ending])
		}
		mostSaid, mostCount := most(counts, endingsOf[dimension]), 0
		if label, is := mostSaid.(string); is {
			mostCount = counts[label]
		}
		found.Set(dimension, pyjson.Obj("looked", looked, "sessions", sessions, "ended", ended,
			"most", mostSaid, "most_count", mostCount))
	}
	return found
}

// SignTest is the chance of a split at least as uneven as better against worse, were the two as likely.
func SignTest(better, worse int) float64 {
	n := better + worse
	if n == 0 {
		return 1
	}
	tail, one := new(big.Int), big.NewInt(1)
	for place := 0; place <= min(better, worse); place++ {
		if place > 0 {
			one.Mul(one, big.NewInt(int64(n-place+1)))
			one.Quo(one, big.NewInt(int64(place)))
		}
		tail.Add(tail, one)
	}
	share, _ := new(big.Rat).SetFrac(tail, new(big.Int).Lsh(big.NewInt(1), uint(n))).Float64()
	return min(1.0, 2*share)
}

// skill judges the guesses of one dimension, each from the sessions before it, against always saying the usual ending.
func skill(pairs []Pair, dimension string) *pyjson.Object {
	order := endingsOf[dimension]
	usualCounts, alike, alikeTotal := map[string]int{}, map[string]map[string]int{}, map[string]int{}
	seen, guesses, right, usualRight, better, worse := 0, 0, 0, 0, 0, 0
	for _, pair := range pairs {
		early, is := pair.Look.Get(dimension).(string)
		final, also := pair.Final.Get(endedBy(dimension)).(string)
		if !is || !also {
			continue
		}
		if seen >= leastBefore {
			usual := most(usualCounts, order)
			guess := usual
			if alikeTotal[early] >= leastAlike {
				guess = most(alike[early], order)
			}
			hit, usualHit := guess == final, usual == final
			guesses++
			if hit {
				right++
			}
			if usualHit {
				usualRight++
			}
			if hit && !usualHit {
				better++
			}
			if usualHit && !hit {
				worse++
			}
		}
		seen++
		usualCounts[final]++
		if alike[early] == nil {
			alike[early] = map[string]int{}
		}
		alike[early][final]++
		alikeTotal[early]++
	}
	chance := SignTest(better, worse)
	verdict := "no_better"
	switch {
	case guesses < leastGuesses:
		verdict = "too_few"
	case chance < alpha && better > worse:
		verdict = "better"
	case chance < alpha && worse > better:
		verdict = "worse"
	}
	return pyjson.Obj("guesses", guesses, "right", right, "usual_right", usualRight, "better", better, "worse", worse,
		"p", pynum.Round(chance, 4), "least", leastGuesses, "verdict", verdict)
}

// Skills judge what the first minutes were worth in each dimension.
func Skills(pairs []Pair) *pyjson.Object {
	said := &pyjson.Object{}
	for _, dimension := range dimensions {
		said.Set(dimension, skill(pairs, dimension))
	}
	return said
}

// EarlyOf is what was known of a day after its first minutes, the shortest first. pairs and skills are by the minutes;
// skills may hold none.
func EarlyOf(pairs map[int][]Pair, day string, skills map[int]*pyjson.Object) []*pyjson.Object {
	found := []*pyjson.Object{}
	minutes := make([]int, 0, len(pairs))
	for m := range pairs {
		minutes = append(minutes, m)
	}
	slices.Sort(minutes)
	for _, m := range minutes {
		of := pairs[m]
		i := slices.IndexFunc(of, func(p Pair) bool { return p.Day == day })
		if i < 0 || of[i].Look == nil {
			continue
		}
		own, sessions, borrowed := of[i], 0, 0
		for _, pair := range of {
			if pair.Day != day && pair.Look != nil && pair.Final != nil {
				sessions++
				if pair.Borrowed {
					borrowed++
				}
			}
		}
		judged := skills[m]
		if judged == nil || judged.Len() == 0 {
			judged = Skills(of)
		}
		var final any
		if own.Final != nil {
			final = own.Final
		}
		found = append(found, pyjson.Obj("minutes", m, "look", own.Look, "final", final, "sessions", sessions,
			"borrowed", borrowed, "endings", endings(of, own.Look, day), "skill", judged))
	}
	return found
}
