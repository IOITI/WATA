// Package autopsy says why a run wins or loses: what separated its winning trades from its losing ones, known at entry,
// and whether it held on later days; where its result comes from beside its twin without the day's caps, and the tail
// those caps hide.
//
// A trade is described by what WATA could know when its signal was raised, never what came after: a run's labels of
// the whole day look ahead, the asset's price at the fill is read after the decision, and a trade's best and worst
// points are its outcome. Each feature's cut is chosen on the first days, then tested on the days after with a
// bootstrap of whole days (trades within a day are not independent); Benjamini–Hochberg keeps what holds. What holds
// is a hypothesis to test, never applied.
package autopsy

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// Version of the method: a kept autopsy of another is worked out again.
	Version = 1
	// FDRQ is the false discovery rate the features are held to together.
	FDRQ = 0.10

	chooseShare = 0.6
	bootstraps  = 2000
	// Enough to say anything: trades and tested days in all, and on each side of a cut.
	leastTrades, leastDays         = 30, 10
	leastSideTrades, leastSideDays = 8, 4
	leastTestSide                  = 4
	openSettledMinutes             = 30
)

type feature struct {
	name, label string
	number      bool // a number, or a category
}

var features = []feature{
	{"minutes_after_open", "Minutes after the US open", true},
	{"weekday", "Weekday", false},
	{"direction", "Direction", false},
	{"trade_of_day", "Its number in the day", true},
	{"day_before", "The day's result before it (%)", true},
	{"previous_result", "The previous trade's result (%)", true},
	{"spread_percent", "The turbo's spread (% of its ask)", true},
	{"turbo_price", "The turbo's price (€)", true},
	{"barrier_distance", "Distance to its barrier (% of the index)", true},
	{"move_5", "The index's move over 5 min, its way (bp)", true},
	{"move_15", "The index's move over 15 min, its way (bp)", true},
	{"move_60", "The index's move over 60 min, its way (bp)", true},
	{"volatility_30", "The index's volatility over 30 min (bp a minute)", true},
	{"range_place", "Where it stood in the session's range, its way (0 to 1)", true},
	{"from_open", "From the session's open, its way (bp)", true},
	{"gap", "The day's gap, its way (%)", true},
	{"us_open_move", "The US open's first half hour, its way (%)", true},
	{"release_day", "A scheduled release that day", false},
}

var leftOut = []any{
	"the day's regime labels (range, volatility, trend): worked out from the whole day, so after the entry",
	"the index's price at the fill: read after the decision",
	"a trade's best and worst points: its outcome",
}

// Bar is a minute of the index: when it starts (seconds since 1970), and the high, low and close of its bid. A minute
// without a close is left out.
type Bar struct{ Start, High, Low, Close float64 }

func object(value any) *pyjson.Object {
	if found, is := value.(*pyjson.Object); is && found != nil {
		return found
	}
	return pyjson.Obj()
}

// number is the value when it is a finite number and no bool.
func number(value any) (float64, bool) {
	x, is := pyjson.Number(value)
	return x, is && !math.IsNaN(x) && !math.IsInf(x, 0)
}

func numberOrNil(value any) any {
	if x, ok := number(value); ok {
		return x
	}
	return nil
}

// real is the value as Python compares it, 0 for what is no number.
func real(value any) float64 {
	x, _ := pyjson.Real(value)
	return x
}

// moment is a time's seconds since 1970; a time without a zone is UTC's.
func moment(value any) (float64, bool) {
	at, _, err := pytime.Parse(strings.ReplaceAll(pytext.Str(value), "Z", "+00:00"))
	if err != nil {
		return 0, false
	}
	return pytime.Timestamp(at), true
}

// ── what each trade was, at its entry ──

