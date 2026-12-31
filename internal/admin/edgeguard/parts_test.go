package edgeguard

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestOneSettingApartKeepsTheGuardFromActing(t *testing.T) {
	track := realTrack{"The live trades", &edgewatch.Judgement{Verdict: edgewatch.Broken, SettingsDiffer: []string{"stoploss_percent"}}}
	want := "the live settings are not its reference's (stoploss_percent); make the reference again under them"
	if got := track.unable(); got != want {
		t.Errorf("unable says %q, want %q", got, want)
	}
}

func TestARuleThatChangedKeepsTheGuardFromActingWhateverTheSettings(t *testing.T) {
	judgement := &edgewatch.Judgement{Verdict: edgewatch.Watch, RuleDiffers: []string{"script", "history"}, SettingsDiffer: []string{"stoploss_percent"}}
	want := "the rule no longer runs what its reference was made with (script, days of history); make a run from the rule and set it as its reference"
	if got := (realTrack{"The real trades of rule 'Mine'", judgement}).unable(); got != want {
		t.Errorf("unable says %q, want %q", got, want)
	}
}

func TestTheGuardIsOffWithoutARiskRule(t *testing.T) {
	for _, config := range []*pyjson.Object{
		pyjson.Obj(),
		pyjson.Obj("trade", pyjson.Obj("rules", []any{pyjson.Obj("rule_type", "day_trading", "rule_config", pyjson.Obj())})),
	} {
		if guardOn(config) {
			t.Errorf("on with %v", config)
		}
	}
}

func TestAnOwnersHeadCarriesItsModelsCone(t *testing.T) {
	model := edgewatch.Build([][]float64{{1, -1}, {2}, {}, {-1, 1}, {1}, {1}, {-2}, {1}, {1}, {1}, {1, 1}, {2, -1, 1, -2}}, nil, "run")
	cone := model.Object().Get("cone")
	if cone == nil {
		t.Fatal("the made model has no cone")
	}
	entry := &Entry{model: model}
	got, want := pyjson.MustMarshal(entry.head().Get("cone"), pyjson.Style{}), pyjson.MustMarshal(cone, pyjson.Style{})
	if !bytes.Equal(got, want) {
		t.Errorf("the head's cone is %.80s", got)
	}
}

func TestPruneKeepsTheModelsOfTheReferencesAlone(t *testing.T) {
	folder := t.TempDir()
	models := &Models{Folder: folder, made: map[string]*edgewatch.Model{"kept": {}, "gone": {}}}
	old := filepath.Join(folder, "kept-v0.json")
	for _, path := range []string{models.path("kept"), models.path("gone"), old} {
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	models.Prune(map[string]bool{"kept": true})
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	if len(left) != 1 || left[0] != filepath.Base(models.path("kept")) {
		t.Errorf("left %v", left)
	}
	if len(models.made) != 1 || models.made["kept"] == nil {
		t.Errorf("in memory %v", models.made)
	}
}

func TestAnAuditThatCannotBeWrittenIsLogged(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var logged strings.Builder
	watch := &Watch{Audit: filepath.Join(file, "audit.log"), AuditLog: slog.New(slog.NewTextHandler(&logged, nil))}
	watch.audit("entries_paused", "by the guard")
	if !strings.Contains(logged.String(), "Unable to write the audit entry to "+watch.Audit) {
		t.Errorf("logged %q", logged.String())
	}
}
