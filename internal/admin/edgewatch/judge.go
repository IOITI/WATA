package edgewatch

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
)

// The verdicts on a track.
const (
	TooEarly           = "too_early"
	NoModel            = "no_model"
	NoEdge             = "no_edge_over_random"
	Broken             = "broken"
	Watch              = "watch"
	BetterThanExpected = "better_than_expected"
	AsExpected         = "as_expected"
)

var labels = map[string]string{
	TooEarly: "Too early to tell", NoModel: "Cannot be watched", NoEdge: "No edge over random entries",
	Broken: "Broken", Watch: "Worth watching", BetterThanExpected: "Better than expected", AsExpected: "As expected",
}

const (
	// Fewer trades than this are not judged.
	judgedFrom = 10
	// GuardLeastTrades are the real trades the edge guard waits for before it pauses entries, on a reference that is
	// not too few.
	GuardLeastTrades = 20
	// A rule is ready on paper with this many trades since its reference, at least.
	readyTrades = 20
	// A result whose share of the reference's paths as bad or worse is under this is unusual.
	unusualUnder = 5
	betterOver   = 95
)

// ofTheStake are settings of those groups that change what is staked on a trade, or that entries are paused: not what a trade
// makes in percent of its stake, which is all that is judged.
var ofTheStake = []string{"pause_below_balance_eur", "pause_after_drawdown_percent", "size_to_day_loss", "stop_overshoot_percent"}

// shaping are the settings that shape a trade's result: a reference made under others does not describe the live
// trades.
var shaping = func() (names []string) {
	for _, field := range settings.Fields {
		switch field.Group {
		case settings.Entries, settings.Day, settings.Exits, settings.Turbo:
			if !slices.Contains(ofTheStake, field.Name) {
				names = append(names, field.Name)
			}
		}
	}
	return names
}()

// SettingsDiffer are the settings that shape a trade's result and differ between a reference run's (its
// settings.json) and the live ones, in the form's order.
func SettingsDiffer(reference, live *pyjson.Object) []string {
	differ := []string{}
	if reference.Len() == 0 || live.Len() == 0 {
		return differ
	}
	for _, name := range shaping {
		if reference.Has(name) && live.Has(name) && !pyjson.Equal(reference.Get(name), live.Get(name)) {
			differ = append(differ, name)
		}
	}
	return differ
}

// Judgement is the verdict on a track against a model. A nil figure is one there is not.
type Judgement struct {
	Verdict string
	Reasons []string
	N       int
	// Cumulative and Drawdown are the track's compounded result and its deepest fall from a peak, in percent.
	Cumulative    float64
	Rank          *pynum.Number // the share of the reference's paths at or below, in percent
	RankBound     string        // "at_most" or "at_least" when Rank is one of the cone's outer levels
	Drawdown      float64
	DrawdownRank  *pynum.Number
	DrawdownBound string
	Streak        int
	StreakRank    *float64
	CUSUM, Top, H *float64
	AlarmAt       *int
	Tested        int
	TradesToTell  *int
	Progress      *float64
	PastHorizon   bool
	// Model is the one judged against, nil without one.
	Model          *Model
	SettingsDiffer []string
	// RuleDiffers are the parts of a rule that its reference was not made with (a script changed since), by their ids: its
	// trades are then judged against another strategy's.
	RuleDiffers []string
}

// parts are how those of a rule are named.
var parts = map[string]string{"chart": "asset, side or bars", "history": "days of history"}

// AnotherRule says that a rule is not what its reference was made with, and by which of its parts; "" when there are none.
func AnotherRule(apart []string) string {
	if len(apart) == 0 {
		return ""
	}
	named := make([]string, len(apart))
	for i, one := range apart {
		if named[i] = parts[one]; named[i] == "" {
			named[i] = one
		}
	}
	return "the rule no longer runs what its reference was made with (" + strings.Join(named, ", ") + ")"
}

// Judge is the verdict on results (a track's trades since its start, in the order they closed) against model, which
// may be nil; differ are the SettingsDiffer of its reference.
func Judge(model *Model, results []float64, differ []string) *Judgement {
	return JudgeRestarted(model, results, results, differ)
}