// indexFeatures are what the index did before the signal was raised: its moves, its volatility, its place in the
// session; last is its price then, ok false without a minute ended by then.
func indexFeatures(bars []Bar, at float64, sign float64, found map[string]any) (last float64, ok bool) {
	var before []Bar
	for _, bar := range bars {
		if bar.Start+60 <= at {
			before = append(before, bar)
		}
	}
	if len(before) == 0 {
		return 0, false
	}
	n := len(before)
	last = before[n-1].Close
	for _, minutes := range []int{5, 15, 60} {
		if n > minutes {
			name := "move_" + strconv.Itoa(minutes)
			found[name] = nil
			if then := before[n-1-minutes].Close; then != 0 {
				found[name] = pynum.Round(sign*(last/then-1)*10_000, 2)
			}
		}
	}
	window := before[max(0, n-31):]
	if len(window) >= 11 {
		var returns []float64
		for i := 1; i < len(window); i++ {
			if first, second := window[i-1].Close, window[i].Close; first != 0 && second != 0 {
				returns = append(returns, pynum.Log(second/first)*10_000)
			}
		}
		found["volatility_30"] = nil
		if len(returns) > 1 {
			found["volatility_30"] = pynum.Round(pynum.PStdev(returns), 3)
		}
	}
	high, low := before[0].High, before[0].Low
	for _, bar := range before[1:] {
		if bar.High > high {
			high = bar.High
		}
		if bar.Low < low {
			low = bar.Low
		}
	}
	if high > low {
		place := (last - low) / (high - low)
		if sign < 0 {
			place = 1 - place
		}
		found["range_place"] = pynum.Round(place, 3)
	}
	if opened := before[0].Close; opened != 0 {
		found["from_open"] = pynum.Round(sign*(last/opened-1)*10_000, 2)
	}
	return last, true
}

func decidedAt(trade *pyjson.Object) (float64, bool) {
	return moment(object(trade.Get("entry")).Get("decided_at"))
}

// tradeFeatures are everything known about a trade when its signal was raised (raised nil: when it was decided).
func tradeFeatures(trade *pyjson.Object, raised *float64, bars []Bar, dayTrades []*pyjson.Object, regime *pyjson.Object) (map[string]any, error) {
	entry := object(trade.Get("entry"))
	decided, isDecided := decidedAt(trade)
	at, known := decided, isDecided
	if raised != nil {
		at, known = *raised, true
	}
	sign := 1.0
	if pytext.Lower(pytext.Str(trade.Get("direction"))) == "short" {
		sign = -1
	}
	found := map[string]any{
		"minutes_after_open": numberOrNil(trade.Get("minutes_after_open")),
		"direction":          trade.Get("direction"),
		"day_before":         numberOrNil(trade.Get("day_percent_before")),
		// Said as unknown until found below.
		"weekday": nil, "previous_result": nil, "spread_percent": nil, "turbo_price": nil,
	}
	if text, _ := trade.Get("day").(string); text != "" {
		day, err := pytime.ParseDate(text)
		if err != nil {
			return nil, err
		}
		found["weekday"] = day.Weekday().String()
	}

	var earlier []*pyjson.Object
	when := func(other *pyjson.Object) float64 { x, _ := decidedAt(other); return x }
	for _, other := range dayTrades {
		if when(other) < decided {
			earlier = append(earlier, other)
		}
	}
	slices.SortStableFunc(earlier, func(a, b *pyjson.Object) int { return cmp.Compare(when(a), when(b)) })
	found["trade_of_day"] = float64(len(earlier) + 1)
	for _, other := range slices.Backward(earlier) {
		filled, is := moment(object(other.Get("exit")).Get("filled_at"))
		if !is || filled == 0 {
			filled = math.Inf(1)
		}
		if filled <= decided {
			found["previous_result"] = numberOrNil(other.Get("performance_percent"))
			break
		}
	}

	ask, hasAsk := number(entry.Get("ask"))
	bid, hasBid := number(entry.Get("bid"))
	if hasAsk && hasBid && ask > 0 {
		found["spread_percent"] = pynum.Round((ask-bid)/ask*100, 3)
	}
	if hasAsk {
		found["turbo_price"] = ask
	}
	if known && len(bars) > 0 {
		last, has := indexFeatures(bars, at, sign, found)
		barrier, hasBarrier := number(object(trade.Get("turbo")).Get("barrier"))
		if has && hasBarrier && barrier != 0 && last != 0 {
			found["barrier_distance"] = pynum.Round(math.Abs(last-barrier)/last*100, 3)
		}
	}
	minutes, after := found["minutes_after_open"].(float64)
	if gap, ok := number(regime.Get("gap_percent")); ok && after && minutes >= 0 {
		found["gap"] = pynum.Round(sign*gap, 3)
	}
	if move, ok := number(regime.Get("us_open_move_percent")); ok && after && minutes >= openSettledMinutes {
		found["us_open_move"] = pynum.Round(sign*move, 3)
	}
	release := "yes"
	switch news := regime.Get("news").(type) {
	case nil:
		release = "no"
	case string:
		if news == "" || news == "none" || news == "no" {
			release = "no"
		}
	case []any:
		if len(news) == 0 {
			release = "no"
		}
	}
	found["release_day"] = release
	return found, nil
}

