package figures

import (
	"cmp"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// bins is how many the random totals are shared between.
const bins = 24

// AgainstRandom is where a run's total stands among those of the same days traded with entries at random, drawn from the
// seed, so many a time; null without any.
func AgainstRandom(total float64, totals []float64, seed int64, entries int) *pyjson.Object {
	if len(totals) == 0 {
		return nil
	}
	under, same := 0, 0
	for _, one := range totals {
		switch {
		case one < total:
			under++
		case one == total:
			same++
		}
	}
	ordered := slices.Clone(totals)
	slices.SortStableFunc(ordered, cmp.Compare[float64])
	return pyjson.Obj(
		"repetitions", len(totals),
		"seed", seed,
		"entries", entries,
		// The share of the random runs this one did better than, those that did as well counted half.
		"beaten", pynum.Round((float64(under)+float64(same)/2)*100/float64(len(totals)), 1),
		"median", pynum.Round(quantile(ordered, 0.5), 2),
		"low", pynum.Round(quantile(ordered, tail), 2),
		"high", pynum.Round(quantile(ordered, 1-tail), 2),
		"level", rangeLevel,
		"worst", pynum.Round(ordered[0], 2),
		"best", pynum.Round(ordered[len(ordered)-1], 2),
	)
}

// Histogram counts values in bins of equal width, for a chart.
func Histogram(values []float64) []*pyjson.Object {
	if len(values) == 0 {
		return nil
	}
	low, high := lowest(values), highest(values)
	if high == low {
		return []*pyjson.Object{pyjson.Obj("from", pynum.Round(low, 2), "to", pynum.Round(high, 2), "count", len(values))}
	}
	width := (high - low) / bins
	var counts [bins]int
	for _, value := range values {
		counts[min(int((value-low)/width), bins-1)]++
	}
	rows := make([]*pyjson.Object, bins)
	edge := func(place int) float64 { return pynum.Round(low+float64(width*float64(place)), 2) }
	for place, count := range counts {
		rows[place] = pyjson.Obj("from", edge(place), "to", edge(place+1), "count", count)
	}
	return rows
}

// Noisy is a combination of a fill-noise stress: its level of noise, as the sweep's axis has it, and the total of its
// days, nil when none was tested.
type Noisy struct {
	Level any
	Total *float64
}

// NoiseSpread is what such a stress made at each level of noise, each drawn several times: how far the run's total moves
// when each fill is a few tenths of a percent off, either way.
func NoiseSpread(cells []Noisy) []*pyjson.Object {
	type level struct {
		written any
		noise   float64
		totals  []float64
	}
	var levels []level
	for _, cell := range cells {
		if cell.Total == nil {
			continue
		}
		noise, _ := pyjson.Number(cell.Level)
		i := slices.IndexFunc(levels, func(one level) bool { return one.noise == noise })
		if i < 0 {
			i = len(levels)
			levels = append(levels, level{written: cell.Level, noise: noise})
		}
		levels[i].totals = append(levels[i].totals, *cell.Total)
	}
	slices.SortFunc(levels, func(a, b level) int { return cmp.Compare(a.noise, b.noise) })
	rows := make([]*pyjson.Object, len(levels))
	for i, one := range levels {
		rows[i] = pyjson.Obj(
			"percent", one.written, "draws", len(one.totals), "lowest", lowest(one.totals), "highest", highest(one.totals),
			"median", pynum.Round(pynum.Median(one.totals), 2),
		)
	}
	return rows
}
