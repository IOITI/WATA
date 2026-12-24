package dayindicator

import (
	"log/slog"
	"math"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// The version that raised most of a day's signals may be on none of those that name their script: the rule's is drawn.
func TestADaysScriptIsTheRulesWhenItsVersionsSignalsNameNone(t *testing.T) {
	scripts := pine.NewScripts(t.TempDir())
	source := "//@version=6\nindicator(\"One\")\nalertcondition(close > open, \"Long\", \"Long\")\n"
	script, err := scripts.Create(pine.Draft{Name: "One", Source: source})
	if err != nil {
		t.Fatal(err)
	}
	again := source + "// again\n"
	if script, err = scripts.Save(script.ID, script.Version, pine.Change{Source: &again}); err != nil {
		t.Fatal(err)
	}
	rules := &rulehistory.Store{Rules: pine.NewRules(scripts), History: rulehistory.New(scripts.Folder(), slog.New(slog.DiscardHandler))}
	fields, _ := pyjson.UnmarshalString(`{"name": "A rule", "asset": {"provider": "capital", "key": "US100"}, "side": "bid",
		"bars": {"type": "time", "timeframe": "1"}, "script": {"id": "` + script.ID + `", "version": 2}, "inputs": [],
		"alerts": [{"title": "Long", "action": "long"}], "alert_calls": "ignore", "indice": "us100"}`)
	loaded, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := rules.Create(fields.(*pyjson.Object), loaded.Revision, pine.Shadow, "")
	if err != nil {
		t.Fatal(err)
	}
	raised := func(version int, script any, at string) *pyjson.Object {
		return pyjson.Obj("script_id", script, "script_version", version, "bar_closed_at", at, "asset", "capital/US100", "side", "bid", "bars", "1")
	}
	parts, err := Source{Scripts: scripts, Rules: rules.Rules, History: rules.History}.RuleParts(Asked{
		RuleID: saved.Rule.ID, Begin: 1796601600, End: 1796688000, Moment: math.NaN(), // 7 December 2026
		Raised: []*pyjson.Object{raised(1, nil, "2026-12-07T10:00:00Z"), raised(1, nil, "2026-12-07T11:00:00Z"), raised(2, script.ID, "2026-12-07T12:00:00Z")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if parts.Script.Get("id") != script.ID || !pyjson.Equal(parts.Script.Get("version"), 1) {
		t.Errorf("drawn with version %v of %v", parts.Script.Get("version"), parts.Script.Get("id"))
	}
	if notes := string(pyjson.MustMarshal(parts.Notes, pyjson.Style{})); !strings.Contains(notes, "raised by versions 1, 2 of the script: drawn with version 1") {
		t.Error(notes)
	}
}
