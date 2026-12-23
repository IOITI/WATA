package edge

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Report is what the moves after a run's entries say.
type Report struct {
	horizons []horizon
	splits   *pyjson.Object // by hour, by direction...
	byDay    *pyjson.Object
	signals  []*pyjson.Object
	unpriced int
}

// summary is what some moves come to: how many there are, their mean, and the share of them that went the signal's way.
// A figure there is none of is nil, here and below.
type summary struct {
	count         int
	mean, hitRate *float64
}

// horizon is what the moves say so many minutes after.
type horizon struct {
	minutes     int
	signals     summary
	median      *float64
	best, worst *float64
	independent int // the signals counted as observations
	t           *float64
	random      summary
	beaten      *float64 // the share of the draws whose mean the signals' beat
	draws       int      // those with a move
}

// Report says it horizon by horizon, against the random moments, then by hour, by direction, by whether the trader took
// the signals, and by the kind of day they came on. fates are what became of the signals, by their number, and kinds the
// groups each day was put in.
func (m *Meter) Report(fates map[int]string, kinds map[string]map[string]string) *Report {
	report := &Report{splits: &pyjson.Object{}, byDay: &pyjson.Object{}, unpriced: m.unpriced}
	for i := range Horizons {
		report.horizons = append(report.horizons, m.at(i))
	}
	hours, directions, taken := map[int][]signal{}, map[string][]signal{}, map[string][]signal{}
	days := map[string]map[string][]signal{}
	for _, one := range m.signals {
		hours[one.hour] = append(hours[one.hour], one)
		directions[one.action] = append(directions[one.action], one)
		fate := "not_taken"
		if fates[one.id] == simulated.Executed {
			fate = simulated.Executed
		}
		taken[fate] = append(taken[fate], one)
		for kind, group := range kinds[one.day] {
			if days[kind] == nil {
				days[kind] = map[string][]signal{}
			}
			days[kind][group] = append(days[kind][group], one)
		}
		report.signals = append(report.signals, one.object(fates))
	}
	report.splits.Set("by_hour", rows("hour", hours))
	report.splits.Set("by_direction", rows("direction", directions))
	report.splits.Set("by_fate", rows("fate", taken))
	for _, kind := range slices.Sorted(maps.Keys(days)) {
		report.byDay.Set(kind, rows("group", days[kind]))
	}
	return report
}

// at is what the moves say at a horizon.
func (m *Meter) at(i int) horizon {
	ends := movesTo(m.signals, i)
	said := horizon{minutes: Horizons[i], signals: summaryOf(ends), independent: independent(m.signals, i)}
	var means, pooled []float64
	for _, moves := range m.random[i] {
		if len(moves) > 0 {
			means, pooled = append(means, pynum.FMean(moves)), append(pooled, moves...)
		}
	}
	said.random, said.draws = summaryOf(pooled), len(means)
	if len(ends) == 0 {
		return said
	}
	var bests, worsts []float64
	for _, one := range m.signals {
		if moved := one.moves[i]; moved != nil {
			bests, worsts = append(bests, moved.Best), append(worsts, moved.Worst)
		}
	}
	said.median = rounded(pynum.Median(ends))
	said.best, said.worst = rounded(pynum.FMean(bests)), rounded(pynum.FMean(worsts))
	mean := pynum.FMean(ends)
	if len(means) > 0 {
		said.beaten = share(means, func(one float64) bool { return one < mean })
	}
	// The mean over its standard error, given from three observations that are not all the same.
	if said.independent < 3 {
		return said
	}
	if spread := pynum.Stdev(ends); spread > 0 {
		said.t = rounded(mean / (spread / math.Sqrt(float64(said.independent))))
	}
	return said
}

// movesTo are the signals' moves to a horizon, where they have one.
func movesTo(signals []signal, i int) []float64 {
	var ends []float64
	for _, one := range signals {
		if moved := one.moves[i]; moved != nil {
			ends = append(ends, moved.End)
		}
	}
	return ends
}

// independent counts the signals whose windows do not overlap, taken in the order they came: two signals a minute apart
// measure the same move twice.
func independent(signals []signal, i int) int {
	ordered := slices.Clone(signals)
	slices.SortStableFunc(ordered, func(a, b signal) int { return cmp.Compare(a.at, b.at) })
	kept, free := 0, math.Inf(-1)
	for _, one := range ordered {
		if one.moves[i] != nil && one.at >= free {
			kept, free = kept+1, one.at+float64(Horizons[i]*60)
		}
	}
	return kept
}