// ── does a cut hold on later days? ──

type row struct {
	day      string
	result   float64
	features map[string]any
}

// quartiles are the values at the three quarters, each once.
func quartiles(values []float64) []any {
	ordered := slices.Clone(values)
	slices.SortStableFunc(ordered, cmp.Compare) // -0 and 0 stay in their order, as they are said apart
	var cuts []float64
	for _, share := range []float64{0.25, 0.5, 0.75} {
		cut := ordered[min(len(ordered)-1, max(0, int(pynum.RoundInt(share*float64(len(ordered)-1)))))]
		if !slices.Contains(cuts, cut) {
			cuts = append(cuts, cut)
		}
	}
	found := make([]any, len(cuts))
	for i, cut := range cuts {
		found[i] = cut
	}
	return found
}

// split puts the trades on the cut's side (in) apart from the others, among those whose feature is known.
func split(rows []row, f feature, cut any) (in, out []row) {
	for _, r := range rows {
		value := r.features[f.name]
		if value == nil {
			continue
		}
		inside := false
		if f.number {
			inside = value.(float64) > cut.(float64)
		} else {
			inside = pyjson.Equal(value, cut)
		}
		if inside {
			in = append(in, r)
		} else {
			out = append(out, r)
		}
	}
	return in, out
}

func results(rows []row) []float64 {
	found := make([]float64, len(rows))
	for i, r := range rows {
		found[i] = r.result
	}
	return found
}

func days(rows []row) int {
	found := map[string]bool{}
	for _, r := range rows {
		found[r.day] = true
	}
	return len(found)
}

// choose gives the cut that separates the results most on the days to choose on, both sides large enough.
func choose(rows []row, f feature) (cut any, difference float64, found bool) {
	var numbers []float64
	var words []any
	for _, r := range rows {
		switch value := r.features[f.name].(type) {
		case nil:
		case float64:
			numbers = append(numbers, value)
		default:
			if !slices.ContainsFunc(words, func(word any) bool { return pyjson.Equal(word, value) }) {
				words = append(words, value)
			}
		}
	}
	var cuts []any
	switch {
	case f.number && len(numbers) > 0:
		cuts = quartiles(numbers)
	case !f.number:
		slices.SortFunc(words, func(a, b any) int { return cmp.Compare(pytext.Str(a), pytext.Str(b)) })
		cuts = words
	}
	for _, candidate := range cuts {
		in, out := split(rows, f, candidate)
		if len(in) < leastSideTrades || len(out) < leastSideTrades || days(in) < leastSideDays || days(out) < leastSideDays {
			continue
		}
		apart := pynum.FMean(results(in)) - pynum.FMean(results(out))
		if !found || math.Abs(apart) > math.Abs(difference) {
			cut, difference, found = candidate, apart, true
		}
	}
	return cut, difference, found
}

// bootstrapP is how often the difference is no better than zero in the chosen way, whole days drawn again.
func bootstrapP(in, out []row, sign float64, draw *pyrand.Random) float64 {
	type both struct{ in, out []float64 }
	of := map[string]*both{}
	var names []string
	at := func(day string) *both {
		if of[day] == nil {
			of[day] = &both{}
			names = append(names, day)
		}
		return of[day]
	}
	for _, r := range in {
		day := at(r.day)
		day.in = append(day.in, r.result)
	}
	for _, r := range out {
		day := at(r.day)
		day.out = append(day.out, r.result)
	}
	slices.Sort(names)
	drawn := make([]*both, len(names))
	for i, name := range names {
		drawn[i] = of[name]
	}
	worse := 0
	var chosenIn, chosenOut []float64
	for range bootstraps {
		chosenIn, chosenOut = chosenIn[:0], chosenOut[:0]
		for range drawn {
			day := pyrand.Choice(draw, drawn)
			chosenIn = append(chosenIn, day.in...)
			chosenOut = append(chosenOut, day.out...)
		}
		if len(chosenIn) == 0 || len(chosenOut) == 0 || sign*(pynum.FMean(chosenIn)-pynum.FMean(chosenOut)) <= 0 {
			worse++
		}
	}
	return float64(worse+1) / float64(bootstraps+1)
}

// entry is what is said of one feature. What has no value yet is nil.
type entry struct {
	feature
	known      int
	cut        any
	p, q       *float64
	held       bool
	chosenIn   *int
	difference float64 // on the days to choose on
	why        string
	tested     *tested
	sameSign   bool
	said       string
}

