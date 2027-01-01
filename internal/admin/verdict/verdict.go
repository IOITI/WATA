// Package verdict says whether a run can be believed, check by check: the bar the research is held to, with a sweep's
// plateau and the figures the experiment journal adds to a run.
//
// Three places say the bar and are kept in step: the pages (admin_ui's verdict.ts), this package (the MCP tools, the AI
// agent, a conclusion of the experiment journal) and the MCP's instructions. verdictParity.json holds the pages and the
// server to the same checks, id and state. A run is read as the list of runs describes it: its headline and its
// research figures; the runs made from it, or for it, are found among the runs given, newest first.
package verdict

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// Fewer trades or days than these describe those days and nothing else.
	minTrades = 30
	minDays   = 20
	// The share of runs at random entries (%) a run must do better than.
	minBeaten = 95
	// The edge of the entries: the strongest horizon of five is picked, so 1 % for each (t of 2.6), with 95 % of random
	// moments beaten, and 10 signals with a price at least to say anything.
	edgeT        = 2.6
	edgeBeaten   = 95
	leastSignals = 10
	// A run whose trades rest on what was not recorded for more than this share (%) is not believed.
	maxPricedOffQuotes = 10
	// A sweep's choice: the probability it was fitted, and its deflated Sharpe ratio.
	maxOverfitting    = 0.5
	minDeflatedSharpe = 0.95
)

// The states of a check, which are the tones of a verdict too.
const (
	Pass = "pass"
	Open = "open"
	Fail = "fail"
)

const done = "done"

// Check is one thing a run is held to.
type Check struct{ ID, Label, State, Detail string }

// Object is the check as it is answered.
func (c Check) Object() *pyjson.Object {
	return pyjson.Obj("id", c.ID, "label", c.Label, "state", c.State, "detail", c.Detail)
}

// Verdict is what checks say together.
type Verdict struct{ Tone, Sentence string }

// Judgement is a run's checks and what they say together.
type Judgement struct {
	Checks  []Check
	Verdict Verdict
}

// Object is the judgement as it is answered.
func (j *Judgement) Object() *pyjson.Object {
	checks := make([]any, len(j.Checks))
	for i, check := range j.Checks {
		checks[i] = check.Object()
	}
	return pyjson.Obj("checks", checks, "verdict", pyjson.Obj("tone", j.Verdict.Tone, "sentence", j.Verdict.Sentence))
}

func state(run *pyjson.Object) any { return object(run.Get("status")).Get("state") }

// IsJudged says whether a run is judged at all: one not done, a stress sweep (of either kind), a model check, a forward
// check's run or a calibrated one (they judge another run, or live) is not.
func IsJudged(run *pyjson.Object) bool {
	if state(run) != done {
		return false
	}
	for _, key := range []string{"stress_of", "noise_of", "model_check_of", "forward_of", "calibrated_of"} {
		if pyjson.Truthy(run.Get(key)) {
			return false
		}
	}
	return true
}

// Judged is a run's checks and verdict; nil for a run not judged. runs are those listed with it, newest first.
func Judged(run *pyjson.Object, runs []*pyjson.Object) *Judgement {
	found := Checks(run, runs)
	if len(found) == 0 {
		return nil
	}
	return &Judgement{found, Of(found)}
}

// Checks are every check a done run is held to; none for what is not judged so.
func Checks(run *pyjson.Object, runs []*pyjson.Object) []Check {
	if !IsJudged(run) {
		return nil
	}
	headline, is := run.Get("headline").(*pyjson.Object)
	if !is {
		return nil
	}
	if run.Get("kind") == "sweep" {
		return sweepChecks(run, headline)
	}
	return singleChecks(run, headline, runs)
}

