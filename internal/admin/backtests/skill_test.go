package backtests_test

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/skill"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// The request that the Claude Desktop skill (skills/wata-backtest-optimizer) shows is one the server takes, and it changes
// what it says and nothing else.
func TestTheSkillsRequestIsTaken(t *testing.T) {
	scripts := pine.NewScripts(t.TempDir())
	script, err := scripts.Create(pine.Draft{Name: "Cross", Source: "//@version=6\nindicator(\"Cross\")\nalertcondition(close > open, \"In Long\", \"\")\n"})
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	runs := backtests.New(backtests.Options{
		Folder: folder, Prices: t.TempDir(), Config: example, Code: "today", Scripts: scripts, Workers: 1, Queued: 10, Longest: 365,
		Log: slog.New(slog.DiscardHandler), Publish: func(string, *pyjson.Object) {},
	})
	asked := skill.Example(t, skill.Text(t, "references/trial.md"), "source")
	asked.In("source").Set("script", pyjson.Obj("id", script.ID, "version", int64(1)))
	made, err := runs.Create(asked, backtests.Given{By: backtests.By{Maker: "claude", Through: "claude-mac"}})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(folder, "runs", made.Text("id"), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	read, err := pyjson.Unmarshal(content)
	if err != nil {
		t.Fatal(err)
	}
	kept := read.(*pyjson.Object)
	for name, value := range asked.In("changes").All() {
		if !pyjson.Equal(kept.In("settings").Get(name), value) {
			t.Errorf("%s is %v in the run, and %v was asked", name, kept.In("settings").Get(name), value)
		}
	}
	for name := range kept.In("changed").All() {
		if !asked.In("changes").Has(name) {
			t.Errorf("%s was changed, which was not asked", name)
		}
	}
}
