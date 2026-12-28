package tolive

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A run and config.json have the switch only while it is on: its row is there all the same, and never takes the limit off.
func TestTheDaysLimitOfARunIsApplied(t *testing.T) {
	const (
		config = `{"trade": {"rules": [{"rule_type": "risk_management", "rule_config": {"max_trades_per_day": 4, "stop_overshoot_percent": 3}}], "config": {}}}`
		off    = `{"max_day_loss": -20.0}`
		on     = `{"max_day_loss": -20.0, "size_to_day_loss": true, "stop_overshoot_percent": 3.0}`
	)
	run := func(kept string) *pyjson.Object {
		return object(t, `{"settings": `+kept+`, "changed": {"size_to_day_loss": true}}`)
	}
	const ofTheRun = `{"max_day_loss": -20.0, "size_to_day_loss": true, "stop_overshoot_percent": 1.5}`

	found := Compare(run(ofTheRun), object(t, config), object(t, off))
	if len(found.Rows) != 2 {
		t.Fatalf("%d rows: %s", len(found.Rows), text(found.Object()))
	}
	switched, points := found.Rows[0], found.Rows[1]
	if switched.Setting != sized || switched.Before != false || switched.After != true || !switched.Own || !switched.Applies() {
		t.Errorf("the switch: %+v", switched)
	}
	if points.Setting != allowance || points.Before != 3.0 || points.After != 1.5 || points.Own || !points.Applies() {
		t.Errorf("the allowance: %+v", points)
	}
	if said := Said(found.Rows, []string{sized}); !strings.HasSuffix(said, " off → on") {
		t.Errorf("the audit says %q", said)
	}
	placed, err := Apply(run(ofTheRun), object(t, config), object(t, off), []string{sized, allowance})
	if want := `{"max_trades_per_day": 4, "stop_overshoot_percent": 1.5, "size_to_day_loss": true}`; err != nil ||
		text(objectAt(ruleOf(placed, "risk_management"), "rule_config")) != want {
		t.Errorf("placed %s, %v", text(placed), err)
	}

	if none := Compare(run(on), object(t, config), object(t, on)); len(none.Rows) != 0 {
		t.Errorf("the same limit on both sides: %s", text(none.Object()))
	}
	if none := Compare(run(off), object(t, config), object(t, off)); len(none.Rows) != 0 {
		t.Errorf("no limit on either side: %s", text(none.Object()))
	}
	whole := Compare(run(off), object(t, config), object(t, on))
	if len(whole.Rows) != 1 || whole.Rows[0].Setting != sized || whole.Rows[0].Applies() {
		t.Errorf("a run whose orders were whole: %s", text(whole.Object()))
	}
}
