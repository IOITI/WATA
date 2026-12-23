package dayresults

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// Minimum is the fewest sessions a cell is judged from, when the settings say none.
	Minimum      = 5
	permutations = 2000
	tiePoints    = 0.05
	// fdrQ is the share of false findings the marked cells are held to.
	fdrQ        = 0.10
	chooseShare = 0.6
)

func percentOf(entry *pyjson.Object) float64 {
	x, _ := pyjson.Real(entry.Get("percent"))
	return x
}

func nameOf(entry *pyjson.Object) string {
	if name := entry.Get("name"); pyjson.Truthy(name) {
		return pytext.Str(name)
	}
	return pytext.Str(entry.Get("configuration"))
}

// Ranking sets the results of one window of one day in order, the best first; those within a tie share a rank.
func Ranking(results []*pyjson.Object) []*pyjson.Object {
	ordered := slices.Clone(results)
	slices.SortStableFunc(ordered, func(a, b *pyjson.Object) int {
		return cmp.Or(cmp.Compare(percentOf(b), percentOf(a)), cmp.Compare(nameOf(a), nameOf(b)))
	})
	ranked := make([]*pyjson.Object, len(ordered))
	ranks := make([]int, len(ordered))
	for place, entry := range ordered {
		rank := place + 1
		if place > 0 && !(percentOf(ordered[place-1])-percentOf(entry) > tiePoints) {
			rank = ranks[place-1]
		}
		ranks[place] = rank
		ranked[place] = entry.Clone().Set("rank", rank).Set("tied", false).Set("best", false).Set("worst", false)
	}
	for i, entry := range ranked {
		shared := i > 0 && ranks[i-1] == ranks[i] || i+1 < len(ranks) && ranks[i+1] == ranks[i]
		entry.Set("tied", shared)
	}
	if n := len(ranked); n > 1 && percentOf(ranked[0])-percentOf(ranked[n-1]) > tiePoints {
		ranked[0].Set("best", ranked[0].Get("tied") == false)
		ranked[n-1].Set("worst", ranked[n-1].Get("tied") == false)
	}
	return ranked
}

// BestOf is which configuration did best, nil when fewer than two did anything or none stands out.
func BestOf(results []*pyjson.Object) *pyjson.Object {
	ranked := Ranking(results)
	if len(ranked) < 2 || percentOf(ranked[0])-percentOf(ranked[len(ranked)-1]) <= tiePoints {
		return nil
	}
	var configuration any
	if ranked[0].Get("tied") == false {
		configuration = ranked[0].Get("configuration")
	}
	return pyjson.Obj("configuration", configuration, "tied", ranked[0].Get("tied"))
}

// fdr gives each tested cell its q, by Benjamini and Hochberg.
func fdr(tested []*pyjson.Object) {
	p := func(o *pyjson.Object) float64 { x, _ := pyjson.Number(o.Get("p")); return x }
	ordered := slices.Clone(tested)
	slices.SortStableFunc(ordered, func(a, b *pyjson.Object) int { return cmp.Compare(p(a), p(b)) })
	count := len(ordered)
	running := 1.0
	for rank := count; rank > 0; rank-- {
		entry := ordered[rank-1]
		running = min(running, p(entry)*float64(count)/float64(rank))
		entry.Set("q", pynum.Round(running, 4))
	}
}

// DayValue is what a configuration made on a day.
type DayValue struct {
	Day   string
	Value float64
}

// Row is a configuration and what it made on each day.
type Row struct {
	Configuration any
	Name          any
	Results       []DayValue
}

func cell(column string, values []DayValue, minimum int) *pyjson.Object {
	results := make([]float64, len(values))
	days := make([]string, len(values))
	up, down := 0, 0
	for i, v := range values {
		results[i], days[i] = v.Value, v.Day
		if v.Value > 0 {
			up++
		} else if v.Value < 0 {
			down++
		}
	}
	var mean, median any
	if len(results) > 0 {
		mean, median = pynum.Round(pynum.FMean(results), 3), pynum.Round(pynum.Median(results), 3)
	}
	return pyjson.Obj("column", column, "n", len(values), "mean", mean, "median", median, "up", up, "down", down,
		"days", days, "few", len(values) < minimum, "p", nil, "q", nil, "marked", false)
}

