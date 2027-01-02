// Package edgewatch says whether a strategy's trades since its reference backtest are what that backtest led to
// expect, or what random entries make of the same days: broken, or just unlucky. It reads no file, no database and no
// clock.
//
// The unit is a trade's result on its turbo, in percent, as WATA counts it: a day and the day target compound these
// same numbers, so nothing here depends on the account's size.
//
// A Model is drawn from a reference run: its tested days, each a block of its trades' results in the order they closed
// (a day without a trade is an empty block, which keeps the strategy's rate of trades), and its random entries' totals.
// Whole days are drawn again, never single trades (the day target and the day's breakers shape a day's trades), into
// paths of trades as long as the horizon, which give the cone (where the compounded result, the deepest fall from a
// peak and the longest losing streak stood after n trades) and a sequential test (Page's CUSUM) between H0, the
// reference's own trades, and H1, what random entries made of the same days. The test's threshold is the 95th
// percentile of the highest the statistic reached on each path under H0: on trades that are the reference's, it says
// "broken" within the horizon at most 5 % of the time.
//
// Judge sets a list of results (a track: the real trades since the reference, or a rule's paper trades) against a
// model. Only the test may say broken (and so pause entries): the cone's bands are judged trade after trade, which they
// were not calibrated for, and only give watch.
//
// It is not a part of a backtest: nothing here is in a run's code digest.
package edgewatch

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"math/big"
	"slices"
	"strconv"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
)

// Version changes with what a model holds or how it is drawn: the models cached before are made again.
const Version = 1

const (
	pathsDrawn   = 2000
	h1PathsDrawn = 500
	// Paths shifted to random entries' mean are followed this many horizons at most to find when the test fires.
	detectHorizons = 4
	alpha          = 0.05
	// The test's horizon: the trades of this many trading days at the reference's rate, held between the two bounds.
	horizonDays               = 120
	leastHorizon, mostHorizon = 60, 400
	leastDays, leastTrades    = 10, 15 // under these, a reference says too little to draw from
)

// What H1 rests on.
const (
	fromRandom = "random"
	fromZero   = "zero"
)

// The levels of the cone kept at each point of the grid, in percent of the paths. Some are whole numbers and some are
// not, and a bound of a rank is one of them as written.
var levels = []pynum.Number{
	pynum.Whole(1), pynum.Real(2.5), pynum.Whole(5), pynum.Whole(10), pynum.Whole(25), pynum.Whole(50),
	pynum.Whole(75), pynum.Whole(90), pynum.Whole(95), pynum.Real(97.5), pynum.Whole(99),
}

// DayBlocks are the reference's tested days in their order, each the results of the trades opened that day in the
// order they closed; a tested day without a trade is an empty block. Days a run could not test (closed, no turbos, no
// bars) are left out, and so are trades without a result or an exit. days and trades are what a run's days.json and
// trades.json hold.
func DayBlocks(days, trades []*pyjson.Object) [][]float64 {
	type closed struct {
		at     string
		result float64
	}
	var tested []string
	ofDay := map[string][]closed{}
	for _, day := range days {
		if status, _ := day.Get("status").(string); status == "tested" {
			name, _ := day.Get("day").(string)
			tested = append(tested, name)
			ofDay[name] = []closed{}
		}
	}
	for _, trade := range trades {
		result, has := pyjson.Real(trade.Get("performance_percent"))
		exit, _ := trade.Get("exit").(*pyjson.Object)
		at, _ := exit.Get("filled_at").(string)
		name, _ := trade.Get("day").(string)
		if known, is := ofDay[name]; is && has && at != "" {
			ofDay[name] = append(known, closed{at, result})
		}
	}
	blocks := make([][]float64, len(tested))
	for i, name := range tested {
		of := slices.Clone(ofDay[name])
		slices.SortStableFunc(of, func(a, b closed) int {
			return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.result, b.result))
		})
		blocks[i] = make([]float64, len(of))
		for j, one := range of {
			blocks[i][j] = one.result
		}
	}
	return blocks
}