type tested struct {
	in, out                int
	meanIn, meanOut, apart float64
}

func (e *entry) object() *pyjson.Object {
	kind := "category"
	if e.number {
		kind = "number"
	}
	o := pyjson.Obj("name", e.name, "label", e.label, "kind", kind, "known", e.known, "cut", e.cut,
		"p", pyjson.OrNull(e.p), "q", pyjson.OrNull(e.q), "held", e.held)
	if e.chosenIn != nil {
		o.Set("chosen", pyjson.Obj("in", *e.chosenIn, "difference", pynum.Round(e.difference, 3)))
	}
	if e.why != "" {
		o.Set("why", e.why)
	}
	if t := e.tested; t != nil {
		o.Set("tested", pyjson.Obj("in", t.in, "out", t.out, "mean_in", pynum.Round(t.meanIn, 3),
			"mean_out", pynum.Round(t.meanOut, 3), "difference", pynum.Round(t.apart, 3)))
		o.Set("same_sign", e.sameSign).Set("said", e.said)
	}
	return o
}

// fdr gives Benjamini–Hochberg's q-values over the features tested on later days.
func fdr(found []*entry) {
	var tried []*entry
	for _, e := range found {
		if e.p != nil {
			tried = append(tried, e)
		}
	}
	slices.SortStableFunc(tried, func(a, b *entry) int { return cmp.Compare(*a.p, *b.p) })
	running := 1.0
	for rank := len(tried); rank > 0; rank-- {
		e := tried[rank-1]
		running = math.Min(running, *e.p*float64(len(tried))/float64(rank))
		q := pynum.Round(running, 4)
		e.q = &q
	}
}

func cutSaid(f feature, cut any, better bool) string {
	switch {
	case f.number && better:
		return f.label + " above " + pynum.General(cut.(float64), 6)
	case f.number:
		return f.label + " at " + pynum.General(cut.(float64), 6) + " or under"
	case better:
		return f.label + ": " + pytext.Str(cut)
	}
	return f.label + ": not " + pytext.Str(cut)
}

func counted(count int, noun string) string {
	if count == 1 {
		return strconv.Itoa(count) + " " + noun
	}
	return strconv.Itoa(count) + " " + noun + "s"
}