// Matrix sets each configuration's results by the kind of day, labels giving each day's kind ("" for none), and marks
// the cells that stand apart from the rest of their row by more than chance, shuffled from the seed.
func Matrix(rows []Row, labels map[string]string, columns []string, minimum int, seed string) *pyjson.Object {
	table := []*pyjson.Object{}
	var tested []*pyjson.Object
	for _, row := range rows {
		var known []DayValue
		for _, v := range row.Results {
			if label, there := labels[v.Day]; there && slices.Contains(columns, label) {
				known = append(known, v)
			}
		}
		slices.SortFunc(known, func(a, b DayValue) int { return cmp.Compare(a.Day, b.Day) })
		values := make([]float64, len(known))
		kinds := make([]int, len(known))
		entries := make([][]DayValue, len(columns))
		for i, v := range known {
			values[i] = v.Value
			kinds[i] = slices.Index(columns, labels[v.Day])
			entries[kinds[i]] = append(entries[kinds[i]], v)
		}
		cells := make([]*pyjson.Object, len(columns))
		var candidates []int
		for c, column := range columns {
			cells[c] = cell(column, entries[c], minimum)
			if n := len(entries[c]); minimum <= n && n <= len(known)-minimum {
				candidates = append(candidates, c)
			}
		}
		if len(candidates) > 0 {
			whole := pynum.Sum(values)
			sums := make([]float64, len(columns))
			apart := func(order []int, into []float64) {
				clear(sums)
				for i, value := range values {
					sums[order[i]] += value
				}
				for j, c := range candidates {
					n := len(entries[c])
					into[j] = sums[c]/float64(n) - (whole-sums[c])/float64(len(values)-n)
				}
			}
			seen, drawn := make([]float64, len(candidates)), make([]float64, len(candidates))
			apart(kinds, seen)
			draws := pyrand.NewString(seed + ":" + pytext.Str(row.Configuration))
			beyond := make([]int, len(candidates))
			shuffled := slices.Clone(kinds)
			for range permutations {
				pyrand.Shuffle(draws, shuffled)
				apart(shuffled, drawn)
				for j := range candidates {
					if math.Abs(drawn[j]) >= math.Abs(seen[j])-1e-12 {
						beyond[j]++
					}
				}
			}
			for j, c := range candidates {
				cells[c].Set("apart", pynum.Round(seen[j], 3)).
					Set("p", pynum.Round(float64(1+beyond[j])/float64(1+permutations), 4))
				tested = append(tested, cells[c])
			}
		}
		var mean any
		if len(values) > 0 {
			mean = pynum.Round(pynum.FMean(values), 3)
		}
		table = append(table, pyjson.Obj("configuration", row.Configuration, "name", row.Name, "n", len(known),
			"mean", mean, "cells", cells))
	}
	fdr(tested)
	marked := 0
	for _, c := range tested {
		q, is := pyjson.Number(c.Get("q"))
		if found := is && q <= fdrQ; found {
			c.Set("marked", true)
			marked++
		}
	}
	return pyjson.Obj("columns", columns, "rows", table, "minimum", minimum, "permutations", permutations, "q", fdrQ,
		"tested", len(tested), "marked", marked)
}

// figuresOf summarises what a configuration made over days of one kind.
func figuresOf(results []*pyjson.Object) *pyjson.Object {
	if len(results) == 0 {
		return pyjson.Obj("n", 0)
	}
	percents := make([]float64, len(results))
	var lowest, drawdowns, toCap []float64
	up, oneTrade := 0, 0
	keep := func(into *[]float64, value any) {
		if x, is := Finite(value); is {
			*into = append(*into, x)
		}
	}
	for i, one := range results {
		percents[i] = percentOf(one)
		if percents[i] > 0 {
			up++
		}
		keep(&lowest, one.Get("lowest"))
		keep(&drawdowns, one.Get("drawdown"))
		keep(&toCap, one.Get("to_cap"))
		if pyjson.Truthy(one.Get("one_trade")) {
			oneTrade++
		}
	}
	least := func(values []float64) any {
		if len(values) == 0 {
			return nil
		}
		return pynum.Round(slices.Min(values), 2)
	}
	var reached any
	if len(toCap) > 0 {
		n := 0
		for _, value := range toCap {
			if value <= 0 {
				n++
			}
		}
		reached = n
	}
	return pyjson.Obj("n", len(percents), "mean", pynum.Round(pynum.FMean(percents), 3),
		"median", pynum.Round(pynum.Median(percents), 3), "up", up, "best", pynum.Round(slices.Max(percents), 2),
		"worst", pynum.Round(slices.Min(percents), 2), "lowest", least(lowest), "drawdown", least(drawdowns),
		"cap_reached", reached, "one_trade", oneTrade)
}

func ranksOf(values []float64) []float64 {
	order := make([]int, len(values))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(values[a], values[b]) })
	ranks := make([]float64, len(values))
	for place := 0; place < len(order); {
		end := place
		for end+1 < len(order) && values[order[end+1]] == values[order[place]] {
			end++
		}
		for _, i := range order[place : end+1] {
			ranks[i] = float64(place+end)/2 + 1
		}
		place = end + 1
	}
	return ranks
}

// rankCorrelation is Spearman's, nil with fewer than three or with one side all the same.
func rankCorrelation(first, second []float64) any {
	if len(first) != len(second) || len(first) < 3 {
		return nil
	}
	one, other := ranksOf(first), ranksOf(second)
	meanOne, meanOther := pynum.FMean(one), pynum.FMean(other)
	squares, others, products := make([]float64, len(one)), make([]float64, len(one)), make([]float64, len(one))
	for i := range one {
		squares[i] = pynum.Pow(one[i]-meanOne, 2)
		others[i] = pynum.Pow(other[i]-meanOther, 2)
		products[i] = float64((one[i] - meanOne) * (other[i] - meanOther))
	}
	spread := math.Sqrt(float64(pynum.Sum(squares) * pynum.Sum(others)))
	if spread == 0 {
		return nil
	}
	return pynum.Round(pynum.Sum(products)/spread, 3)
}

