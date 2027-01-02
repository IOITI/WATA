package backtests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A run made from a combination goes by its inputs' titles: the run's own, else those that whoever asks gives of the script.
// Until v1.12.0 it was named "Cross (in_1 40)", and a title that the run had was lost.
func TestACombinationIsNamedByTheTitlesOfItsInputs(t *testing.T) {
	const axes = `[{"kind": "input", "name": "in_0", "values": [8]}, {"kind": "input", "name": "in_1", "values": [40]},
		{"kind": "setting", "name": "stoploss_percent", "values": [-20]}]`
	request := strings.NewReplacer(`"kind": "run"`, `"kind": "sweep"`, `"sweep": null`, `"sweep": {"axes": `+axes+`}`, `%s`, ``,
		`{"id": "in_0", "value": 14}`, `{"id": "in_0", "var": "fast", "title": "Fast length", "value": 14}`).Replace(aRequest)
	runs := theRuns(t, 10, map[string]string{sized: request})
	tried := `{"axes": ` + axes + `, "cells": [{"values": [8, 40, -20]}]}`
	if err := os.WriteFile(filepath.Join(runs.runsRoot(), sized, sweepFile), []byte(tried), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, one := range []struct {
		name          string
		titles        *pyjson.Object
		called, title string // the run, and what it keeps of the second input
	}{
		{"given", pyjson.Obj("in_0", "Another", "in_1", " Slow\n length ", "in_9", "Not swept"), "Slow length 40", "Slow length"},
		{"none", nil, "in_1 40", ""},
		{"too long", pyjson.Obj("in_1", strings.Repeat("long ", 40)), "in_1 40", ""},
		{"no text", pyjson.Obj("in_1", 12), "in_1 40", ""},
	} {
		t.Run(one.name, func(t *testing.T) {
			made, err := runs.RunCell(sized, 0, one.titles, By{})
			if err != nil {
				t.Fatal(err)
			}
			if want := "Cross (Fast length 8, " + one.called + ", stoploss_percent -20)"; made.Text("name") != want {
				t.Errorf("it is named %q, not %q", made.Text("name"), want)
			}
			inputs := made.In("request").In("source").In("rule").Objects("inputs")
			if len(inputs) != 2 {
				t.Fatalf("it sets %d inputs, not 2", len(inputs))
			}
			if fast := inputs[0]; fast.Text("title") != "Fast length" || fast.Text("var") != "fast" || fast.Get("value") != int64(8) {
				t.Errorf("the input that the run had set is %s", pyjson.MustMarshal(fast, pyjson.Style{}))
			}
			if slow := inputs[1]; slow.Text("title") != one.title || slow.Get("value") != int64(40) {
				t.Errorf("the other is %s", pyjson.MustMarshal(slow, pyjson.Style{}))
			}
		})
	}
}