// failed says a check that failed, by its label, which is what it is called when it passes: "beats random entries" would read
// as the good news it is not. The pages say a run's with the same words (verdict.ts, held in step by verdictParity.json); the
// last ones are a portfolio's.
var failed = map[string]string{
	"Enough trades and days":                    "too few trades or days",
	"Priced at recorded quotes":                 "too many trades priced off the recorded quotes",
	"Beats random entries":                      "no better than random entries",
	"An edge in its entries":                    "no edge in its entries",
	"Survives its family's trials":              "possibly luck after so many trials of its family",
	"Holds without the days its idea came from": "nothing left without the days its idea came from",
	"Survives later and dearer fills":           "a loss with later and dearer fills",
	"Holds on days held out":                    "a poor choice on the days held out",
	"Its best stands on a plateau":              "its best value stands alone",
	"Little chance of overfitting":              "probably overfitted",
	"Its Sharpe ratio, deflated":                "possibly luck after so many trials",

	"Enough sessions":               "too few sessions or trades",
	"Its members, each alone":       "a member that cannot be believed alone",
	"Losing on different days":      "members that lose on the same days",
	"A smoother account":            "no smoother than its best member alone",
	"Against its best member alone": "makes less than its best member alone",
	"Without the days it came from": "nothing left without the days it came from",
}

func failedSaid(label string) string {
	if said, known := failed[label]; known {
		return said
	}
	return pytext.Lower(label)
}

// Of is what checks say together: a fail outweighs everything, a check left open is said.
func Of(found []Check) Verdict {
	var fails, open []string
	for _, check := range found {
		switch check.State {
		case Fail:
			fails = append(fails, failedSaid(check.Label))
		case Open:
			open = append(open, pytext.Lower(check.Label))
		}
	}
	switch {
	case len(fails) > 0:
		return Verdict{Fail, "Not to be believed yet: " + strings.Join(fails, ", ") + "."}
	case len(open) > 0:
		said := "one check is"
		if len(open) != 1 {
			said = fmt.Sprintf("%d checks are", len(open))
		}
		return Verdict{Open, "Nothing against it so far; " + said + " still open: " + strings.Join(open, ", ") + "."}
	}
	return Verdict{Pass, "It passes every check the research is held to."}
}

// newestStress is the newest stress sweep of a run.
func newestStress(runs []*pyjson.Object, id any) *pyjson.Object {
	for _, entry := range runs {
		if pyjson.Equal(entry.Get("stress_of"), id) {
			return entry
		}
	}
	return nil
}

// newestModelCheck is the newest model check that is done, whichever run it checks.
func newestModelCheck(runs []*pyjson.Object) *pyjson.Object {
	for _, entry := range runs {
		if pyjson.Truthy(entry.Get("model_check_of")) && state(entry) == done {
			return entry
		}
	}
	return nil
}

// Edge is the horizon that beats the random draws most, and whether it is an edge.
type Edge struct {
	Tone               string // "edge", "none" or "unknown"
	Minutes, T, Beaten any    // as the horizon holds them
}

// HeadlineEdge reads an edge's horizons: the one beating most random draws, the t-statistic deciding between equals
// (strongestOf of the pages' edge.ts); an edge takes 95 % of the draws beaten and a t of 2.6.
func HeadlineEdge(edge *pyjson.Object) Edge {
	var best *pyjson.Object
	orLowest := func(value any) float64 {
		if value == nil {
			return math.Inf(-1)
		}
		return real(value)
	}
	for _, entry := range list(edge.Get("horizons")) {
		row := object(entry)
		if real(or(row.Get("signals"), int64(0))) < leastSignals || row.Get("beaten") == nil {
			continue
		}
		if best == nil {
			best = row
			continue
		}
		beaten, kept := real(row.Get("beaten")), real(best.Get("beaten"))
		if beaten > kept || beaten == kept && orLowest(row.Get("t")) > orLowest(best.Get("t")) {
			best = row
		}
	}
	if best == nil {
		return Edge{Tone: "unknown"}
	}
	tone := "none"
	if real(best.Get("beaten")) >= edgeBeaten && real(best.Get("t")) >= edgeT {
		tone = "edge"
	}
	return Edge{tone, best.Get("minutes"), best.Get("t"), best.Get("beaten")}
}

// StressHolds says whether a stress sweep's run stays above zero with each order a step later and dearer, its cell one
// step along both axes; known is false when it has no figure there.
func StressHolds(sweep *pyjson.Object) (holds, known bool) {
	if sweep == nil {
		return false, false
	}
	axes := list(sweep.Get("axes"))
	if len(axes) < 2 {
		return false, false
	}
	width := len(list(object(axes[1]).Get("values")))
	cells := list(sweep.Get("cells"))
	total := func(i int) any { return object(object(cells[i]).Get("whole")).Get("total_percent") }
	if len(cells) == 0 || total(0) == nil || width+1 >= len(cells) || total(width+1) == nil {
		return false, false
	}
	return real(total(width+1)) > 0, true
}