// JudgeRestarted is Judge where the test starts later than the cone, on tested: the live test restarts when the
// operator resumes entries.
func JudgeRestarted(model *Model, results, tested []float64, differ []string) *Judgement {
	count := len(results)
	cumulative := 0.0
	if count > 0 {
		cumulative = rules.Compounded(results)
	}
	fall := pynum.Round(deepestFall(results), 2)
	streak := figures.LongestLosingStreak(results)
	j := &Judgement{Verdict: NoModel, Reasons: []string{}, N: count, Cumulative: cumulative, Drawdown: fall,
		Streak: streak, Tested: len(tested), Model: model, SettingsDiffer: append([]string{}, differ...)}
	if model == nil {
		j.Reasons = append(j.Reasons, "no reference run to judge it against")
		return j
	}
	if !model.Usable {
		why := model.WhyNot
		if why == "" {
			why = "its reference cannot be drawn from"
		}
		j.Reasons = append(j.Reasons, why)
		return j
	}
	horizon := model.Horizon
	j.PastHorizon = count > horizon
	if count > 0 && count <= horizon {
		j.Rank, j.RankBound = share(model.between(model.Cone.Cumulative, count), cumulative)
		j.DrawdownRank, j.DrawdownBound = share(model.between(model.Cone.Drawdown, count), fall)
		j.StreakRank = model.streakShare(count, streak)
	}
	test := model.Test
	if test != nil {
		value, top, fired := model.statistic(tested)
		value, top, h := pynum.Round(value, 3), pynum.Round(top, 3), test.H
		j.CUSUM, j.Top, j.H, j.AlarmAt, j.TradesToTell = &value, &top, &h, fired, test.TradesToTell
		if test.TradesToTell != nil && *test.TradesToTell != 0 {
			j.Progress = rounded(float64(len(tested))/float64(*test.TradesToTell), 2)
		}
	}
	if test == nil {
		j.Verdict = NoEdge
		j.Reasons = append(j.Reasons, "its reference makes "+signed(model.Reference.Drawn.Mean)+
			" % a trade, no more than random entries ("+signed(model.Reference.Drawn.H1Mean)+" %): there is no edge to watch")
		return j
	}
	if count < judgedFrom {
		j.Verdict = TooEarly
		j.Reasons = append(j.Reasons, counted.Of(count, "trade")+" judged of the "+strconv.Itoa(judgedFrom)+
			" it takes to say anything")
		return j
	}
	var unusual []string
	under := strconv.Itoa(unusualUnder)
	if rare(j.Rank) {
		unusual = append(unusual, "its result ("+pynum.Signed(cumulative, 2)+" %) is under "+under+" % of its reference's paths")
	}
	if rare(j.DrawdownRank) {
		unusual = append(unusual, "fewer than "+under+" % of its reference's paths fell as deep ("+pynum.Fixed(fall, 2)+" %)")
	}
	if j.StreakRank != nil && *j.StreakRank < unusualUnder {
		unusual = append(unusual, "fewer than "+under+" % of its reference's paths lost "+strconv.Itoa(streak)+" trades in a row")
	}
	pastHalf := *j.CUSUM >= test.H/2
	switch {
	case j.AlarmAt != nil:
		j.Verdict = Broken
		j.Reasons = append(j.Reasons, "its trades look like random entries' rather than its reference's: the test passed "+
			"its threshold at trade "+strconv.Itoa(*j.AlarmAt)+", which trades like the reference's do at most "+
			strconv.FormatInt(pynum.RoundInt(test.Alpha*100), 10)+" % of the time")
		j.Reasons = append(j.Reasons, unusual...)
	case pastHalf || len(unusual) > 0:
		j.Verdict = Watch
		if pastHalf {
			j.Reasons = append(j.Reasons, "the test is past half of its threshold ("+pynum.Fixed(*j.CUSUM, 2)+" of "+
				pynum.Fixed(test.H, 2)+")")
		}
		j.Reasons = append(j.Reasons, unusual...)
	case j.Rank != nil && j.Rank.Float() > betterOver:
		j.Verdict = BetterThanExpected
		j.Reasons = append(j.Reasons, "its result ("+pynum.Signed(cumulative, 2)+" %) is above "+strconv.Itoa(betterOver)+
			" % of its reference's paths: luckier than the backtest, which is no reason to trust it more")
	default:
		j.Verdict = AsExpected
		j.Reasons = append(j.Reasons, "its trades are what its reference led to expect")
	}
	if j.PastHorizon {
		j.Reasons = append(j.Reasons, "past the "+strconv.Itoa(horizon)+
			" trades its reference was drawn for: a newer reference would judge it better")
	}
	return j
}

