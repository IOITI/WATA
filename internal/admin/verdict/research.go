package verdict

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/robustness"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/rules"
)

// What the experiment journal adds to a run of one of its experiments, kept beside the run and read by the bar: the
// deflated Sharpe ratio with the trials its family of ideas had been tried with until it, and the run's result without
// the days its experiment's idea came from. A hypothesis drawn from a few losing days, then tested on the same days, is
// fitted to them. Everything it reads is fixed once the run is done, so it is worked out once and kept.

const (
	// ResearchFile is where the figures are kept, in the run's folder.
	ResearchFile = "research.json"
	// researchVersion: a newer one works the figures out again.
	researchVersion = 1
	// The family's runs and sweep cells whose ratios measure how far its trials spread: fewer, and the spread a single
	// ratio has by chance is taken instead.
	minTrialCurves = 10
)

// DayPercent is a tested day and its result.
type DayPercent struct {
	Day     string
	Percent float64
}

// DayPercents are a finished run's tested days and their results, in order: its summary's curve.
func DayPercents(summary *pyjson.Object) []DayPercent {
	var found []DayPercent
	if summary == nil {
		return nil
	}
	for _, entry := range list(summary.Get("curve")) {
		point := object(entry)
		day, named := point.Get("day").(string)
		percent, is := pyjson.Real(point.Get("percent"))
		if named && is {
			found = append(found, DayPercent{day, percent})
		}
	}
	return found
}

func percentsOf(points []DayPercent) []float64 {
	percents := make([]float64, len(points))
	for i, point := range points {
		percents[i] = point.Percent
	}
	return percents
}

// momentOf is when the journal wrote the run down; for a run it never named (one made again), when it was asked.
func momentOf(runID string, experiment *experiments.Experiment, request *pyjson.Object, now func() time.Time) string {
	for _, run := range experiment.Runs {
		if run.Run == runID {
			return run.At
		}
	}
	moment, _, err := pytime.Parse(strings.ReplaceAll(pytext.Str(request.Get("asked_at")), "Z", "+00:00"))
	if err != nil {
		moment = now()
	}
	return moment.UTC().Format(pytime.Zulu)
}

// CurvesOf gives a run's daily results: one list, or one for each cell of a sweep.
type CurvesOf func(runID, kind string) [][]float64

// trialSharpes are the daily Sharpe ratios of the family's runs and sweep cells written down until moment: what its
// trials looked like.
func trialSharpes(all []*experiments.Experiment, family, moment string, curvesOf CurvesOf) []float64 {
	var found []float64
	for _, experiment := range all {
		if experiment.Family != family {
			continue
		}
		for _, run := range experiment.Runs {
			// A stress or a model check chooses nothing; a cell counted in its sweep already.
			if run.At > moment || run.Trials == 0 {
				continue
			}
			for _, days := range curvesOf(run.Run, run.Kind) {
				if ratio, ok := robustness.DailySharpe(days); ok {
					found = append(found, ratio)
				}
			}
		}
	}
	return found
}

// familyFigures are the run's deflated Sharpe ratio with its family's trials (null under 20 days), and what it rests on.
func familyFigures(percents []float64, trials int, sharpes []float64, family string) *pyjson.Object {
	days := len(percents)
	// The family's own spread only from ten ratios, and never under what one ratio measured on as many days spreads by
	// chance.
	own := false
	if len(sharpes) >= minTrialCurves && days > 1 {
		spread := pynum.PStdev(sharpes)
		own = pynum.Pow(spread, 2) > 1/float64(days-1)
	}
	var others []float64
	spread := "chance"
	if own {
		others, spread = sharpes, "family"
	}
	trials = max(1, trials)
	var probability, sharpe, expected any
	if found := robustness.DeflatedSharpe(percents, trials, others); found != nil {
		deflated := found.Object()
		probability, sharpe, expected = deflated.Get("probability"), deflated.Get("sharpe_daily"), deflated.Get("expected_max_sharpe_daily")
	}
	return pyjson.Obj("name", family, "trials", trials, "days", days, "probability", probability, "sharpe_daily", sharpe,
		"expected_max_sharpe_daily", expected, "spread", spread, "trial_curves", len(sharpes))
}

