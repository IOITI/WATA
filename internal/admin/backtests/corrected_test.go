package backtests

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// A run to be made again that is stopped from its own page is no longer asked, and a stress of it does not wait for good.
func TestARunToMakeAgainStoppedFromItsPageIsStopped(t *testing.T) {
	runs := New(Options{Folder: t.TempDir(), Prices: t.TempDir(), Config: filepath.Join("..", "..", "..", "etc", "config_example.json"), Code: "today",
		Workers: 1, Queued: 10, Longest: 365, Log: slog.New(slog.DiscardHandler), Publish: func(string, *pyjson.Object) {}})
	const old, stress = "20261201-080000-aaaaaa", "20261201-090000-bbbbbb"
	for id, of := range map[string]string{old: "", stress: `"stress_of": "` + old + `", `} {
		folder := filepath.Join(runs.runsRoot(), id)
		if err := os.MkdirAll(filepath.Join(folder, "sources"), 0o700); err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{
			"request.json":  `{` + of + `"from": "2026-10-13", "to": "2026-10-14", "indice": "us100", "source": {"kind": "journal"}}`,
			"settings.json": `{}`, "journal.json": `[]`, "status.json": `{"state": "done"}`,
			"summary.json": `{"made_with": {"code": "yesterday"}}`,
		} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := runs.Remake([]string{old, stress}); err != nil {
		t.Fatal(err)
	}
	if !runs.feedRemake() {
		t.Fatalf("none is given to the line: %s", pyjson.MustMarshal(runs.Remaking(), pyjson.Style{}))
	}
	entries := runs.readRemakes()
	made := entries.of(func(one *remake) bool { return one.run == old }).made
	if _, err := runs.Cancel(made); err != nil {
		t.Fatal(err)
	}
	if entry := runs.readRemakes().of(func(one *remake) bool { return one.run == old }); entry.state != stopped {
		t.Errorf("the run stopped is %q", entry.state)
	}
	runs.feedRemake()
	if entry := runs.readRemakes().of(func(one *remake) bool { return one.run == stress }); entry.state != failed || entry.why != "The run it was made from was not made again" {
		t.Errorf("its stress is %q: %s", entry.state, entry.why)
	}
}
