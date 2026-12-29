package researchpages

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

// The operator opens an experiment on a cause, under the checks Claude's go through.
func TestTheOperatorOpensAnExperimentOnACause(t *testing.T) {
	folder := t.TempDir()
	const strategy = "rule:00000000000a"
	p := &Pages{
		Journal: experiments.Open(filepath.Join(folder, "experiments.jsonl"), filepath.Join(folder, "lockbox.json"), nil),
		StrategyName: func(_ context.Context, asked string) (string, error) {
			if asked != strategy {
				return "", refuse.NotFoundf("No signal rule")
			}
			return "Cross", nil
		},
	}
	open := func(change func(*opening)) (*pyjson.Object, error) {
		in := &opening{}
		in.Body.Title, in.Body.Hypothesis, in.Body.Family = "Slower bars", "Slower bars whipsaw less", "bar sizes"
		in.Body.MotivatedBy, in.Body.Cause, in.Body.About = []string{"2026-01-05", "2026-01-07"}, "whipsaw", strategy
		if change != nil {
			change(in)
		}
		said, err := p.open((&http.Request{}).WithContext(t.Context()), in)
		found, _ := said.(*pyjson.Object)
		return found, err
	}
	opened, err := open(nil)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := p.Journal.Get(opened.Text("id"))
	if err != nil {
		t.Fatal(err)
	}
	if kept.MadeBy != "operator" || kept.Cause != "whipsaw" || kept.About != strategy || len(kept.MotivatedBy) != 2 ||
		kept.Object().Get("cause") != "whipsaw" || kept.Object().Get("about") != strategy {
		t.Errorf("%+v", kept)
	}
	for said, change := range map[string]func(*opening){
		"cause is one of": func(in *opening) { in.Body.Cause = "luck" },
		"No signal rule":  func(in *opening) { in.Body.About = "rule:00000000000b" },
		"about says whose days a cause was noted on": func(in *opening) { in.Body.Cause = "" },
		"'bar size' looks like the family":           func(in *opening) { in.Body.Family = "bar size" },
		"'luck' is not a figure criteria take": func(in *opening) {
			in.Body.Criteria = []any{pyjson.Obj("figure", "luck", "bound", "at_least", "value", 1)}
		},
	} {
		if _, err := open(change); err == nil || len(err.Error()) < len(said) || err.Error()[:len(said)] != said {
			t.Errorf("%q: %v", said, err)
		}
	}
	if _, err := open(func(in *opening) { in.Body.Family, in.Body.NewFamily = "bar size", true }); err != nil {
		t.Error(err)
	}
	// One that names no cause is what it always was.
	opened, err = open(func(in *opening) { in.Body.Cause, in.Body.About = "", "" })
	if err != nil {
		t.Fatal(err)
	}
	if kept, _ = p.Journal.Get(opened.Text("id")); kept.Object().Has("cause") || kept.Object().Has("about") {
		t.Errorf("%v", kept.Object())
	}
}
