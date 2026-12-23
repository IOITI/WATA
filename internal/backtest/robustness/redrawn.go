package robustness

import (
	"cmp"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/rules"
)

const (
	// The days are drawn again so many times, always the same ones.
	draws    = 1000
	drawSeed = 20261020
	// leastDrawn is the least days that drawing them again says something of.
	leastDrawn = 5
	// mostRemoved is how many of the best days are left out, at most.
	mostRemoved = 3
)

// MonteCarlo is the worst drawdown the same days give when they are drawn again in another order, with replacement; nil
// for a handful of days.
func MonteCarlo(days []float64) *pyjson.Object {
	if len(days) < leastDrawn {
		return nil
	}
	draw := pyrand.New(drawSeed)
	depths := make([]float64, draws)
	for i := range depths {
		again := newFall()
		for range days {
			again.add(days[int(draw.Float64()*float64(len(days)))])
		}
		depths[i] = again.deepest
	}
	slices.Sort(depths)
	return pyjson.Obj(
		"draws", draws,
		"median", rounded(depths[draws/2], 2),
		"worst_5_percent", rounded(depths[draws/20-1], 2),
		"actual", rounded(drawdown(days), 2),
	)
}

// WithoutBest is the total of the days without the best one, two and three of them, while some are left.
func WithoutBest(days []float64) []*pyjson.Object {
	ordered := slices.Clone(days)
	slices.SortStableFunc(ordered, func(a, b float64) int { return cmp.Compare(b, a) })
	rest := slices.Clone(days)
	var kept []*pyjson.Object
	for removed := 1; removed <= mostRemoved && removed < len(days); removed++ {
		best := slices.Index(rest, ordered[removed-1])
		rest = slices.Delete(rest, best, best+1)
		kept = append(kept, pyjson.Obj("removed", removed, "total_percent", pynum.Round(rules.Compounded(rest), 2)))
	}
	return kept
}
