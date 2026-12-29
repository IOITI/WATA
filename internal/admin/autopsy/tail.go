package autopsy

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/rules"
)

// A day's caps (a target that sells everything, no entry above a level, none under a loss, the breakers, a cooldown, a
// number of entries) shape a day's trades: a run that buys once and stops at +3 % shows 21 days out of 21 positive
// while its entries have no edge. The run beside its twin made without them, each against its random entries, tells the
// two apart. The twin's days drawn whole and put under the run's rules give the tail: a model, days drawn as if
// independent and a refused trade changing nothing of those after it.

const (
	tailDraws = 10_000
	// Whether a trade's best point came before the day's target is not known, so the target is replayed two ways: with
	// each trade's best point first, and on the results alone.
	bestFirst, resultsOnly = "best_first", "results"
)

var tailLevels = []float64{-5, -10, -25}

type dayTrade struct {
	result, best   float64
	opened, closed *float64
}

func momentOrNil(value any) *float64 {
	at, ok := moment(value)
	if !ok {
		return nil
	}
	return &at
}

// bestOf is the best that a trade could have made whole: of one sold in two parts, what its first made and its rest at its
// best.
func bestOf(trade *pyjson.Object) float64 {
	best := real(trade.Get("max_performance_percent"))
	parts, units := trade.Objects("parts"), real(trade.Get("units"))
	if len(parts) == 0 || units == 0 {
		return best
	}
	first := real(parts[0].Get("units")) / units
	return first*real(parts[0].Get("performance_percent")) + (1-first)*best
}

// daySequences are a run's tested days, each its trades in the order they were opened.
func daySequences(runDays, trades []*pyjson.Object) [][]dayTrade {
	var tested []string
	of := map[string][]dayTrade{}
	for _, day := range runDays {
		if day.Get("status") == "tested" {
			name, _ := day.Get("day").(string)
			tested = append(tested, name)
			of[name] = []dayTrade{}
		}
	}
	for _, trade := range trades {
		name, _ := trade.Get("day").(string)
		result := trade.Get("performance_percent")
		if _, is := of[name]; !is || result == nil {
			continue
		}
		of[name] = append(of[name], dayTrade{real(result), bestOf(trade),
			momentOrNil(object(trade.Get("entry")).Get("decided_at")), momentOrNil(object(trade.Get("exit")).Get("filled_at"))})
	}
	opened := func(t dayTrade) float64 {
		if t.opened == nil {
			return 0
		}
		return *t.opened
	}
	sequences := make([][]dayTrade, len(tested))
	for i, name := range tested {
		sequences[i] = slices.Clone(of[name])
		slices.SortStableFunc(sequences[i], func(a, b dayTrade) int { return cmp.Compare(opened(a), opened(b)) })
	}
	return sequences
}

// dayRules are the caps of a run's day.
type dayRules struct {
	target, noEntryAbove, maxLoss, cooldown, maxTrades float64
	breakers                                           rules.DayBreakers
	limit                                              rules.DayLimit
}

func dayRulesOf(s *settings.Settings) dayRules {
	return dayRules{
		target: s.DayTarget.Float(), noEntryAbove: s.NoEntryAbove.Float(), maxLoss: s.MaxDayLoss.Float(),
		cooldown: s.CooldownMinutes.Float(), maxTrades: s.MaxTrades.Float(),
		breakers: rules.DayBreakers{MaxLosses: int(math.Ceil(s.MaxLosses.Float())), MaxDrawdown: s.MaxDayDrawdown.Float()},
		limit:    rules.DayLimit{On: s.SizeToDayLoss, MaxLoss: s.MaxDayLoss, StopLoss: s.StopLoss, Overshoot: s.StopOvershoot.Float()},
	}
}

// replay puts a day's trades under the run's day rules, in the order the trader refuses entries: the day's result in
// percent, and whether it ended at its target. done is room for the day's results.
//
// With orders sized to what the day may lose, its result is the account's, each trade weighing what its order was given; the
// rules go on counting the trades one after the other.
func replay(day []dayTrade, r *dayRules, bound string, done []float64) (float64, bool) {
	done = done[:0]
	account, share := 1.0, 1.0
	made := func(last float64) float64 {
		if !r.limit.On {
			return rules.Compounded(append(done, last))
		}
		return pynum.Round((account*(1+share*last/100)-1)*100, 2)
	}
	var lastLoss *float64
	entries := 0
	for _, trade := range day {
		level := rules.Compounded(done)
		if level >= r.noEntryAbove || level <= r.maxLoss {
			break
		}
		if r.cooldown > 0 && lastLoss != nil && trade.opened != nil && *trade.opened < *lastLoss+float64(r.cooldown*60) {
			continue
		}
		if r.maxTrades > 0 && float64(entries) >= r.maxTrades {
			break
		}
		if r.breakers.On() {
			if name, _ := r.breakers.Refusal(done); name != "" {
				break
			}
		}
		if r.limit.On {
			if share = r.limit.Share(account, 1); share == 0 {
				break
			}
		}
		entries++
		if bound == bestFirst && rules.Compounded(append(done, trade.best)) >= r.target {
			// Its best point came first: everything is sold once the day would reach its target.
			needed := ((1+r.target/100)/(1+level/100) - 1) * 100
			return pynum.Round(made(needed), 2), true
		}
		after := made(trade.result)
		done = append(done, trade.result)
		account *= 1 + share*trade.result/100
		if trade.result < 0 {
			lastLoss = trade.closed
		}
		if rules.Compounded(done) >= r.target {
			return after, true
		}
	}
	if r.limit.On {
		return pynum.Round((account-1)*100, 2), false
	}
	return rules.Compounded(done), false
}

