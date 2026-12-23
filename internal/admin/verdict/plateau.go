package verdict

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rules"
)

// Plateaus instead of peaks: on few days the best of a sweep is often a lone peak, one step away on an axis the result
// falls (the kernel/VWAP research of November 2026: in_23 20 made +112 %, 22 made +0.8 %). A value worth keeping is one
// whose neighbours do well too: the adjacent values of each numeric axis, a categorical axis having none.

func numeric(values []any) bool {
	for _, value := range values {
		if _, is := pyjson.Number(value); !is {
			return false
		}
	}
	return len(values) > 0
}

func valuesOf(axis any) []any { return list(object(axis).Get("values")) }

// Neighbours are the cells one step away from index on each numeric axis, in the order of the axis's values. Cells are
// listed row by row: the last axis changes fastest.
func Neighbours(axes []any, index int) []int {
	if len(axes) == 0 {
		return nil
	}
	shape, place := make([]int, len(axes)), make([]int, len(axes))
	for i := len(axes) - 1; i >= 0; i-- {
		shape[i] = len(valuesOf(axes[i]))
		if shape[i] > 0 {
			place[i] = index % shape[i]
			index /= shape[i]
		}
	}
	var found []int
	for n, axis := range axes {
		values := valuesOf(axis)
		if !numeric(values) {
			continue
		}
		order := make([]int, len(values))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(real(values[a]), real(values[b])) })
		rank := slices.Index(order, place[n])
		for _, step := range []int{-1, 1} {
			if rank+step < 0 || rank+step >= len(order) {
				continue
			}
			moved := 0
			for i, size := range shape {
				position := place[i]
				if i == n {
					position = order[rank+step]
				}
				moved = moved*size + position
			}
			found = append(found, moved)
		}
	}
	return found
}

func totalOf(cell any, part string) *float64 {
	x, ok := number(object(object(cell).Get(part)).Get("total_percent"))
	if !ok {
		return nil
	}
	return &x
}

// Plateau is which of a sweep's combinations stands on high ground, and which on a knife edge.
type Plateau struct {
	Scores                 []*float64 // the median tuning total of each cell and its neighbours; nil without a total
	Best, Robust           int        // the best cell, and the one with the best plateau
	BestValues, RobustVals any
	BestTotal, RobustTotal float64
	BestNeighboursMedian   *float64
	GridMedian             float64
	// A best cell above zero whose neighbours have a median at or below zero, or under half of its total: one step
	// away, most of it is gone.
	KnifeEdge                  bool
	BestHeldOut, RobustHeldOut *float64
}

func orNil(value *float64) any { return pyjson.OrNull(value) }

// Object is the plateau as a sweep's part says it.
func (p *Plateau) Object() *pyjson.Object {
	scores := make([]any, len(p.Scores))
	for i, score := range p.Scores {
		scores[i] = orNil(score)
	}
	return pyjson.Obj("scores", scores, "best", p.Best, "robust", p.Robust, "best_values", p.BestValues,
		"robust_values", p.RobustVals, "best_total", p.BestTotal, "robust_total", p.RobustTotal,
		"best_neighbours_median", orNil(p.BestNeighboursMedian), "grid_median", p.GridMedian, "knife_edge", p.KnifeEdge,
		"best_held_out", orNil(p.BestHeldOut), "robust_held_out", orNil(p.RobustHeldOut))
}

// PlateauOfGrid reads a sweep's grid as the list gives it; nil for a grid without tuning totals or a numeric axis.
func PlateauOfGrid(grid *pyjson.Object) *Plateau {
	if grid == nil {
		return nil
	}
	axes, cells := list(grid.Get("axes")), list(grid.Get("cells"))
	totals := make([]*float64, len(cells))
	var known []float64
	for i, cell := range cells {
		if totals[i] = totalOf(cell, "tuning"); totals[i] != nil {
			known = append(known, *totals[i])
		}
	}
	if len(known) == 0 || !slices.ContainsFunc(axes, func(axis any) bool { return numeric(valuesOf(axis)) }) {
		return nil
	}
	around := func(index int) []float64 {
		var found []float64
		for _, other := range Neighbours(axes, index) {
			// A grid that misses cells has none there: Python would fail on it.
			if other < len(totals) && totals[other] != nil {
				found = append(found, *totals[other])
			}
		}
		return found
	}
	p := &Plateau{Scores: make([]*float64, len(cells)), Best: -1, Robust: -1}
	for i, total := range totals {
		if total == nil {
			continue
		}
		score := pynum.Round(pynum.Median(append([]float64{*total}, around(i)...)), 2)
		p.Scores[i] = &score
		// The first of equals.
		if p.Best < 0 || *total > *totals[p.Best] {
			p.Best = i
		}
		if p.Robust < 0 || score > *p.Scores[p.Robust] {
			p.Robust = i
		}
	}
	p.BestValues, p.RobustVals = object(cells[p.Best]).Get("values"), object(cells[p.Robust]).Get("values")
	p.BestTotal, p.RobustTotal = *totals[p.Best], *totals[p.Robust]
	p.GridMedian = pynum.Round(pynum.Median(known), 2)
	if near := around(p.Best); len(near) > 0 {
		median := pynum.Median(near)
		p.KnifeEdge = p.BestTotal > 0 && (median <= 0 || median < p.BestTotal/2)
		rounded := pynum.Round(median, 2)
		p.BestNeighboursMedian = &rounded
	}
	p.BestHeldOut, p.RobustHeldOut = totalOf(cells[p.Best], "held_out"), totalOf(cells[p.Robust], "held_out")
	return p
}