// DayResult is what a configuration's window made on a day.
type DayResult struct {
	Day    string
	Result *pyjson.Object
}

// KindRow is a configuration and what it did over the days of one kind.
type KindRow struct {
	// About is what is said of it: configuration, name, run, other_runs, stale, modelled, chart, experiment.
	About   *pyjson.Object
	Results []DayResult
}

// KindTable ranks the configurations over the days of one kind, and judges on the later of those days the one that did
// best on the earlier ones.
func KindTable(rows []KindRow, days []string, minimum int) *pyjson.Object {
	ordered := slices.Compact(slices.Sorted(slices.Values(days)))
	cut := 0
	if len(ordered) > 0 {
		cut = min(max(1, int(math.Ceil(float64(float64(len(ordered))*chooseShare)))), max(len(ordered)-1, 1))
	}
	earlier, later := map[string]bool{}, map[string]bool{}
	for i, day := range ordered {
		if i < cut {
			earlier[day] = true
		} else {
			later[day] = true
		}
	}
	table := []*pyjson.Object{}
	for _, row := range rows {
		var all, first, second []*pyjson.Object
		for _, r := range row.Results {
			all = append(all, r.Result)
			if earlier[r.Day] {
				first = append(first, r.Result)
			}
			if later[r.Day] {
				second = append(second, r.Result)
			}
		}
		others := row.About.Get("other_runs")
		if !pyjson.Truthy(others) {
			others = []any{}
		}
		entry := pyjson.Obj("configuration", row.About.Get("configuration"), "name", row.About.Get("name"),
			"run", row.About.Get("run"), "other_runs", others, "stale", pyjson.Truthy(row.About.Get("stale")),
			"modelled", pyjson.Truthy(row.About.Get("modelled")), "chart", row.About.Get("chart"),
			"experiment", row.About.Get("experiment"))
		for key, value := range figuresOf(all).All() {
			entry.Set(key, value)
		}
		table = append(table, entry.Set("earlier", figuresOf(first)).Set("later", figuresOf(second)))
	}
	mean := func(o *pyjson.Object) float64 {
		if x, is := pyjson.Number(o.Get("mean")); is {
			return x
		}
		return math.Inf(-1)
	}
	byMean := func(of func(*pyjson.Object) *pyjson.Object) func(a, b *pyjson.Object) int {
		return func(a, b *pyjson.Object) int {
			return cmp.Or(cmp.Compare(mean(of(b)), mean(of(a))),
				cmp.Compare(pytext.Str(a.Get("name")), pytext.Str(b.Get("name"))))
		}
	}
	slices.SortStableFunc(table, byMean(func(o *pyjson.Object) *pyjson.Object { return o }))
	span := func(from, to int, some bool) *pyjson.Object {
		said := pyjson.Obj("sessions", to-from, "from", nil, "to", nil)
		if some {
			said.Set("from", ordered[from]).Set("to", ordered[to-1])
		}
		return said
	}
	check := pyjson.Obj("chosen_on", span(0, cut, len(earlier) > 0), "judged_on", span(cut, len(ordered), len(later) > 0),
		"minimum", minimum)
	var both []*pyjson.Object
	for _, entry := range table {
		a, _ := pyjson.Whole(entry.In("earlier").Get("n"))
		b, _ := pyjson.Whole(entry.In("later").Get("n"))
		if a >= int64(minimum) && b >= int64(minimum) {
			both = append(both, entry)
		}
	}
	check.Set("compared", len(both))
	if len(both) < 2 {
		check.Set("said", "too_few")
	} else {
		of := func(key string) func(*pyjson.Object) *pyjson.Object {
			return func(o *pyjson.Object) *pyjson.Object { return o.In(key) }
		}
		byEarlier, byLater := slices.Clone(both), slices.Clone(both)
		slices.SortStableFunc(byEarlier, byMean(of("earlier")))
		slices.SortStableFunc(byLater, byMean(of("later")))
		first := byEarlier[0]
		rank := slices.IndexFunc(byLater, func(o *pyjson.Object) bool { return pyjson.Equal(o, first) }) + 1
		firstMeans, laterMeans := make([]float64, len(both)), make([]float64, len(both))
		for i, entry := range both {
			firstMeans[i], laterMeans[i] = mean(entry.In("earlier")), mean(entry.In("later"))
		}
		median := pynum.Round(pynum.Median(laterMeans), 3)
		said := "did_not_hold"
		if rank <= max(1, len(both)/3) && mean(first.In("later")) > median {
			said = "held"
		}
		check.Set("first_earlier", first.Get("configuration")).Set("its_later_rank", rank).
			Set("its_later_mean", first.In("later").Get("mean")).Set("later_median", median).
			Set("rank_correlation", rankCorrelation(firstMeans, laterMeans)).Set("said", said)
	}
	return pyjson.Obj("rows", table, "sessions", len(ordered), "check", check)
}
