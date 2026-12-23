package robustness

import (
	"fmt"
	"maps"
	"math"
	"math/bits"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
)

// eulerGamma is the Euler–Mascheroni constant, a double as soon as it is written: 1 less it is that of the double.
const eulerGamma float64 = 0.5772156649015329

// blocks are what the days are cut in to choose a combination on half of them: C(8, 4) = 70 ways of halving them. It
// takes as many days.
const blocks = 8

// noLuck is the chance from which a Sharpe ratio is not taken for luck.
const noLuck = 0.95

// Curve is what a combination of a sweep made each day, in percent.
type Curve map[string]float64

// grid are the curves side by side: their days in order, and what each made on each of them, 0 where it has none.
type grid struct {
	days    []string
	results [][]float64 // by curve, then by day
}

func sideBySide(curves []Curve) grid {
	all := make(map[string]struct{})
	for _, curve := range curves {
		for day := range curve {
			all[day] = struct{}{}
		}
	}
	g := grid{days: slices.Sorted(maps.Keys(all)), results: make([][]float64, len(curves))}
	for i, curve := range curves {
		g.results[i] = make([]float64, len(g.days))
		for place, day := range g.days {
			g.results[i][place] = curve[day]
		}
	}
	return g
}

// totals are what each curve made from one day to another, that one left out.
func (g grid) totals(from, to int) []float64 {
	totals := make([]float64, len(g.results))
	for i, results := range g.results {
		totals[i] = rules.Compounded(results[from:to])
	}
	return totals
}

// first is the place of the highest score, the first of them when several are as high.
func first(scores []float64) int {
	best := 0
	for i, score := range scores {
		if score > scores[best] {
			best = i
		}
	}
	return best
}

// WalkForward chooses, at the start of each window, the combination with the best total on the train days before it, then
// keeps what that one made on the test days that follow. Those days put end to end are what choosing the best would have
// given, every day chosen without knowing it.
//
// values are what each combination was made of, which the windows name; nil when that is of no use. There is nothing to
// say, nil, with too few days for one window.
func WalkForward(curves []Curve, train, test int, values [][]any) *pyjson.Object {
	if len(curves) == 0 || train < 1 || test < 1 {
		return nil
	}
	g := sideBySide(curves)
	if len(g.days) < train+1 {
		return nil
	}
	var windows []*pyjson.Object
	var kept []float64
	before, changes := -1, 0
	for from := 0; from+train < len(g.days); from += test {
		begins, ends := from+train, min(from+train+test, len(g.days))
		scores, outcomes := g.totals(from, begins), g.totals(begins, ends)
		best := first(scores)
		rank := 1
		for _, outcome := range outcomes {
			if outcome > outcomes[best] {
				rank++
			}
		}
		if before >= 0 && best != before {
			changes++
		}
		before = best
		kept = append(kept, g.results[best][begins:ends]...)
		var made any
		if len(values) > 0 {
			made = values[best]
		}
		windows = append(windows, pyjson.Obj(
			"train", []string{g.days[from], g.days[begins-1]}, "test", []string{g.days[begins], g.days[ends-1]}, "cell", best,
			"values", made, "train_percent", rounded(scores[best], 2), "test_percent", rounded(outcomes[best], 2),
			"test_rank", rank, "cells", len(curves),
		))
	}
	hindsight := g.totals(train, len(g.days))
	stitched, level := make([]any, len(kept)), 1.0
	for i, percent := range kept {
		level = float64(level * (1 + percent/100))
		stitched[i] = []any{g.days[train+i], rounded((level-1)*100, 2)}
	}
	return pyjson.Obj(
		"train_days", train,
		"test_days", test,
		"windows", windows,
		"days", len(kept),
		"total_percent", rounded(rules.Compounded(kept), 2),
		"worst_day", rounded(least(kept), 2),
		"worst_drawdown", rounded(drawdown(kept), 2),
		"changes", changes,
		// The best single combination over the same days, known only afterwards.
		"best_in_hindsight_percent", rounded(hindsight[first(hindsight)], 2),
		"curve", stitched,
	)
}

// least is the lowest of some results, the first of them when several are as low.
func least(results []float64) float64 {
	lowest := results[0]
	for _, result := range results {
		if result < lowest {
			lowest = result
		}
	}
	return lowest
}

// expectedBest is the best Sharpe ratio that so many configurations without any edge show, on average, their ratios
// spread by this variance.
func expectedBest(trials int, variance float64) float64 {
	if trials <= 1 || variance <= 0 {
		return 0
	}
	n := float64(trials)
	return math.Sqrt(variance) * (float64((1-eulerGamma)*pynum.NormalInvCDF(1-1/n)) +
		float64(eulerGamma*pynum.NormalInvCDF(1-1/float64(n*math.E))))
}