// curve is a cell's result by day.
func curve(cell any) map[string]float64 {
	found := map[string]float64{}
	for _, entry := range list(object(cell).Get("curve")) {
		if row := list(entry); len(row) > 1 {
			if percent, is := pyjson.Real(row[1]); is {
				found[pytext.Str(row[0])] = percent
			}
		}
	}
	return found
}

// RobustWalkForward chooses, window after window, the cell whose neighbourhood did best on the trainDays before (each
// day the mean of the cell's and its neighbours' results), and keeps that cell's own result on the testDays after:
// stitched, what choosing on plateaus would have given. Nil without curves, or days for one window.
func RobustWalkForward(sweep *pyjson.Object, trainDays, testDays int) *pyjson.Object {
	if sweep == nil || trainDays < 1 || testDays < 1 {
		return nil
	}
	axes, cells := list(sweep.Get("axes")), list(sweep.Get("cells"))
	curves := make([]map[string]float64, len(cells))
	all := map[string]bool{}
	for i, cell := range cells {
		curves[i] = curve(cell)
		for day := range curves[i] {
			all[day] = true
		}
	}
	days := make([]string, 0, len(all))
	for day := range all {
		days = append(days, day)
	}
	slices.Sort(days)
	if len(days) == 0 || len(days) < trainDays+1 {
		return nil
	}
	averaged := make([][]float64, len(curves))
	for i := range curves {
		hood := []int{i}
		for _, other := range Neighbours(axes, i) {
			if other < len(curves) {
				hood = append(hood, other)
			}
		}
		averaged[i] = make([]float64, len(days))
		values := make([]float64, len(hood))
		for d, day := range days {
			for k, other := range hood {
				values[k] = curves[other][day]
			}
			averaged[i][d] = pynum.FMean(values)
		}
	}
	windows, stitched := []any{}, []float64{}
	for start := 0; start+trainDays < len(days); start += testDays {
		end := min(start+trainDays+testDays, len(days))
		chosen, best := 0, math.Inf(-1)
		for i := range curves {
			if score := rules.Compounded(averaged[i][start : start+trainDays]); i == 0 || score > best {
				chosen, best = i, score
			}
		}
		var outcome []float64
		for _, day := range days[start+trainDays : end] {
			outcome = append(outcome, curves[chosen][day])
		}
		stitched = append(stitched, outcome...)
		windows = append(windows, pyjson.Obj("train", []any{days[start], days[start+trainDays-1]},
			"test", []any{days[start+trainDays], days[end-1]}, "cell", chosen,
			"values", object(cells[chosen]).Get("values"), "test_percent", rules.Compounded(outcome)))
	}
	return pyjson.Obj("train_days", trainDays, "test_days", testDays, "windows", windows, "days", len(stitched),
		"total_percent", rules.Compounded(stitched))
}

// PlateauOf is what a sweep's part "plateau" says: the plateaus and, when the sweep walked forward (walkForward, its
// summary's walk_forward), the robust walk-forward over the same windows beside the sweep's own. Nil without plateaus.
func PlateauOf(sweep *pyjson.Object, walkForward any) *pyjson.Object {
	plateau := PlateauOfGrid(sweep)
	if plateau == nil {
		return nil
	}
	found := plateau.Object()
	walk := object(walkForward)
	if train, test := walk.Get("train_days"), walk.Get("test_days"); pyjson.Truthy(train) && pyjson.Truthy(test) {
		var robust any
		if forward := RobustWalkForward(sweep, int(real(train)), int(real(test))); forward != nil {
			robust = forward
		}
		found.Set("robust_walk_forward", robust).Set("walk_forward_percent", walk.Get("total_percent"))
	}
	return found
}