// motivatedFigures is the run's result with and without the days its idea came from; nil when its experiment names none.
func motivatedFigures(points []DayPercent, motivatedBy []any) *pyjson.Object {
	if len(motivatedBy) == 0 {
		return nil
	}
	named := map[string]bool{}
	var days []string
	for _, value := range motivatedBy {
		if day := pytext.Str(value); !named[day] {
			named[day] = true
			days = append(days, day)
		}
	}
	slices.Sort(days)
	inside := 0
	var others []float64
	for _, point := range points {
		if named[point.Day] {
			inside++
		} else {
			others = append(others, point.Percent)
		}
	}
	written := make([]any, len(days))
	for i, day := range days {
		written[i] = day
	}
	var without any
	if len(others) > 0 {
		without = rules.Compounded(others)
	}
	return pyjson.Obj("days", written, "in_run", inside, "with_percent", rules.Compounded(percentsOf(points)),
		"without_percent", without, "days_left", len(others))
}

// ResearchOf is what the journal adds to a finished run of one of its experiments; nil for a run of no experiment, or
// one whose experiment is not in the journal. now is the clock, used for a run that says no moment it was asked at.
func ResearchOf(runID string, request, summary *pyjson.Object, all []*experiments.Experiment, curvesOf CurvesOf,
	now func() time.Time) *pyjson.Object {
	wanted, _ := request.Get("experiment").(string)
	at := slices.IndexFunc(all, func(e *experiments.Experiment) bool { return e.ID == wanted })
	if at < 0 || request.Get("kind") != "run" {
		return nil
	}
	experiment := all[at]
	points := DayPercents(summary)
	moment := momentOf(runID, experiment, request, now)
	family := experiment.Family
	trials := experiments.TrialsUntil(all, family, moment)
	var motivated any
	if found := motivatedFigures(points, experiment.MotivatedBy); found != nil {
		motivated = found
	}
	return pyjson.Obj("version", researchVersion, "experiment", experiment.ID, "at", moment,
		"family", familyFigures(percentsOf(points), int(trials), trialSharpes(all, family, moment, curvesOf), family),
		"motivated", motivated)
}

// readObject is a file's object, nil when it is not there, cannot be read or holds something else.
func readObject(path string) *pyjson.Object {
	found, err := jsonfile.Object(path)
	if err != nil {
		return nil
	}
	return found
}

// curvesIn reads the runs' folders: a run's daily results, or each of a sweep's cells' (sweep.json).
func curvesIn(runsRoot string) CurvesOf {
	return func(runID, kind string) [][]float64 {
		folder := filepath.Join(runsRoot, runID)
		if kind != "sweep" {
			return [][]float64{percentsOf(DayPercents(readObject(filepath.Join(folder, "summary.json"))))}
		}
		var curves [][]float64
		for _, cell := range list(object(readObject(filepath.Join(folder, "sweep.json"))).Get("cells")) {
			var days []float64
			for _, entry := range list(object(cell).Get("curve")) {
				if row := list(entry); len(row) > 1 {
					if percent, is := pyjson.Real(row[1]); is {
						days = append(days, percent)
					}
				}
			}
			curves = append(curves, days)
		}
		return curves
	}
}

// Kept are the research figures kept beside a run, nil while there are none or another version worked them out.
func Kept(runsRoot, runID string) *pyjson.Object {
	found := readObject(filepath.Join(runsRoot, runID, ResearchFile))
	if found == nil || !pyjson.Equal(found.Get("version"), int64(researchVersion)) {
		return nil
	}
	return found
}

// WorkOut works out the research figures of a finished run of an experiment and keeps them beside it; nil for any other
// run.
func WorkOut(runsRoot, runID string, journal *experiments.Journal) (*pyjson.Object, error) {
	found, err := Found(runsRoot, runID, journal)
	if err != nil || found == nil {
		return nil, err
	}
	return found, jsonfile.Write(filepath.Join(runsRoot, runID, ResearchFile), found, pyjson.Style{Indent: 2})
}

// Found is what WorkOut would write, left unwritten.
func Found(runsRoot, runID string, journal *experiments.Journal) (*pyjson.Object, error) {
	folder := filepath.Join(runsRoot, runID)
	request := object(readObject(filepath.Join(folder, "request.json")))
	if !pyjson.Truthy(request.Get("experiment")) {
		return nil, nil
	}
	summary := readObject(filepath.Join(folder, "summary.json"))
	if summary == nil {
		return nil, nil
	}
	all, err := journal.Experiments()
	if err != nil {
		return nil, err
	}
	return ResearchOf(runID, request, summary, all, curvesIn(runsRoot), time.Now), nil
}
