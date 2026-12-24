// Package reconciliation sets a run's trades beside those others made of the same signals: a replay's beside WATA's own
// positions, and the trades of a run on made-up turbos beside those of the recorded run it checks.
//
// How far a replay's results are from the real ones on the same signals is what to discount every other backtest by.
package reconciliation

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/trades"
)

// Report is a replay of the signals WATA received beside what WATA did with them: each trade with the position of the
// same signal, and those only one side made, with what the other side did of their signal.
type Report struct {
	pairs    []pair
	replayed []unpaired // the trades only the replay made, with what WATA did of their signal
	live     []unpaired // the positions only WATA had, with what the replay did of theirs
	figures  figures
}

// pair is a trade and WATA's position of the same signal, with how far the trade was from it. What there was too little
// to compare is nil.
type pair struct {
	uuid     string
	trade    *simulated.Trade
	position *pyjson.Object

	entryLate, exitLate *float64 // how many seconds after WATA it bought and sold, negative before it
	sameTurbo           *bool
	entryOff, exitOff   *float64 // its prices above WATA's, in percent of WATA's: the fill model's error
	result              *float64
	real                *pynum.Number
	sameExit            bool
}

type unpaired struct {
	uuid     string // empty when the signal has none
	trade    int
	position any
	fate     any
}

// notReplayed is what the replay did of a signal it did not have.
const notReplayed = "not_replayed"

// Of sets a replay's trades beside WATA's positions of the same signals: journal and positions are the rows its folder
// keeps of the trader's journal, which names the position each signal gave, and of the positions closed in those days.
func Of(made []*simulated.Trade, signals []*simulated.Signal, journal, positions []any) *Report {
	uuids, fates := map[int]string{}, map[string]string{}
	for _, signal := range signals {
		if uuid := text(signal.Detail.Get("signal_uuid")); signal.Source == simulated.FromJournal && uuid != "" {
			uuids[signal.ID], fates[uuid] = uuid, signal.Fate
		}
	}
	outcomes, gave := map[string]any{}, &pyjson.Object{}
	for _, row := range objects(journal) {
		uuid := text(row.Get("signal_uuid"))
		outcomes[uuid] = row.Get("outcome")
		if position := row.Get("position_id"); uuid != "" && pyjson.Truthy(position) {
			gave.Set(uuid, position)
		}
	}
	held := map[string]*pyjson.Object{}
	for _, position := range objects(positions) {
		held[pytext.Str(position.Get("position_id"))] = position
	}

	report, paired := &Report{}, map[string]bool{}
	for _, trade := range made {
		uuid := uuids[trade.SignalID]
		position, real := held[pytext.Str(gave.Get(uuid))]
		if uuid == "" || !real {
			report.replayed = append(report.replayed, unpaired{uuid: uuid, trade: trade.ID, fate: outcomes[uuid]})
			continue
		}
		report.pairs = append(report.pairs, pairOf(trade, position, uuid))
		paired[uuid] = true
	}
	for uuid, id := range gave.All() {
		if _, real := held[pytext.Str(id)]; !real || paired[uuid] {
			continue
		}
		fate, replayed := fates[uuid]
		if !replayed {
			fate = notReplayed
		}
		report.live = append(report.live, unpaired{uuid: uuid, position: id, fate: fate})
	}
	report.figures = figuresOf(report.pairs)
	return report
}

func pairOf(trade *simulated.Trade, position *pyjson.Object, uuid string) pair {
	found := pair{
		uuid: uuid, trade: trade, position: position,
		entryLate: late(trade.Entry.FilledAt, position.Get("execution_time_open")),
		exitLate:  late(trade.Exit.FilledAt, position.Get("execution_time_close")),
		entryOff:  off(trade.Entry.Price, position.Get("position_open_price")),
		exitOff:   off(trade.Exit.Bid, position.Get("position_close_price")),
		result:    rounded(trade.Result, 2),
		sameExit:  trades.ExitGroup(trade.Exit.Reason) == trades.ExitGroup(text(position.Get("position_close_reason"))),
	}
	if uic := position.Get("instrument_uic"); uic != nil {
		bought, known := pyjson.Number(uic)
		found.sameTurbo = new(known && trade.Turbo.UIC != nil && float64(*trade.Turbo.UIC) == bought)
	}
	if real, known := pyjson.Kept(position.Get("position_total_performance_percent")); known {
		if real.IsWhole() {
			found.real = &real
		} else if cents := rounded(real.Float(), 2); cents != nil {
			found.real = new(pynum.Real(*cents))
		}
	}
	return found
}

