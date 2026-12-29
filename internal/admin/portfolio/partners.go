package portfolio

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// LeastCommon is how many sessions a candidate shares with the base, or it is not ranked.
	LeastCommon = 15
	earlier     = 0.6 // of the common sessions: those that rank, the later ones are only shown
	leastLost   = 5   // sessions the base lost among the earlier ones, to rank on them
	leastCause  = 10  // sessions of a cause, to keep the later of them apart
)

// Candidate is a configuration that might complement a base.
type Candidate struct {
	*Member
	// Strategy is what it runs but for its inputs, "" for what has none; Inputs are those, by their id.
	Strategy string
	Inputs   *pyjson.Object
	// About is what the answer says of it beyond its results.
	About *pyjson.Object
}

// Search looks for what complements a base.
type Search struct {
	Base       *Candidate
	Candidates []*Candidate
	// Sessions are those of a cause, on which alone the candidates are then ranked; nil for those the base did not win.
	Sessions []string
	Kinds    *pyjson.Object
	Locked   func(day string) bool
}

type ranked struct {
	*Candidate
	days    []string
	asked   []string // the sessions it is ranked on, the later ones left out
	later   []string
	value   float64 // the mean result on those asked
	tooFew  bool
	copied  Copies
	grouped []*pyjson.Object
}

