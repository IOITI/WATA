package verdict

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/experiments"
)

func objects(value any) []*pyjson.Object {
	var found []*pyjson.Object
	for _, entry := range list(value) {
		found = append(found, object(entry))
	}
	return found
}

func pair(value bool, known bool) any {
	if !known {
		return nil
	}
	return value
}

// namedAsItPasses says a verdict as the Python did, a failed check by the name it has when it passes: what the kept answers
// hold of each check beside it stays held. Its words now are verdictParity.json's (parity_test.go).
func namedAsItPasses(found *Judgement) *Judgement {
	var failed []string
	for _, check := range found.Checks {
		if check.State == Fail {
			failed = append(failed, pytext.Lower(check.Label))
		}
	}
	if len(failed) > 0 {
		found.Verdict.Sentence = "Not to be believed yet: " + strings.Join(failed, ", ") + "."
	}
	return found
}

func answer(fn string, given any) (any, error) {
	g := object(given)
	optionalObject, _ := given.(*pyjson.Object)
	switch fn {
	case "judged":
		if found := Judged(object(g.Get("run")), objects(g.Get("runs"))); found != nil {
			return namedAsItPasses(found).Object(), nil
		}
		return nil, nil
	case "edge":
		edge := HeadlineEdge(g)
		return pyjson.Obj("tone", edge.Tone, "minutes", edge.Minutes, "t", edge.T, "beaten", edge.Beaten), nil
	case "stress":
		return pair(StressHolds(optionalObject)), nil
	case "held":
		var chosen any
		if cell, found := ChosenCell(optionalObject); found {
			chosen = cell
		}
		return []any{chosen, pair(SweepHeld(optionalObject))}, nil
	case "criteria":
		return CriteriaMet(list(g.Get("criteria")), object(g.Get("run"))), nil
	case "figures":
		found := []any{}
		for _, figure := range CriteriaFigures() {
			found = append(found, optional(FigureOf(figure, g)))
		}
		return found, nil
	case "plateau":
		sweep, _ := g.Get("sweep").(*pyjson.Object)
		if found := PlateauOf(sweep, g.Get("walk")); found != nil {
			return found, nil
		}
		return nil, nil
	case "research":
		curves := object(g.Get("curves"))
		found := ResearchOf(g.Get("run").(string), object(g.Get("request")), object(g.Get("summary")),
			journalOf(objects(g.Get("journal"))), func(run, _ string) [][]float64 {
				var found [][]float64
				for _, curve := range list(curves.Get(run)) {
					days := []float64{}
					for _, value := range list(curve) {
						days = append(days, real(value))
					}
					found = append(found, days)
				}
				return found
			}, time.Now)
		if found != nil {
			return found, nil
		}
		return nil, nil
	case "worked":
		return workedOut(g)
	}
	panic(fn)
}

func journalOf(found []*pyjson.Object) []*experiments.Experiment {
	var journal []*experiments.Experiment
	for _, one := range found {
		e := &experiments.Experiment{ID: one.Get("id").(string), Family: one.Get("family").(string),
			MotivatedBy: list(one.Get("motivated_by"))}
		for _, run := range objects(one.Get("runs")) {
			trials, _ := pyjson.Whole(run.Get("trials"))
			e.Runs = append(e.Runs, experiments.Run{Run: run.Get("run").(string), Kind: run.Get("kind").(string),
				Trials: trials, At: run.Get("at").(string)})
		}
		for _, entry := range objects(one.Get("elsewhere")) {
			trials, _ := pyjson.Whole(entry.Get("trials"))
			e.Elsewhere = append(e.Elsewhere, experiments.Trials{Trials: trials, At: entry.Get("at").(string)})
		}
		journal = append(journal, e)
	}
	return journal
}

func workedOut(g *pyjson.Object) (any, error) {
	root, err := os.MkdirTemp("", "worked")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	for name, content := range object(g.Get("files")).All() {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(content.(string)), 0o644); err != nil {
			return nil, err
		}
	}
	run := g.Get("run").(string)
	journal := experiments.Open(filepath.Join(root, "journal.jsonl"), filepath.Join(root, "box.json"), nil)
	orNull := func(o *pyjson.Object) any {
		if o == nil {
			return nil
		}
		return o
	}
	before := Kept(root, run)
	found, err := WorkOut(root, run, journal)
	if err != nil {
		return nil, err
	}
	var written any
	if content, err := os.ReadFile(filepath.Join(root, run, ResearchFile)); err == nil {
		written = string(content)
	}
	return []any{orNull(before), orNull(found), written, orNull(Kept(root, run))}, nil
}

func TestTheBarIsPythons(t *testing.T) {
	for _, subject := range []string{"checks", "criteria", "plateau", "research", "worked"} {
		t.Run(subject, func(t *testing.T) { asked(t, subject, answer) })
	}
}

// A run its experiment never named (one made again) is dated by what was asked, and by the clock failing that.
func TestARunNobodyDatedIsDatedByTheClock(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) }
	experiment := &experiments.Experiment{ID: "e", Family: "f"}
	request := pyjson.Obj("experiment", "e", "kind", "run", "asked_at", "never")
	found := ResearchOf("r", request, nil, []*experiments.Experiment{experiment}, nil, now)
	if found.Get("at") != "2026-12-01T10:00:00Z" {
		t.Error(found.Get("at"))
	}
}

func TestWhatTheChecksSayTogether(t *testing.T) {
	for _, c := range []struct {
		states []string
		tone   string
		said   string
	}{
		{[]string{Pass, Pass}, Pass, "It passes every check the research is held to."},
		{[]string{Pass, Open}, Open, "Nothing against it so far; one check is still open: check b."},
		{[]string{Open, Open}, Open, "Nothing against it so far; 2 checks are still open: check a, check b."},
		{[]string{Fail, Open}, Fail, "Not to be believed yet: check a."},
	} {
		var checks []Check
		for i, state := range c.states {
			checks = append(checks, Check{Label: "Check " + string(rune('A'+i)), State: state})
		}
		if got := Of(checks); got.Tone != c.tone || got.Sentence != c.said {
			t.Error(c.states, got)
		}
	}
}