// rows are what the moves of each group of signals say, in the groups' own order.
func rows[K cmp.Ordered](name string, groups map[K][]signal) []*pyjson.Object {
	said := make([]*pyjson.Object, 0, len(groups))
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		row := pyjson.Obj(name, group)
		for i, minutes := range Horizons {
			moved := summaryOf(movesTo(groups[group], i))
			row.Set(strconv.Itoa(minutes), pyjson.Obj(
				"signals", moved.count, "mean_bp", pyjson.OrNull(moved.mean), "hit_rate", pyjson.OrNull(moved.hitRate),
			))
		}
		said = append(said, row)
	}
	return said
}

func (s signal) object(fates map[int]string) *pyjson.Object {
	ends, bests, worsts := &pyjson.Object{}, &pyjson.Object{}, &pyjson.Object{}
	for i, moved := range s.moves {
		if moved != nil {
			minutes := strconv.Itoa(Horizons[i])
			ends.Set(minutes, *rounded(moved.End))
			bests.Set(minutes, *rounded(moved.Best))
			worsts.Set(minutes, *rounded(moved.Worst))
		}
	}
	var fate any
	if became, known := fates[s.id]; known {
		fate = became
	}
	return pyjson.Obj(
		"id", s.id, "day", s.day, "action", s.action, "at", pytime.FromTimestamp(s.at, time.UTC).Format(pytime.Zulu),
		"fate", fate, "move_bp", ends, "best_bp", bests, "worst_bp", worsts,
	)
}

// Object is the report as edge.json has it.
func (r *Report) Object() *pyjson.Object {
	horizons := make([]*pyjson.Object, len(r.horizons))
	for i, at := range r.horizons {
		horizons[i] = pyjson.Obj(
			"minutes", at.minutes, "signals", at.signals.count, "mean_bp", pyjson.OrNull(at.signals.mean),
			"median_bp", pyjson.OrNull(at.median), "hit_rate", pyjson.OrNull(at.signals.hitRate), "best_bp", pyjson.OrNull(at.best),
			"worst_bp", pyjson.OrNull(at.worst), "independent", at.independent, "t", pyjson.OrNull(at.t),
			"random", pyjson.Obj(
				"mean_bp", pyjson.OrNull(at.random.mean), "hit_rate", pyjson.OrNull(at.random.hitRate),
				"beaten", pyjson.OrNull(at.beaten), "draws", at.draws,
			),
		)
	}
	said := pyjson.Obj("horizons", horizons)
	for name, groups := range r.splits.All() {
		said.Set(name, groups)
	}
	said.Set("by_day", r.byDay)
	said.Set("unpriced", r.unpriced)
	said.Set("draws", draws)
	said.Set("seed", drawSeed)
	said.Set("signals", r.signals)
	return said
}

// Headline is what the run's summary keeps of it.
func (r *Report) Headline() *pyjson.Object {
	horizons := make([]*pyjson.Object, len(r.horizons))
	for i, at := range r.horizons {
		horizons[i] = pyjson.Obj(
			"minutes", at.minutes, "signals", at.signals.count, "mean_bp", pyjson.OrNull(at.signals.mean),
			"hit_rate", pyjson.OrNull(at.signals.hitRate), "t", pyjson.OrNull(at.t), "independent", at.independent,
			"random_mean_bp", pyjson.OrNull(at.random.mean), "beaten", pyjson.OrNull(at.beaten),
		)
	}
	return pyjson.Obj("horizons", horizons, "unpriced", r.unpriced)
}

func summaryOf(moves []float64) summary {
	if len(moves) == 0 {
		return summary{}
	}
	return summary{len(moves), rounded(pynum.FMean(moves)), share(moves, func(moved float64) bool { return moved > 0 })}
}

// share is that of the values that are so, in percent.
func share(values []float64, is func(float64) bool) *float64 {
	count := 0
	for _, value := range values {
		if is(value) {
			count++
		}
	}
	return new(pynum.Round(float64(count)/float64(len(values))*100, 1))
}

func rounded(x float64) *float64 { return new(pynum.Round(x, 2)) }