// late is how many seconds after WATA the replay did something, to the tenth.
func late(replay string, real any) *float64 {
	at, known := moment(replay)
	wata, kept := moment(real)
	if !known || !kept {
		return nil
	}
	return rounded(at-wata, 1)
}

// off is how far a price of the replay is above the real one, in percent of the real one.
func off(price float64, real any) *float64 {
	paid, known := pyjson.Number(real)
	if !known || paid == 0 {
		return nil
	}
	return rounded((price/paid-1)*100, 2)
}

// moment reads a time of a row: a number of seconds, or a date and hour written in any way, UTC's when it names no zone.
func moment(value any) (at float64, known bool) {
	written, is := value.(string)
	if !is {
		return pyjson.Real(value)
	}
	read, _, err := pytime.Parse(strings.ReplaceAll(written, "Z", "+00:00"))
	if err != nil {
		return 0, false
	}
	return pytime.Timestamp(read), true
}

func objects(rows []any) []*pyjson.Object {
	read := make([]*pyjson.Object, 0, len(rows))
	for _, row := range rows {
		if one, is := row.(*pyjson.Object); is {
			read = append(read, one)
		}
	}
	return read
}

func text(value any) string {
	read, _ := value.(string)
	return read
}

// rounded is a figure as the files keep it, nil when it is no number.
func rounded(x float64, digits int) *float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return new(pynum.Round(x, digits))
}

// Object is the report as reconciliation.json has it.
func (r *Report) Object() *pyjson.Object {
	pairs := make([]*pyjson.Object, len(r.pairs))
	for i := range r.pairs {
		pairs[i] = r.pairs[i].object()
	}
	replayed := make([]*pyjson.Object, len(r.replayed))
	for i, one := range r.replayed {
		replayed[i] = pyjson.Obj("trade_id", one.trade, "signal_uuid", nil, "live_outcome", one.fate)
		if one.uuid != "" {
			replayed[i].Set("signal_uuid", one.uuid)
		}
	}
	live := make([]*pyjson.Object, len(r.live))
	for i, one := range r.live {
		live[i] = pyjson.Obj("signal_uuid", one.uuid, "position_id", one.position, "backtest_fate", one.fate)
	}
	return pyjson.Obj("summary", r.summary(), "pairs", pairs, "backtest_only", replayed, "live_only", live)
}

func (p *pair) object() *pyjson.Object {
	return pyjson.Obj(
		"signal_uuid", p.uuid, "trade_id", p.trade.ID, "position_id", p.position.Get("position_id"), "day", p.trade.Day,
		"direction", string(p.trade.Direction), "entry_seconds", pyjson.OrNull(p.entryLate), "exit_seconds", pyjson.OrNull(p.exitLate),
		"same_turbo", pyjson.OrNull(p.sameTurbo),
		"entry_price", pyjson.Obj("backtest", p.trade.Entry.Price, "real", p.position.Get("position_open_price")),
		"exit_price", pyjson.Obj("backtest", p.trade.Exit.Bid, "real", p.position.Get("position_close_price")),
		"entry_price_percent", pyjson.OrNull(p.entryOff), "exit_price_percent", pyjson.OrNull(p.exitOff),
		"result", pyjson.Obj("backtest", pyjson.OrNull(p.result), "real", pyjson.OrNull(p.real)),
		"exit", pyjson.Obj("backtest", p.trade.Exit.Reason, "real", text(p.position.Get("position_close_reason"))),
		"same_exit", p.sameExit,
	)
}

// figures are the comparison in numbers, a percentage where nothing else is said. One there is nothing to work out from
// is nil.
type figures struct {
	meanDifference, medianDifference *float64 // the replay's results less the real ones, in points
	correlation                      *float64
	sameExit, sameTurbo              *float64
	entryLate, exitLate              *float64 // seconds, in the middle
	entryOff, exitOff                *float64
	total, real                      *float64 // compounded, as a run's and a day's results are
}

func figuresOf(pairs []pair) figures {
	var replay, real, differences, entries, exits, entryOff, exitOff []float64
	turbos, sameTurbo, sameExit := 0, 0, 0
	for i := range pairs {
		one := &pairs[i]
		if one.result != nil && one.real != nil {
			replay, real = append(replay, *one.result), append(real, one.real.Float())
			differences = append(differences, *one.result-one.real.Float())
		}
		if one.sameTurbo != nil {
			turbos++
			sameTurbo += count(*one.sameTurbo)
		}
		sameExit += count(one.sameExit)
		entries, exits = with(entries, one.entryLate), with(exits, one.exitLate)
		entryOff, exitOff = with(entryOff, one.entryOff), with(exitOff, one.exitOff)
	}
	found := figures{
		medianDifference: median(differences, 3), correlation: correlation(replay, real, pynum.FMean),
		sameExit: share(sameExit, len(pairs)), sameTurbo: share(sameTurbo, turbos),
		entryLate: median(entries, 1), exitLate: median(exits, 2), entryOff: median(entryOff, 2), exitOff: median(exitOff, 2),
	}
	if len(differences) > 0 {
		found.meanDifference = rounded(pynum.FMean(differences), 3)
		found.total, found.real = rounded(rules.Compounded(replay), 2), rounded(rules.Compounded(real), 2)
	}
	return found
}