func rare(rank *pynum.Number) bool { return rank != nil && rank.Float() < unusualUnder }

func signed(x *float64) string {
	if x == nil {
		return "+nan"
	}
	return pynum.Signed(*x, 2)
}

// deepestFall is the deepest fall from a peak of the results compounded, in percent: 0 or less.
func deepestFall(results []float64) float64 {
	level, peak, deepest := 1.0, 1.0, 0.0
	for _, result := range results {
		level = float64(level * max(0.0, 1+result/100))
		peak = max(peak, level)
		if peak > 0 {
			deepest = min(deepest, (level/peak-1)*100)
		}
	}
	return deepest
}

// between are the cone's levels after number trades, between the two points of the grid around it; nil outside it.
func (m *Model) between(values [][]float64, number int) []float64 {
	points := m.Cone.N
	if number < points[0] || number > points[len(points)-1] {
		return nil
	}
	for place, point := range points {
		if point == number {
			return values[place]
		}
		if point > number {
			before := points[place-1]
			weight := float64(number-before) / float64(point-before)
			row := make([]float64, len(values[place]))
			for i, low := range values[place-1] {
				row[i] = low + float64((values[place][i]-low)*weight)
			}
			return row
		}
	}
	return nil
}

// share is the share of the paths, in percent, at or below value, from the cone's levels; past its outer levels, the
// outer level and which way it is a bound (at_most: as rare or rarer).
func share(row []float64, value float64) (*pynum.Number, string) {
	if row == nil {
		return nil, ""
	}
	last := len(row) - 1
	found, bound := levels[0], "at_most"
	switch {
	case value < row[0]:
	case value >= row[last]:
		found, bound = levels[last], "at_least"
	default:
		place := 0
		for i, level := range row {
			if level <= value {
				place = i
			}
		}
		low, high := row[place], row[place+1]
		weight := 0.0
		if high > low {
			weight = (value - low) / (high - low)
		}
		from := levels[place].Float()
		found, bound = pynum.Real(pynum.Round(from+float64((levels[place+1].Float()-from)*weight), 1)), ""
	}
	return &found, bound
}

// streakShare is the share of the paths, in percent, whose longest losing streak was streak or longer by number trades.
func (m *Model) streakShare(number, streak int) *float64 {
	found := 100.0
	if streak <= 0 {
		return &found
	}
	points := m.Cone.N
	if number < points[0] || number > points[len(points)-1] {
		return nil
	}
	place := 0
	for points[place] < number {
		place++
	}
	found = 0
	if shares := m.Cone.StreakAtLeast[place]; streak <= len(shares) {
		found = shares[streak-1]
	}
	return &found
}

// statistic is the test's statistic after results, the highest it reached and the trade at which it first reached the
// threshold, nil if it never did.
func (m *Model) statistic(results []float64) (value, top float64, fired *int) {
	low, high := *m.Reference.Drawn.ClipLow, *m.Reference.Drawn.ClipHigh
	for i, result := range results {
		value = max(0.0, value+float64(m.Test.Slope*(min(high, max(low, result))-m.Test.Middle)))
		top = max(top, value)
		if fired == nil && value >= m.Test.H {
			number := i + 1
			fired = &number
		}
	}
	return value, top, fired
}