// Of says what separated a run's winners from its losers, known at entry, chosen on its first days and tested on the
// later ones. trades, signals and days are the run's files; barsOf gives the index's minutes of a day; signalDelay is
// the run's, in seconds.
func Of(trades, signals, runDays []*pyjson.Object, barsOf func(day string) []Bar, signalDelay float64, seed int64) (*pyjson.Object, error) {
	var names []string
	regimes := map[string]*pyjson.Object{}
	for _, one := range runDays {
		day, _ := one.Get("day").(string)
		if one.Get("status") == "tested" {
			names = append(names, day)
		}
		regimes[day] = object(one.Get("regime"))
	}
	slices.Sort(names)
	// Python's ids are compared as values, 1 and 1.0 being one.
	key := func(id any) string {
		if x, is := pyjson.Real(id); is {
			return pynum.Repr(x)
		}
		return pytext.ReprOf(id)
	}
	arrived := map[string]*float64{}
	for _, signal := range signals {
		var found *float64
		if at, ok := moment(signal.Get("arrived_at")); ok {
			found = &at
		}
		arrived[key(signal.Get("id"))] = found
	}
	tradedOn := map[string][]*pyjson.Object{}
	for _, trade := range trades {
		day, _ := trade.Get("day").(string)
		if slices.Contains(names, day) && trade.Get("performance_percent") != nil {
			tradedOn[day] = append(tradedOn[day], trade)
		}
	}
	var rows []row
	for _, day := range names {
		var bars []Bar
		if len(tradedOn[day]) > 0 {
			bars = barsOf(day)
		}
		for _, trade := range tradedOn[day] {
			var raised *float64
			if at := arrived[key(trade.Get("signal_id"))]; at != nil {
				before := *at - signalDelay
				raised = &before
			}
			known, err := tradeFeatures(trade, raised, bars, tradedOn[day], object(regimes[day]))
			if err != nil {
				return nil, err
			}
			rows = append(rows, row{day, real(trade.Get("performance_percent")), known})
		}
	}
	answer := pyjson.Obj("version", Version, "trades", len(rows), "days", len(names), "choose_share", chooseShare,
		"fdr_q", FDRQ, "left_out", leftOut, "features", []any{}, "held", []any{}, "too_few", nil, "exits", exitHints(trades))
	if len(rows) < leastTrades || len(names) < leastDays {
		answer.Set("too_few", fmt.Sprintf("%s over %s: %d trades over %d days at least are needed to choose a cut on some "+
			"days and test it on others", counted(len(rows), "trade"), counted(len(names), "day"), leastTrades, leastDays))
		return answer, nil
	}
	splitAt := max(1, min(len(names)-1, int(pynum.RoundInt(float64(len(names))*chooseShare))))
	answer.Set("choose_days", []any{names[0], names[splitAt-1]})
	answer.Set("test_days", []any{names[splitAt], names[len(names)-1]})
	chooseDays := names[:splitAt]
	var choosing, testing []row
	for _, r := range rows {
		if slices.Contains(chooseDays, r.day) {
			choosing = append(choosing, r)
		}
		if slices.Contains(names[splitAt:], r.day) {
			testing = append(testing, r)
		}
	}
	draw := pyrand.New(seed)
	var entries []*entry
	for _, f := range features {
		e := &entry{feature: f}
		entries = append(entries, e)
		for _, r := range rows {
			if r.features[f.name] != nil {
				e.known++
			}
		}
		cut, difference, found := choose(choosing, f)
		if !found {
			e.why = "no cut leaves enough trades on both sides on the days to choose on"
			continue
		}
		sign := -1.0
		if difference > 0 {
			sign = 1
		}
		chosen, _ := split(choosing, f, cut)
		chosenIn := len(chosen)
		e.cut, e.chosenIn, e.difference = cut, &chosenIn, difference
		in, out := split(testing, f, cut)
		if len(in) < leastTestSide || len(out) < leastTestSide {
			e.why = "too few trades on one side on the later days to test it"
			continue
		}
		meanIn, meanOut := pynum.FMean(results(in)), pynum.FMean(results(out))
		e.tested = &tested{len(in), len(out), meanIn, meanOut, meanIn - meanOut}
		p := pynum.Round(bootstrapP(in, out, sign, draw), 4)
		e.p = &p
		e.sameSign = (e.tested.apart > 0) == (difference > 0)
		e.said = cutSaid(f, cut, sign > 0)
	}
	fdr(entries)
	written, held := []any{}, []any{}
	for _, e := range entries {
		e.held = e.q != nil && *e.q <= FDRQ && e.sameSign
		written = append(written, e.object())
		if !e.held {
			continue
		}
		better := pynum.Round(e.tested.apart, 3)
		if pynum.Round(e.difference, 3) <= 0 {
			better = -better
		}
		held = append(held, pyjson.Obj("name", e.name, "said", e.said, "q", *e.q, "sentence", fmt.Sprintf(
			"%s: %s points a trade on the later days (%d trades against %d, q %s). "+
				"A hypothesis to test in an experiment, with the days it came from named.",
			e.said, pynum.Signed(better, 2), e.tested.in, e.tested.out, pynum.Fixed(*e.q, 2))))
	}
	return answer.Set("features", written).Set("held", held), nil
}

// ── the exits, in-sample ──

// exitHints is how many losers had first been up, how many winners first down: hints for what to sweep.
func exitHints(trades []*pyjson.Object) *pyjson.Object {
	var losers, winners []*pyjson.Object
	for _, trade := range trades {
		switch result := real(trade.Get("performance_percent")); {
		case result < 0:
			losers = append(losers, trade)
		case result > 0:
			winners = append(winners, trade)
		}
	}
	share := func(rows []*pyjson.Object, test func(*pyjson.Object) bool) any {
		if len(rows) == 0 {
			return nil
		}
		count := 0
		for _, trade := range rows {
			if test(trade) {
				count++
			}
		}
		return pynum.Round(float64(count)/float64(len(rows))*100, 1)
	}
	up, down := pyjson.Obj(), pyjson.Obj()
	for _, level := range []float64{1, 2, 3} {
		up.Set(pynum.General(level, 6), share(losers, func(t *pyjson.Object) bool { return real(t.Get("max_performance_percent")) >= level }))
	}
	for _, level := range []float64{3, 5} {
		down.Set(pynum.General(level, 6), share(winners, func(t *pyjson.Object) bool { return real(t.Get("min_performance_percent")) <= -level }))
	}
	return pyjson.Obj("losers", len(losers), "losers_up_first", up, "winners", len(winners), "winners_down_first", down,
		"in_sample", true)
}