// Object ranks the candidates by what they made of the sessions that the base did not win, or of a cause's. Those that take
// the base's own trades are set apart, and those that take one another's are put under the one that was tested the most.
func (s *Search) Object() *pyjson.Object {
	copiesOfBase, short := []*pyjson.Object{}, 0
	var found []*ranked
	for _, candidate := range s.Candidates {
		if candidate.ID == s.Base.ID {
			continue
		}
		one := s.rank(candidate)
		if one == nil {
			short++
			continue
		}
		if one.copied.Near() {
			copiesOfBase = append(copiesOfBase, pyjson.Obj("configuration", one.ID, "name", one.Name, "share_percent", *one.copied.Share))
			continue
		}
		found = append(found, one)
	}
	leaders := grouped(found)
	slices.SortStableFunc(leaders, func(a, b *ranked) int {
		if a.tooFew != b.tooFew {
			if a.tooFew {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(b.value, a.value), cmp.Compare(len(b.days), len(a.days)), cmp.Compare(a.ID, b.ID))
	})
	rows := make([]*pyjson.Object, len(leaders))
	winners := 0
	for i, one := range leaders {
		rows[i] = s.row(one)
		if won(one.value) {
			winners++
		}
	}
	answer := pyjson.Obj("base", pyjson.Obj("configuration", s.Base.ID, "name", s.Base.Name, "about", s.Base.About), "on", s.on(),
		"screened", len(found)+len(copiesOfBase), "too_short", short, "least_common", LeastCommon, "rows", rows, "copies_of_base", copiesOfBase,
		"nobody", len(leaders) > 0 && winners == 0, "by_kind", s.byKind(leaders))
	return answer
}

// on is what the candidates are ranked on.
func (s *Search) on() *pyjson.Object {
	days := s.of(s.base())
	kept, all := s.split(days)
	return pyjson.Obj("cause", s.Sessions != nil, "sessions", len(days), "earlier", len(kept), "hypothesis_only", s.Sessions != nil && all,
		"too_few", s.Sessions == nil && s.lostOn(kept) < leastLost)
}

func (s *Search) base() []string { return s.kept(common(s.Base.Member)) }

func (s *Search) kept(days []string) []string {
	if s.Locked == nil {
		return days
	}
	return slices.DeleteFunc(days, s.Locked)
}

// of are the sessions of these that a complement is asked for: a cause's, or those the base lost or made nothing of.
func (s *Search) of(days []string) []string {
	return slices.DeleteFunc(slices.Clone(days), func(day string) bool {
		if s.Sessions != nil {
			return !slices.Contains(s.Sessions, day)
		}
		return won(s.Base.Days[day].Made)
	})
}

// split keeps the later of some sessions apart, but for too few of a cause: those are read whole, and prove nothing.
func (s *Search) split(days []string) (kept []string, all bool) {
	if s.Sessions != nil && len(days) < leastCause {
		return days, true
	}
	return days[:int(math.Ceil(float64(len(days))*earlier))], false
}

func (s *Search) lostOn(days []string) int {
	count := 0
	for _, day := range days {
		if lost(s.Base.Days[day].Made) {
			count++
		}
	}
	return count
}

// rank is nil for a candidate with too few sessions in common.
func (s *Search) rank(candidate *Candidate) *ranked {
	days := s.kept(common(s.Base.Member, candidate.Member))
	if len(days) < LeastCommon {
		return nil
	}
	found := &ranked{Candidate: candidate, days: days, copied: copies(s.Base.Member, candidate.Member, days)}
	if s.Sessions != nil {
		of := s.of(days)
		kept, _ := s.split(of)
		found.asked, found.later = kept, of[len(kept):]
		found.tooFew = len(kept) == 0
	} else {
		cut := int(math.Ceil(float64(len(days)) * earlier))
		found.asked, found.later = s.of(days[:cut]), s.of(days[cut:])
		found.tooFew = s.lostOn(found.asked) < leastLost
	}
	if len(found.asked) > 0 {
		found.value = pynum.FMean(candidate.made(found.asked))
	}
	return found
}

// neighbours says that two candidates run the same script and differ by one input at most.
func neighbours(a, b *Candidate) bool {
	if a.Strategy == "" || a.Strategy != b.Strategy || a.Inputs == nil || b.Inputs == nil {
		return false
	}
	differ := 0
	for name, value := range a.Inputs.All() {
		if !b.Inputs.Has(name) || !pyjson.Equal(value, b.Inputs.Get(name)) {
			differ++
		}
	}
	for name := range b.Inputs.Keys() {
		if !a.Inputs.Has(name) {
			differ++
		}
	}
	return differ == 1
}

// grouped puts each candidate that copies another, or stands one input away from it, under the one that was tested the most.
func grouped(found []*ranked) []*ranked {
	ordered := slices.Clone(found)
	slices.SortStableFunc(ordered, func(a, b *ranked) int {
		return cmp.Or(cmp.Compare(len(b.days), len(a.days)), cmp.Compare(b.trades(b.days), a.trades(a.days)), cmp.Compare(a.ID, b.ID))
	})
	leaders := []*ranked{}
	for _, one := range ordered {
		leader := slices.IndexFunc(leaders, func(held *ranked) bool { return neighbours(held.Candidate, one.Candidate) || held.copiedBy(one) })
		if leader < 0 {
			leaders = append(leaders, one)
			continue
		}
		why := "entries"
		if neighbours(leaders[leader].Candidate, one.Candidate) {
			why = "input"
		}
		leaders[leader].grouped = append(leaders[leader].grouped, pyjson.Obj("configuration", one.ID, "name", one.Name, "why", why))
	}
	return leaders
}

func (r *ranked) copiedBy(other *ranked) bool {
	days := common(r.Member, other.Member)
	return len(days) > 0 && copies(r.Member, other.Member, days).Near()
}

// half is what sessions come to with the base alone, and with half of the account on the candidate.
func (s *Search) half(of *ranked, days []string) *pyjson.Object {
	base := s.Base.made(days)
	shared := make([]float64, len(days))
	for i, made := range of.made(days) {
		shared[i] = (base[i] + made) / 2
	}
	return pyjson.Obj("sessions", len(days), "base", standing(base).Object(), "half", standing(shared).Object(), "alone", standing(of.made(days)).Object())
}

// on is what a candidate made of some of the sessions asked for.
func (r *ranked) on(days []string) *pyjson.Object {
	made := r.made(days)
	found := standing(made)
	var mean any
	idle := 0
	if len(days) > 0 {
		mean = pynum.Round(pynum.FMean(made), 3)
	}
	for _, day := range days {
		if len(r.Days[day].Deals) == 0 {
			idle++
		}
	}
	return pyjson.Obj("sessions", len(days), "mean", mean, "won", found.Won, "lost", found.Lost, "idle", idle)
}

func (s *Search) row(one *ranked) *pyjson.Object {
	cut := int(math.Ceil(float64(len(one.days)) * earlier))
	if one.grouped == nil {
		one.grouped = []*pyjson.Object{}
	}
	return pyjson.Obj("configuration", one.ID, "name", one.Name, "about", one.About, "common", len(one.days),
		"first", one.days[0], "last", one.days[len(one.days)-1], "too_few", one.tooFew,
		"earlier", one.on(one.asked), "later", one.on(one.later),
		"correlation", pyjson.OrNull(correlation(s.Base.made(one.days), one.made(one.days))), "copies", one.copied.object(),
		"earlier_half", s.half(one, one.days[:cut]), "later_half", s.half(one, one.days[cut:]), "near", one.grouped)
}

// byKind says, for each kind of session that the base did not win, how many candidates came out ahead: none is what no
// portfolio of these would mend.
func (s *Search) byKind(leaders []*ranked) []*pyjson.Object {
	found := []*pyjson.Object{}
	typed := s.Kinds.In("days")
	for _, kind := range daykind.Shapes {
		days := slices.DeleteFunc(s.of(s.base()), func(day string) bool { return typed.In(day).Text("shape") != kind })
		if len(days) == 0 {
			continue
		}
		ahead, best, most := 0, any(nil), 0.0
		for _, one := range leaders {
			its := slices.DeleteFunc(slices.Clone(days), func(day string) bool { return one.Days[day] == nil })
			if len(its) == 0 {
				continue
			}
			if mean := pynum.FMean(one.made(its)); won(mean) {
				ahead++
				if best == nil || mean > most {
					best, most = one.ID, mean
				}
			}
		}
		found = append(found, pyjson.Obj("kind", kind, "sessions", len(days), "ahead", ahead, "of", len(leaders), "best", best))
	}
	return found
}

// StrategyOf is what a Pine run's strategy is but for its inputs, and those; "" and nil for a run of anything else.
func StrategyOf(request *pyjson.Object) (strategy string, inputs *pyjson.Object) {
	rule := request.In("source").In("rule")
	script := rule.In("script")
	if script == nil {
		return "", nil
	}
	inputs = &pyjson.Object{}
	for _, input := range rule.Objects("inputs") {
		inputs.Set(pytext.Str(input.Get("id")), input.Get("value"))
	}
	parts := []any{script.Get("id"), script.Get("version"), rule.Get("asset"), rule.Get("side"), rule.Get("bars"), rule.Get("alerts")}
	return string(pyjson.MustMarshal(parts, pyjson.Style{Compact: true, SortKeys: true})), inputs
}