func orNone(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// Object is the judgement as the pages have it; what a track adds to it (its path, its start) is set after.
func (j *Judgement) Object() *pyjson.Object {
	var reference, runID any
	if j.Model != nil {
		reference, runID = j.Model.Reference.object(), j.Model.RunID
	}
	o := pyjson.Obj(
		"verdict", j.Verdict, "reasons", j.Reasons, "n", j.N, "cumulative", j.Cumulative,
		"rank", pyjson.OrNull(j.Rank), "rank_bound", orNone(j.RankBound), "drawdown", j.Drawdown,
		"drawdown_rank", pyjson.OrNull(j.DrawdownRank), "drawdown_bound", orNone(j.DrawdownBound),
		"streak", j.Streak, "streak_rank", pyjson.OrNull(j.StreakRank), "cusum", pyjson.OrNull(j.CUSUM),
		"cusum_top", pyjson.OrNull(j.Top), "h", pyjson.OrNull(j.H), "alarm_at", pyjson.OrNull(j.AlarmAt),
		"tested", j.Tested, "trades_to_tell", pyjson.OrNull(j.TradesToTell), "progress", pyjson.OrNull(j.Progress),
		"past_horizon", j.PastHorizon, "reference", reference, "run_id", runID, "settings_differ", j.SettingsDiffer)
	if len(j.RuleDiffers) > 0 {
		o.Set("rule_differs", j.RuleDiffers)
	}
	return o
}

// Summary is the judgement without its reference's details, for lists.
func (j *Judgement) Summary() *pyjson.Object {
	all, short := j.Object(), &pyjson.Object{}
	for _, key := range []string{"verdict", "reasons", "n", "cumulative", "rank", "rank_bound", "drawdown",
		"drawdown_rank", "streak", "streak_rank", "cusum", "h", "alarm_at", "trades_to_tell", "progress", "run_id",
		"settings_differ"} {
		short.Set(key, all.Get(key))
	}
	if differs := all.Get("rule_differs"); differs != nil {
		short.Set("rule_differs", differs)
	}
	var sample any
	if j.Model != nil {
		sample = j.Model.Reference.Sample
	}
	return short.Set("sample", sample)
}

// GuardRefusal is why the edge guard does not pause entries on this judgement of real trades; "" when it does.
func (j *Judgement) GuardRefusal() string {
	switch {
	case j.Verdict != Broken:
		return "its verdict is not broken"
	case j.Tested < GuardLeastTrades:
		return counted.Of(j.Tested, "real trade") + " since the test started, of the " +
			strconv.Itoa(GuardLeastTrades) + " it waits for"
	case j.Model != nil && j.Model.Reference.Sample == figures.TooFew:
		return "its reference rests on too few trades or days to pause entries on"
	case len(j.RuleDiffers) > 0:
		return AnotherRule(j.RuleDiffers)
	case len(j.SettingsDiffer) > 0:
		return "the live settings are not its reference's (" +
			strings.Join(j.SettingsDiffer[:min(4, len(j.SettingsDiffer))], ", ") + ")"
	}
	return ""
}

// ReadinessUnmet is what a rule's Edge Watch on paper holds back from going live, in words; empty once its paper
// trades agree. j is nil without a reference run.
func ReadinessUnmet(j *Judgement) []string {
	switch {
	case j == nil:
		return []string{"no reference run to judge its paper trades against (set one from a run of the rule)"}
	case j.Verdict == NoModel:
		return []string{"its reference cannot be watched: " + j.Reasons[0]}
	case j.Verdict == NoEdge:
		return []string{"its reference does no better than random entries"}
	}
	unmet := []string{}
	if another := AnotherRule(j.RuleDiffers); another != "" {
		unmet = append(unmet, another+": make a run from the rule and set it as its reference")
	}
	if j.N < readyTrades {
		unmet = append(unmet, counted.Of(j.N, "paper trade")+" since its reference of "+strconv.Itoa(readyTrades))
	}
	if j.Verdict == Broken {
		unmet = append(unmet, "its paper trades look like random entries', not like its reference's")
	} else if rare(j.Rank) {
		unmet = append(unmet, "its paper result is under "+strconv.Itoa(unusualUnder)+" % of its reference's paths")
	}
	return unmet
}

// Said is what Telegram is told of a new verdict on name (the live trades, or a rule on paper).
func Said(name string, j *Judgement) string {
	label, known := labels[j.Verdict]
	if !known {
		label = j.Verdict
	}
	reasons := strings.Join(j.Reasons[:min(2, len(j.Reasons))], "; ")
	if first, size := utf8.DecodeRuneInString(reasons); size > 0 {
		reasons = string(unicode.ToUpper(first)) + reasons[size:]
	}
	said := "📐 WATA Edge Watch, " + name + ": " + label + " after " + counted.Of(j.N, "trade") + ", " +
		pynum.Signed(j.Cumulative, 2) + " %. " + reasons + "."
	if another := AnotherRule(j.RuleDiffers); another != "" {
		said += " Mind that " + another + "."
	}
	return said
}

// Label is how a verdict is said; the verdict itself when it has no words of its own.
func Label(verdict string) string {
	if label, known := labels[verdict]; known {
		return label
	}
	return verdict
}