// randomMean is what random entries made per trade on the same days, in percent, from the run's random-entry totals
// (baseline.json: each repetition's compounded total and its trades): the median of each repetition's geometric mean
// per trade, with the drag of compounding (spread squared over 200, the reference's spread) added back, so that it
// compares with an arithmetic mean. False without a repetition that traded.
//
// A run whose orders are sized to the day's loss says each repetition's mean itself (mean_trade): its totals are on the
// account, where a trade after a loss weighs less.
func randomMean(baseline *pyjson.Object, spread float64) (float64, bool) {
	var means []float64
	for _, given := range baseline.List("mean_trade") {
		if mean, has := pyjson.Real(given); has {
			means = append(means, mean)
		}
	}
	if len(means) > 0 {
		return pynum.Median(means), true
	}
	totals := baseline.List("totals")
	trades := baseline.List("trades")
	for i := range min(len(totals), len(trades)) {
		total, has := pyjson.Real(totals[i])
		count, _ := pyjson.Real(trades[i])
		if !has || count == 0 {
			continue
		}
		means = append(means, (pynum.Pow(max(0.0, 1+total/100), 1/count)-1)*100)
	}
	if len(means) == 0 {
		return 0, false
	}
	return pynum.Median(means) + pynum.Pow(spread, 2)/200, true
}

// seedOf gives a model's draws, the same for the same reference wherever it is made.
func seedOf(runID string) uint64 {
	digest := sha256.Sum256([]byte("edge-watch:" + runID))
	return binary.BigEndian.Uint64(digest[:8])
}

// grid are the numbers of trades the cone is kept at: each to 50, every 5 to 200, every 10 beyond, and the horizon.
func grid(horizon int) []int {
	var points []int
	for n := 1; n <= min(50, horizon); n++ {
		points = append(points, n)
	}
	for n := 55; n <= min(200, horizon); n += 5 {
		points = append(points, n)
	}
	for n := 210; n <= horizon; n += 10 {
		points = append(points, n)
	}
	if points[len(points)-1] != horizon {
		points = append(points, horizon)
	}
	return points
}

// drawPath fills path with days drawn again, whole, until it is full: the last day is cut there.
func drawPath(path []float64, blocks [][]float64, draw *pyrand.Random) {
	for at := 0; at < len(path); {
		at += copy(path[at:], pyrand.Choice(draw, blocks))
	}
}

// inOrder sorts a copy as Python sorts: equals, 0.0 and -0.0 among them, stay as they came.
func inOrder(into, values []float64) []float64 {
	into = append(into[:0], values...)
	slices.SortStableFunc(into, cmp.Compare[float64])
	return into
}

// Reference is what a reference run's own trades say.
type Reference struct {
	Days, Trades        int
	PerDay, Mean, SD, T *float64
	Sample              string // figures.TooFew, Few or Fair
	// Drawn is what a usable model adds, nil otherwise.
	Drawn *Drawn
}

// Drawn are the figures the paths of a usable reference are drawn and judged with.
type Drawn struct {
	ClipLow, ClipHigh, Mean, SD *float64 // of the results held between their 1st and 99th percentiles
	RandomMean                  *float64 // nil without random entries
	H1                          string   // "random" or "zero"
	H1Mean, EdgeOverRandom      *float64
}

func (r *Reference) object() *pyjson.Object {
	o := pyjson.Obj(
		"days", r.Days, "trades", r.Trades, "per_day", pyjson.OrNull(r.PerDay), "mean", pyjson.OrNull(r.Mean),
		"sd", pyjson.OrNull(r.SD), "t", pyjson.OrNull(r.T), "sample", r.Sample)
	if d := r.Drawn; d != nil {
		o.Set("clip", []any{pyjson.OrNull(d.ClipLow), pyjson.OrNull(d.ClipHigh)})
		o.Set("mean_clipped", pyjson.OrNull(d.Mean)).Set("sd_clipped", pyjson.OrNull(d.SD))
		o.Set("random_mean", pyjson.OrNull(d.RandomMean)).Set("h1", d.H1).Set("h1_mean", pyjson.OrNull(d.H1Mean))
		o.Set("edge_over_random", pyjson.OrNull(d.EdgeOverRandom))
	}
	return o
}

// Test is the sequential test of a reference that does better than random entries.
type Test struct {
	Alpha, H, Slope, Middle float64
	// TradesToTell is how many trades it takes to tell, for 8 shifted paths in 10; nil if fewer ever did.
	TradesToTell  *int
	Median        *int
	WithinHorizon *float64
	Followed      int
}

func (t *Test) object() *pyjson.Object {
	return pyjson.Obj(
		"alpha", t.Alpha, "h", t.H, "slope", t.Slope, "middle", t.Middle, "trades_to_tell", pyjson.OrNull(t.TradesToTell),
		"detect", pyjson.Obj(
			"median", pyjson.OrNull(t.Median), "p80", pyjson.OrNull(t.TradesToTell),
			"within_horizon", pyjson.OrNull(t.WithinHorizon), "followed", t.Followed))
}

// Cone is where the paths stood after N trades: a row for each point of N, a figure for each level.
type Cone struct {
	N                    []int
	Cumulative, Drawdown [][]float64
	// StreakAtLeast is the share of the paths, in percent, whose longest losing streak reached 1, 2, 3... trades by then.
	StreakAtLeast [][]float64
}