type ranked struct {
	index int
	total float64
}

// rankedOn are a sweep's combinations with a total on a part of its days (tuning, held_out), the best first.
func rankedOn(sweep *pyjson.Object, part string) []ranked {
	var found []ranked
	for i, cell := range list(sweep.Get("cells")) {
		if total := object(object(cell).Get(part)).Get("total_percent"); total != nil {
			found = append(found, ranked{i, real(total)})
		}
	}
	// Stable, as the pages' sort is: equals keep their order.
	slices.SortStableFunc(found, func(a, b ranked) int { return cmp.Compare(b.total, a.total) })
	return found
}

// ChosenCell is the combination a sweep's grid would choose: the best on the days one may be chosen on, the first of
// equals.
func ChosenCell(sweep *pyjson.Object) (cell int, found bool) {
	if sweep == nil {
		return 0, false
	}
	tuning := rankedOn(sweep, "tuning")
	if len(tuning) == 0 {
		return 0, false
	}
	return tuning[0].index, true
}

// SweepHeld says whether a sweep's best combination on the days it may be chosen on stayed in the better half on the
// days held out; known is false without days held out, or without its figures there.
func SweepHeld(sweep *pyjson.Object) (held, known bool) {
	best, found := ChosenCell(sweep)
	if !found {
		return false, false
	}
	heldOut := rankedOn(sweep, "held_out")
	place := slices.IndexFunc(heldOut, func(entry ranked) bool { return entry.index == best })
	if place < 0 {
		return false, false
	}
	return place+1 <= (len(heldOut)+1)/2, true
}

func plural(count any, word string) string {
	if real(count) == 1 {
		return pytext.Str(count) + " " + word
	}
	return pytext.Str(count) + " " + word + "s"
}

func stateOf(passes bool) string {
	if passes {
		return Pass
	}
	return Fail
}

// unless adds what is said of a check that did not pass, a full stop being all a passing one needs.
func unless(state, why string) string {
	if state == Pass {
		return "."
	}
	return why
}

// trades is nil for a sweep.
func sampleCheck(trades, days any) Check {
	enough := (trades == nil || real(trades) >= minTrades) && real(days) >= minDays
	counted := plural(days, "day")
	if trades != nil {
		counted = plural(trades, "trade") + " over " + counted
	}
	detail := counted + "."
	if !enough {
		detail = fmt.Sprintf("%s: under %d trades or %d days, the figures describe those days and nothing else.",
			counted, minTrades, minDays)
	}
	return Check{"sample", "Enough trades and days", stateOf(enough), detail}
}

func codeCheck(run *pyjson.Object) Check {
	const label = "Made with today's code"
	switch {
	case !pyjson.Truthy(run.Get("stale")):
		return Check{"code", label, Pass, "Made with the code the admin runs now."}
	case pyjson.Truthy(run.Get("remade_by")):
		return Check{"code", label, Open, "Made with other code than the admin runs now, and made again on it since: " +
			"the run that did says what holds."}
	}
	return Check{"code", label, Open, "Made with other code than the admin runs now: make it again to see whether it still holds."}
}

func restsOnCheck(value any) Check {
	const label = "Priced at recorded quotes"
	restsOn, is := value.(*pyjson.Object)
	if !is {
		return Check{"data", label, Open, "Not counted: the run was made before what its trades rest on was."}
	}
	share := real(or(restsOn.Get("share_percent"), int64(0)))
	if share > maxPricedOffQuotes {
		return Check{"data", label, Fail, fmt.Sprintf("%s %% of its trades rest on what was not recorded: over %d %%.",
			pynum.General(share, 6), maxPricedOffQuotes)}
	}
	return Check{"data", label, Pass, pynum.General(share, 6) + " % of its trades rest on what was not recorded."}
}

