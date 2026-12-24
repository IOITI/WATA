package rulecheck

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestReadTested(t *testing.T) {
	share := 0.1234
	tested := &Tested{
		Settings:   pyjson.Obj("asset", "capital/US100"),
		Days:       []Run{{From: "a", To: "b", Bars: 3, Alerts: 1, Milliseconds: new(int64(12))}, {From: "c", To: "d"}},
		Alerts:     []Stat{{Title: "Long", Count: 9, Repeats: 8, Longest: 4, Share: &share}},
		SameBar:    []Pair{{Titles: [2]string{"Long", "Short"}, Bars: 2}},
		Candidates: []Candidate{{Title: "Up", Marked: 3}},
		Checkpoints: Checkpoints{
			Planned: 5, Run: 4, Skipped: 1, Stopped: true, WithAlerts: 2, Probed: 1,
			AtTheBar: []Checkpoint{{Bar: "x", Said: "one"}}, Earlier: []Checkpoint{{Bar: "y", Count: 2, Said: "two"}},
			PlotsDiffer: []string{"p"}, LiveTitles: []string{"Short"},
		},
		History: &History{Days: 3, Compared: 7, Differing: 1}, NaPlots: []string{"n"}, Warnings: []any{"careful"},
		Failure: &Failure{Message: "no", File: "script", Line: nil}, Spoken: "30 Oct", Seconds: &share,
	}
	want := pyjson.MustMarshal(tested.Object(), pyjson.Style{})
	kept, err := pyjson.Unmarshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if got := pyjson.MustMarshal(ReadTested(kept.(*pyjson.Object)).Object(), pyjson.Style{}); string(got) != string(want) {
		t.Fatalf("read back:\n%s\nkept:\n%s", got, want)
	}
}