func (c *Cone) object() *pyjson.Object {
	return pyjson.Obj("levels", written(levels), "n", c.N, "cumulative", rows(c.Cumulative), "drawdown", rows(c.Drawdown),
		"streak_at_least", rows(c.StreakAtLeast))
}

func written(numbers []pynum.Number) []any {
	list := make([]any, len(numbers))
	for i, one := range numbers {
		list[i] = one
	}
	return list
}

func rows(of [][]float64) []any {
	written := make([]any, len(of))
	for i, row := range of {
		written[i] = row
	}
	return written
}

// Model is the expectation a reference run gives. One that is not Usable says why not.
type Model struct {
	RunID     string
	Usable    bool
	WhyNot    string
	Reference Reference
	Horizon   int   // of a usable model
	Test      *Test // nil when the reference does no better than random entries
	Cone      *Cone // of a usable model

	// version is the one the model was drawn by, Version unless it was read from a file of another.
	version int64
}

// Object is the model as its file keeps it.
func (m *Model) Object() *pyjson.Object {
	o := pyjson.Obj("version", m.version, "run_id", m.RunID, "seed", new(big.Int).SetUint64(seedOf(m.RunID)),
		"usable", m.Usable, "why_not", nil, "reference", m.Reference.object(), "test", nil, "cone", nil)
	if m.WhyNot != "" {
		o.Set("why_not", m.WhyNot)
	}
	if m.Test != nil {
		o.Set("test", m.Test.object())
	}
	if m.Cone != nil {
		o.Set("cone", m.Cone.object())
		o.Set("horizon", m.Horizon)
	}
	return o
}

// Drawing is how many paths a model is drawn from and how sure its test is.
type Drawing struct {
	Paths, H1Paths int     // 2000 and 500 when zero
	Alpha          float64 // 0.05 when zero
}

// Build is the model of the reference run runID, from its DayBlocks and its baseline.json (nil without one).
func Build(blocks [][]float64, baseline *pyjson.Object, runID string) *Model {
	return Drawing{}.Build(blocks, baseline, runID)
}