// familyCheck is its daily results' Sharpe ratio, deflated by every trial its family of ideas had been tried with
// until it.
func familyCheck(research *pyjson.Object) (Check, bool) {
	family, is := research.Get("family").(*pyjson.Object)
	if !is {
		return Check{}, false
	}
	const label = "Survives its family's trials"
	probability, measured := number(family.Get("probability"))
	trials := or(family.Get("trials"), int64(1))
	name := pytext.Str(or(family.Get("name"), "its family"))
	if !measured {
		return Check{"family", label, Open, fmt.Sprintf("Not measured: it takes %d days of results to correct for the %s of %s.",
			minDays, plural(trials, "trial"), name)}, true
	}
	state := stateOf(probability >= minDeflatedSharpe)
	return Check{"family", label, state, fmt.Sprintf("%d %% likely to be real after the %s of %s%s",
		pynum.RoundInt(probability*100), plural(trials, "trial"), name,
		unless(state, fmt.Sprintf(" (%d %% is the bar): the best of so many tries looks this good by chance.",
			pynum.RoundInt(minDeflatedSharpe*100))))}, true
}

// motivatedCheck is whether its result needs the days its experiment's idea came from.
func motivatedCheck(research *pyjson.Object) (Check, bool) {
	motivated, is := research.Get("motivated").(*pyjson.Object)
	if !is {
		return Check{}, false
	}
	const label = "Holds without the days its idea came from"
	inside := or(motivated.Get("in_run"), int64(0))
	if real(inside) == 0 {
		return Check{"motivated", label, Pass, fmt.Sprintf("None of the %s its idea came from is among its days.",
			plural(int64(len(list(motivated.Get("days")))), "day"))}, true
	}
	without, known := number(motivated.Get("without_percent"))
	if !known {
		return Check{"motivated", label, Fail, "Every day it traded is one its idea came from: nothing else judges it."}, true
	}
	state := stateOf(without > 0)
	return Check{"motivated", label, state, fmt.Sprintf("Without the %s its idea came from: %s %%%s",
		plural(inside, "day"), pynum.Signed(without, 2), unless(state, ": the result needs the days that suggested it."))}, true
}

func singleChecks(run, headline *pyjson.Object, runs []*pyjson.Object) []Check {
	days := headline.Get("days")
	if days == nil {
		return nil
	}
	trades := or(headline.Get("trades"), int64(0))
	checks := []Check{sampleCheck(trades, days), restsOnCheck(headline.Get("rests_on"))}

	const randomLabel = "Beats random entries"
	if beaten := headline.Get("beaten"); beaten == nil {
		checks = append(checks, Check{"random", randomLabel, Open,
			"No random entries were set against it: nothing tells its entries from the exit rules."})
	} else {
		state := stateOf(real(beaten) >= minBeaten)
		checks = append(checks, Check{"random", randomLabel, state, fmt.Sprintf("Better than %s %% of %s runs at random entries%s",
			pynum.General(real(beaten), 6), pytext.Str(or(headline.Get("repetitions"), "its")),
			unless(state, fmt.Sprintf(": %d %% is the bar.", minBeaten)))})
	}

	const edgeLabel = "An edge in its entries"
	if measured, is := headline.Get("edge").(*pyjson.Object); !is {
		checks = append(checks, Check{"edge", edgeLabel, Open, "Not measured: the run was made before entries were."})
	} else if edge := HeadlineEdge(measured); edge.Tone == "unknown" {
		checks = append(checks, Check{"edge", edgeLabel, Open,
			fmt.Sprintf("Too few entry signals with a price to tell (fewer than %d at every horizon).", leastSignals)})
	} else {
		state := stateOf(edge.Tone == "edge")
		checks = append(checks, Check{"edge", edgeLabel, state, fmt.Sprintf(
			"At its strongest, after %s min: t %s, %s %% of random moments beaten%s",
			pytext.Str(edge.Minutes), pynum.Fixed(real(edge.T), 1), pynum.General(real(edge.Beaten), 6),
			unless(state, fmt.Sprintf(" (t %s and %d %% are the bar).", pynum.Repr(edgeT), edgeBeaten)))})
	}

	if research, is := run.Get("research").(*pyjson.Object); is {
		if check, is := familyCheck(research); is {
			checks = append(checks, check)
		}
		if check, is := motivatedCheck(research); is {
			checks = append(checks, check)
		}
	}

	checks = append(checks, stressCheck(newestStress(runs, run.Get("id"))))

	if run.Get("turbos") == "modelled" {
		found := newestModelCheck(runs)
		check := Check{"model", "Made-up turbos checked", Pass, "Checked on a run of the recorded turbos."}
		if found == nil {
			check.State, check.Detail = Open, "No run on recorded turbos has been made again on made-up ones: how far "+
				"these are from real turbos is not known."
		}
		checks = append(checks, check)
	}
	return append(checks, codeCheck(run))
}