func (r *Report) summary() *pyjson.Object {
	return pyjson.Obj(
		"paired", len(r.pairs), "backtest_only", len(r.replayed), "live_only", len(r.live),
		"backtest_only_live_outcomes", tally(r.replayed), "live_only_backtest_fates", tally(r.live),
		"mean_result_difference", pyjson.OrNull(r.figures.meanDifference),
		"median_result_difference", pyjson.OrNull(r.figures.medianDifference), "correlation", pyjson.OrNull(r.figures.correlation),
		"same_exit_percent", pyjson.OrNull(r.figures.sameExit), "same_turbo_percent", pyjson.OrNull(r.figures.sameTurbo),
		"median_entry_seconds", pyjson.OrNull(r.figures.entryLate), "median_exit_seconds", pyjson.OrNull(r.figures.exitLate),
		"median_entry_price_percent", pyjson.OrNull(r.figures.entryOff), "median_exit_price_percent", pyjson.OrNull(r.figures.exitOff),
		"backtest_total_percent", pyjson.OrNull(r.figures.total), "real_total_percent", pyjson.OrNull(r.figures.real),
	)
}

// Headline is what the run's summary keeps of it: the figures, and what they say.
func (r *Report) Headline() *pyjson.Object {
	sentence := "No backtest trade could be set beside a real position of the same signal."
	switch found := r.figures; {
	case len(r.pairs) == 0:
	case found.total == nil:
		sentence = fmt.Sprintf("%d trades set beside WATA's positions of the same signals: none of these positions says what it made, "+
			"so the results cannot be compared; the same exit %s %% of the time.", len(r.pairs), pynum.Fixed(*found.sameExit, 0))
	default:
		sentence = fmt.Sprintf(
			"%d trades set beside WATA's positions of the same signals: the backtest made %s %% where WATA made %s %%, "+
				"%s points a trade in the middle; the same exit %s %% of the time.",
			len(r.pairs), pynum.Signed(*found.total, 2), pynum.Signed(*found.real, 2), pynum.Signed(*found.medianDifference, 2),
			pynum.Fixed(*found.sameExit, 0),
		)
	}
	return r.summary().Set("sentence", sentence)
}

func count(is bool) int {
	if is {
		return 1
	}
	return 0
}

func with(values []float64, value *float64) []float64 {
	if value == nil {
		return values
	}
	return append(values, *value)
}

// share is how many of them, in percent.
func share(count, of int) *float64 {
	if of == 0 {
		return nil
	}
	return rounded(float64(count)/float64(of)*100, 1)
}

func median(values []float64, digits int) *float64 {
	if len(values) == 0 {
		return nil
	}
	return rounded(pynum.Median(values), digits)
}

// tally counts what became of the signals, the most frequent first.
func tally(rows []unpaired) *pyjson.Object {
	var fates []string
	counts := map[string]int{}
	for _, row := range rows {
		fate := cmp.Or(text(row.fate), "unknown")
		if counts[fate]++; counts[fate] == 1 {
			fates = append(fates, fate)
		}
	}
	slices.SortStableFunc(fates, func(a, b string) int { return cmp.Compare(counts[b], counts[a]) })
	said := &pyjson.Object{}
	for _, fate := range fates {
		said.Set(fate, counts[fate])
	}
	return said
}

// correlation says how much two lists of results went together: nil under three of them, or when one of the lists never
// moves.
func correlation(a, b []float64, mean func([]float64) float64) *float64 {
	if len(a) < 3 {
		return nil
	}
	meanA, meanB := mean(a), mean(b)
	var together, squaresA, squaresB pynum.Accumulator
	for i := range a {
		offA, offB := a[i]-meanA, b[i]-meanB
		together.Add(float64(offA * offB))
		squaresA.Add(pynum.Pow(offA, 2))
		squaresB.Add(pynum.Pow(offB, 2))
	}
	spreadA, spreadB := math.Sqrt(squaresA.Sum()), math.Sqrt(squaresB.Sum())
	if spreadA <= 0 || spreadB <= 0 {
		return nil
	}
	return rounded(together.Sum()/(spreadA*spreadB), 3)
}