// Build is Build drawn another way, which only tests ask for.
func (d Drawing) Build(blocks [][]float64, baseline *pyjson.Object, runID string) *Model {
	d.Paths, d.H1Paths, d.Alpha = cmp.Or(d.Paths, pathsDrawn), cmp.Or(d.H1Paths, h1PathsDrawn), cmp.Or(d.Alpha, alpha)
	var results []float64
	for _, block := range blocks {
		results = append(results, block...)
	}
	days, count := len(blocks), len(results)
	spread, mean, perDay := 0.0, 0.0, 0.0
	if count > 1 {
		spread = pynum.PStdev(results)
	}
	if count > 0 {
		mean = pynum.FMean(results)
	}
	if days > 0 {
		perDay = float64(count) / float64(days)
	}
	model := &Model{version: Version, RunID: runID, Reference: Reference{
		Days: days, Trades: count, PerDay: rounded(perDay, 3), Mean: rounded(mean, 3), SD: rounded(spread, 3),
		Sample: figures.SampleSize(count, days),
	}}
	if count > 1 && spread > 0 {
		model.Reference.T = rounded(mean/(spread/math.Sqrt(float64(count))), 2)
	}
	if days < leastDays || count < leastTrades {
		model.WhyNot = "its reference has " + counted.Of(count, "trade") + " over " + counted.Of(days, "tested day") + ": " +
			strconv.Itoa(leastTrades) + " trades over " + strconv.Itoa(leastDays) +
			" days at least are needed to draw from"
		return model
	}
	ordered := inOrder(nil, results)
	low, high := figures.Quantile(ordered, 0.01), figures.Quantile(ordered, 0.99)
	clipped := make([]float64, count)
	for i, result := range results {
		clipped[i] = min(high, max(low, result))
	}
	mu0, sigma := pynum.FMean(clipped), pynum.PStdev(clipped)
	if sigma <= 0 {
		model.WhyNot = "every trade of its reference gave the same result: there is no spread to draw from"
		return model
	}
	drawn := &Drawn{ClipLow: rounded(low, 3), ClipHigh: rounded(high, 3), Mean: rounded(mu0, 3), SD: rounded(sigma, 3), H1: fromZero}
	mu1 := 0.0
	if randomly, found := randomMean(baseline, sigma); found {
		mu1, drawn.H1, drawn.RandomMean = randomly, fromRandom, rounded(randomly, 3)
	}
	drawn.H1Mean, drawn.EdgeOverRandom = rounded(mu1, 3), rounded(mu0-mu1, 3)
	model.Reference.Drawn = drawn
	model.Usable = true

	horizon := max(leastHorizon, min(mostHorizon, int(pynum.RoundInt(float64(count)/float64(days)*horizonDays))))
	points := grid(horizon)
	edge := mu0 > mu1
	slope := (mu1 - mu0) / pynum.Pow(sigma, 2)
	middle := (mu0 + mu1) / 2

	draw := pyrand.NewUnsigned(seedOf(runID))
	// A row a point, a column a path.
	cumulative, deepest := make([]float64, len(points)*d.Paths), make([]float64, len(points)*d.Paths)
	streaks := make([]int, len(points)*d.Paths)
	highest := make([]float64, d.Paths)
	path := make([]float64, horizon)
	for one := range d.Paths {
		drawPath(path, blocks, draw)
		level, peak := 1.0, 1.0
		fall, statistic, top := 0.0, 0.0, 0.0
		current, longest, place := 0, 0, 0
		for i, result := range path {
			level = float64(level * max(0.0, 1+result/100))
			peak = max(peak, level)
			if peak > 0 {
				fall = min(fall, (level/peak-1)*100)
			}
			if result <= 0 {
				current++
				longest = max(longest, current)
			} else {
				current = 0
			}
			if edge {
				statistic = max(0.0, statistic+float64(slope*(min(high, max(low, result))-middle)))
				top = max(top, statistic)
			}
			if place < len(points) && points[place] == i+1 {
				at := place*d.Paths + one
				cumulative[at], deepest[at], streaks[at] = (level-1)*100, fall, longest
				place++
			}
		}
		highest[one] = top
	}
	model.Horizon = horizon
	cone := &Cone{N: points, Cumulative: make([][]float64, len(points)), Drawdown: make([][]float64, len(points)),
		StreakAtLeast: make([][]float64, len(points))}
	sorted := make([]float64, 0, d.Paths)
	atLevels := func(values []float64) []float64 {
		sorted = inOrder(sorted, values)
		row := make([]float64, len(levels))
		for i, level := range levels {
			row[i] = pynum.Round(figures.Quantile(sorted, level.Float()/100), 4)
		}
		return row
	}
	for place := range points {
		from, to := place*d.Paths, (place+1)*d.Paths
		cone.Cumulative[place] = atLevels(cumulative[from:to])
		cone.Drawdown[place] = atLevels(deepest[from:to])
		cone.StreakAtLeast[place] = tail(streaks[from:to])
	}
	model.Cone = cone
	if !edge {
		return model
	}
	threshold := figures.Quantile(inOrder(sorted, highest), 1-d.Alpha)
	if threshold <= 0 {
		threshold = 1e-9
	}
	followed := horizon * detectHorizons
	shift := mu1 - mu0
	long := make([]float64, followed)
	var caught []int // the trade at which the test fired, of each shifted path where it did
	for range d.H1Paths {
		drawPath(long, blocks, draw)
		statistic := 0.0
		for i, result := range long {
			statistic = max(0.0, statistic+float64(slope*(min(high, max(low, result))+shift-middle)))
			if statistic >= threshold {
				caught = append(caught, i+1)
				break
			}
		}
	}
	slices.Sort(caught)
	within := 0
	for _, number := range caught {
		if number <= horizon {
			within++
		}
	}
	model.Test = &Test{
		Alpha: d.Alpha, H: pynum.Round(threshold, 4), Slope: slope, Middle: middle,
		TradesToTell: nth(caught, d.H1Paths, 0.8), Median: nth(caught, d.H1Paths, 0.5),
		WithinHorizon: rounded(float64(within)/float64(d.H1Paths), 3), Followed: followed,
	}
	return model
}

// tail is the share of the streaks, in percent, at least 1, 2, 3... long.
func tail(streaks []int) []float64 {
	most := 0
	if len(streaks) > 0 {
		most = slices.Max(streaks)
	}
	counts := make([]int, most+1)
	for _, streak := range streaks {
		counts[streak]++
	}
	shares, above := make([]float64, most), 0
	for length := most; length > 0; length-- {
		above += counts[length]
		shares[length-1] = pynum.Round(float64(above)/float64(len(streaks))*100, 2)
	}
	return shares
}

// nth is the number of trades by which share of the shifted paths had fired, nil if fewer than that ever did.
func nth(caught []int, total int, share float64) *int {
	needed := int(math.Ceil(share * float64(total)))
	if needed == 0 || len(caught) < needed {
		return nil
	}
	return &caught[needed-1]
}

func rounded(x float64, digits int) *float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	x = pynum.Round(x, digits)
	return &x
}