func stressCheck(stress *pyjson.Object) Check {
	check := Check{ID: "stress", Label: "Survives later and dearer fills", State: Open}
	if stress == nil || stress.Len() == 0 {
		check.Detail = "Not stressed yet."
		return check
	}
	sweep, _ := object(stress.Get("headline")).Get("grid").(*pyjson.Object)
	holds, known := StressHolds(sweep)
	if known {
		check.State = stateOf(holds)
	}
	switch at := state(stress); {
	case at == "queued" || at == "running":
		check.Detail = "Being stressed."
	case at != done:
		check.Detail = "The stress did not finish: ask for it again."
	case known && holds:
		check.Detail = "Still above zero with each order a step later and dearer."
	case known:
		check.Detail = "Below zero with each order a step later and dearer: it lives on its own fills."
	default:
		check.Detail = "The stress gave no figure a step later and dearer."
	}
	return check
}

func sweepChecks(run, headline *pyjson.Object) []Check {
	grid, _ := headline.Get("grid").(*pyjson.Object)
	checks := []Check{sampleCheck(nil, or(headline.Get("days_tested"), int64(0)))}

	held, known := SweepHeld(grid)
	check := Check{"held-out", "Holds on days held out", Open, "No days were held out to tell."}
	switch {
	case known && held:
		check.State, check.Detail = Pass, "The best combination stayed in the better half on days that had no say in the choice."
	case known:
		check.State, check.Detail = Fail, "The best combination fell to the worse half on days that had no say in the choice."
	}
	checks = append(checks, check)

	if found := PlateauOfGrid(grid); found != nil {
		const label = "Its best stands on a plateau"
		best := found.BestTotal
		switch {
		case best <= 0:
			// Nothing gained for its neighbours to keep: told by the figures, not by this check.
			checks = append(checks, Check{"plateau", label, Open,
				"Its best made " + pynum.Signed(best, 2) + " %: no gain for its neighbours to keep."})
		case found.BestNeighboursMedian == nil:
			checks = append(checks, Check{"plateau", label, stateOf(!found.KnifeEdge), "Its best has no neighbour to judge it by."})
		default:
			knife := "."
			if found.KnifeEdge {
				knife = ": a knife edge, one step away most of it is gone."
			}
			checks = append(checks, Check{"plateau", label, stateOf(!found.KnifeEdge), fmt.Sprintf(
				"Its best (%s %%) has neighbours at %s %% at the median%s",
				pynum.Signed(best, 2), pynum.Signed(*found.BestNeighboursMedian, 2), knife)})
		}
	}

	const overfitting = "Little chance of overfitting"
	if probability, measured := number(object(headline.Get("pbo")).Get("probability")); !measured {
		checks = append(checks, Check{"overfitting", overfitting, Open, "Not measured: it takes 8 days."})
	} else {
		state := stateOf(probability <= maxOverfitting)
		checks = append(checks, Check{"overfitting", overfitting, state, fmt.Sprintf("A probability of %s that the best was fitted%s",
			pynum.Fixed(probability, 2), unless(state, " ("+pynum.Repr(maxOverfitting)+" at most)."))})
	}

	const deflatedLabel = "Its Sharpe ratio, deflated"
	deflated := object(headline.Get("deflated_sharpe"))
	if probability, measured := number(deflated.Get("probability")); !measured {
		checks = append(checks, Check{"deflated", deflatedLabel, Open, "Not measured: it takes 20 days to choose on."})
	} else {
		state := stateOf(probability >= minDeflatedSharpe)
		checks = append(checks, Check{"deflated", deflatedLabel, state, fmt.Sprintf("%d %% likely to be real after %s%s",
			pynum.RoundInt(probability*100), plural(or(deflated.Get("trials"), int64(1)), "trial"),
			unless(state, fmt.Sprintf(" (%d %% is the bar).", pynum.RoundInt(minDeflatedSharpe*100))))})
	}
	return append(checks, codeCheck(run))
}