// figures says how days ended; atTarget is nil when it is not known.
func figures(results []float64, atTarget *int) *pyjson.Object {
	ordered := slices.Clone(results)
	slices.SortStableFunc(ordered, cmp.Compare)
	count := len(ordered)
	share := func(of, digits int) any {
		if count == 0 {
			return nil
		}
		return pynum.Round(float64(of)/float64(count)*100, digits)
	}
	quantile := func(at float64) any {
		if count == 0 {
			return nil
		}
		return pynum.Round(ordered[min(count-1, max(0, int(pynum.RoundInt(at*float64(count-1)))))], 2)
	}
	under := func(test func(float64) bool) int {
		n := 0
		for _, value := range ordered {
			if test(value) {
				n++
			}
		}
		return n
	}
	levels := pyjson.Obj()
	for _, level := range tailLevels {
		levels.Set(pynum.General(level, 6), share(under(func(v float64) bool { return v <= level }), 2))
	}
	var worst, reached any
	if count > 0 {
		worst = pynum.Round(ordered[0], 2)
		if atTarget != nil {
			reached = share(*atTarget, 1)
		}
	}
	return pyjson.Obj("days", count, "losing_share", share(under(func(v float64) bool { return v < 0 }), 1),
		"at_or_under", levels, "p1", quantile(0.01), "p5", quantile(0.05), "median", quantile(0.5), "worst", worst,
		"at_target_share", reached)
}

// Tail replays the run's day rules on its twin's days drawn whole, both ways, beside the run's own days, which ended at
// their target when one of their trades was sold for it (known only with runTrades, nil without).
func Tail(runDays, twinDays, twinTrades []*pyjson.Object, s *settings.Settings, seed int64, runTrades []*pyjson.Object) *pyjson.Object {
	sequences := daySequences(twinDays, twinTrades)
	var tested []*pyjson.Object
	var observed []float64
	for _, day := range runDays {
		if day.Get("status") == "tested" {
			tested = append(tested, day)
			observed = append(observed, real(day.Get("day_percent")))
		}
	}
	var atTarget *int
	if runTrades != nil {
		var ended []any
		for _, trade := range runTrades {
			if object(trade.Get("exit")).Get("kind") == rules.DayTarget {
				ended = append(ended, trade.Get("day"))
			}
		}
		n := 0
		for _, day := range tested {
			if slices.ContainsFunc(ended, func(name any) bool { return pyjson.Equal(name, day.Get("day")) }) {
				n++
			}
		}
		atTarget = &n
	}
	levels := make([]any, len(tailLevels))
	for i, level := range tailLevels {
		levels[i] = level
	}
	bounds := pyjson.Obj()
	found := pyjson.Obj("draws", tailDraws, "days_drawn_from", len(sequences), "levels", levels,
		"observed", figures(observed, atTarget), "bounds", bounds)
	if len(sequences) == 0 {
		return found
	}
	day := dayRulesOf(s)
	longest := 0
	for _, sequence := range sequences {
		longest = max(longest, len(sequence))
	}
	room := make([]float64, 0, longest+1)
	results := make([]float64, tailDraws)
	for _, bound := range []string{bestFirst, resultsOnly} {
		draw := pyrand.New(seed)
		reached := 0
		for i := range results {
			result, ended := replay(pyrand.Choice(draw, sequences), &day, bound, room)
			results[i] = result
			if ended {
				reached++
			}
		}
		bounds.Set(bound, figures(results, &reached))
	}
	return found
}

// rounded is a number of a summary to two places; nil for what is none.
func rounded(value any) any {
	if x, is := pyjson.Real(value); is {
		return pynum.Round(x, 2)
	}
	return nil
}

// randomMedian is the median of a run's random entries' totals.
func randomMedian(baseline *pyjson.Object) any {
	if baseline == nil {
		return nil
	}
	all := baseline.List("totals")
	var totals []any
	for _, total := range all {
		if _, is := pyjson.Real(total); is {
			totals = append(totals, total)
		}
	}
	if len(totals) == 0 {
		return nil
	}
	slices.SortStableFunc(totals, func(a, b any) int { return cmp.Compare(real(a), real(b)) })
	n := len(totals)
	if n%2 == 1 {
		// The median of an odd count is one of them: a whole number stays whole.
		if whole, is := totals[n/2].(int64); is {
			return whole
		}
		return pynum.Round(real(totals[n/2]), 2)
	}
	return pynum.Round((real(totals[n/2-1])+real(totals[n/2]))/2, 2)
}

// Decomposition sets the run and its twin without the day's caps each beside the median of its random entries: what the
// caps add (the run less its twin) and what the entries add (each less its random entries). Any of the four may be nil.
func Decomposition(runSummary, runBaseline, twinSummary, twinBaseline *pyjson.Object) *pyjson.Object {
	figure := func(summary *pyjson.Object, name string) any {
		if summary == nil {
			return nil
		}
		return object(summary.Get("figures")).Get(name)
	}
	runTotal, twinTotal := rounded(figure(runSummary, "total_percent")), rounded(figure(twinSummary, "total_percent"))
	runRandom, twinRandom := randomMedian(runBaseline), randomMedian(twinBaseline)
	less := func(first, second any) any {
		if first == nil || second == nil {
			return nil
		}
		return pynum.Round(real(first)-real(second), 2)
	}
	return pyjson.Obj(
		"with_caps", pyjson.Obj("entries", runTotal, "random", runRandom, "trades", figure(runSummary, "trades")),
		"without_caps", pyjson.Obj("entries", twinTotal, "random", twinRandom, "trades", figure(twinSummary, "trades")),
		"caps_add", less(runTotal, twinTotal),
		"entries_add_with_caps", less(runTotal, runRandom),
		"entries_add_without_caps", less(twinTotal, twinRandom),
	)
}