// deflated is the chance that the true ratio is above the best one that so many configurations without an edge would
// show, for a ratio measured on returns of that skewness and kurtosis; false when it cannot be told. The ratio and the
// variance are those of a return, not brought to a year.
func deflated(sharpe float64, days, trials int, variance, skew, kurtosis float64) (probability float64, found bool) {
	spread := 1 - float64(skew*sharpe) + float64((kurtosis-1)/4*pynum.Pow(sharpe, 2))
	if days < 2 || spread <= 0 {
		return 0, false
	}
	return pynum.NormalCDF((sharpe - expectedBest(trials, variance)) * math.Sqrt(float64(days-1)) / math.Sqrt(spread)), true
}

// Deflated is the chance that the true Sharpe ratio of some days is above zero, knowing how many configurations were
// tried and this one kept (Bailey and López de Prado, 2014).
type Deflated struct {
	Probability float64
	Sharpe      float64 // of a day, not brought to a year
	Expected    float64 // the best of a day that so many trials without an edge show, on average
	Trials      int
	Days        int
	Sentence    string
}

// DeflatedSharpe says it of the days of a configuration. others are the daily ratios of the configurations tried, whose
// spread is the trials'; with less than two of them, it is the one of the ratio itself. Nil under a month of days: the
// skewness and the tails would come from a handful of numbers.
func DeflatedSharpe(days []float64, trials int, others []float64) *Deflated {
	sharpe, found := DailySharpe(days)
	if len(days) < fromDays || !found {
		return nil
	}
	variance := 1 / float64(len(days)-1)
	if len(others) > 1 {
		variance = pynum.Pow(pynum.PStdev(others), 2)
	}
	tried := max(1, trials)
	skew, kurtosis := moments(days)
	probability, found := deflated(sharpe, len(days), tried, variance, skew, kurtosis)
	if !found {
		return nil
	}
	several, luck := "s", "."
	if trials == 1 {
		several = ""
	}
	if probability < noLuck {
		luck = ": it may well be luck."
	}
	return &Deflated{
		Probability: pynum.Round(probability, 3), Sharpe: pynum.Round(sharpe, 4), Expected: pynum.Round(expectedBest(tried, variance), 4),
		Trials: tried, Days: len(days),
		Sentence: fmt.Sprintf(
			"With %d configuration%s tried, the chance that this one's Sharpe ratio is above zero is %s %%%s",
			tried, several, pynum.Fixed(probability*100, 0), luck,
		),
	}
}

// Object is how a sweep's summary has it; null when there is none.
func (d *Deflated) Object() *pyjson.Object {
	if d == nil {
		return nil
	}
	return pyjson.Obj(
		"probability", d.Probability, "sharpe_daily", d.Sharpe, "expected_max_sharpe_daily", d.Expected, "trials", d.Trials,
		"days", d.Days, "sentence", d.Sentence,
	)
}

// Overfitting is the chance that the combination best on half of the days does worse than the middle one on the other
// half, over every way of halving them in blocks (combinatorially symmetric cross-validation: Bailey, Borwein, López de
// Prado and Zhu, 2015). Nothing, nil, with less than two combinations or a day for each block.
func Overfitting(curves []Curve) *pyjson.Object {
	if len(curves) < 2 {
		return nil
	}
	g := sideBySide(curves)
	if len(g.days) < blocks {
		return nil
	}
	halves := g.halves()
	overfitted, ways := 0, 0
	for chosen, inside := range halves {
		if inside == nil {
			continue
		}
		outside := halves[len(halves)-1-chosen]
		best := first(inside)
		below, ties := 0, -1 // itself
		for _, score := range outside {
			switch {
			case score < outside[best]:
				below++
			case score == outside[best]:
				ties++
			}
		}
		// Its rank on the other half, from near 0 for the worst to near 1 for the best: up to the middle, choosing it was
		// fitting.
		rank := (float64(below) + float64(ties)/2 + 1) / float64(len(curves)+1)
		if rank/(1-rank) <= 1 {
			overfitted++
		}
		ways++
	}
	probability := float64(overfitted) / float64(ways)
	verdict := "."
	if probability > 0.5 {
		verdict = ": the choice is mostly fitting."
	}
	return pyjson.Obj(
		"probability", pynum.Round(probability, 3), "splits", blocks, "combinations", ways,
		"sentence", fmt.Sprintf(
			"Choosing the best on half of the days chose one that did worse than the middle on the other half %s %% of the %d ways of halving them%s",
			pynum.Fixed(probability*100, 0), ways, verdict,
		),
	)
}

// halves are what each curve made over each half of the days, by the blocks it is made of, a bit for each; nil for what
// is no half.
func (g grid) halves() *[1 << blocks][]float64 {
	size := float64(len(g.days)) / blocks
	var ends [blocks + 1]int
	for i := range ends {
		ends[i] = int(pynum.RoundInt(float64(i) * size))
	}
	var halves [1 << blocks][]float64
	for chosen := range halves {
		if bits.OnesCount(uint(chosen)) != blocks/2 {
			continue
		}
		halves[chosen] = make([]float64, len(g.results))
		for i, results := range g.results {
			var sum pynum.Accumulator
			for block := range blocks {
				if chosen&(1<<block) == 0 {
					continue
				}
				for _, percent := range results[ends[block]:ends[block+1]] {
					sum.Add(percent)
				}
			}
			halves[chosen][i] = sum.Sum()
		}
	}
	return &halves
}
