package luxalgo

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func TestWhatIsNotKnownOfARulesDaysIsNotSaid(t *testing.T) {
	for days, want := range map[string]string{
		`[]`:                      `0`,
		`[{"day": "2026-12-07"}]`: `null`, // a rule is judged over its trades since: no day says whether it left a range
		`[{"day": "2026-12-07", "outside": true}, {"day": "2026-12-04", "outside": false}]`: `1`,
	} {
		folder := t.TempDir()
		// As many runs as verdicts were read at once.
		runs := backtests{paper: object(t, `{"rules": {"r1": {"days": `+days+`}}}`)}
		for n := range 200 {
			runs.runs = append(runs.runs, pyjson.Obj("id", fmt.Sprintf("run%d", n), "source", pyjson.Obj("script", pyjson.Obj("id", "s1"))))
		}
		if err := os.WriteFile(filepath.Join(folder, "verdicts.json"), []byte(`{"rule:r1": {"tone": "mixed", "verdict": "So so."}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		kept := ids{scripts: []pine.Script{{ID: "s1", Name: "One", Version: 1}}, rules: []pine.Rule{{ID: "r1", Name: "A rule", Mode: pine.Shadow, Script: pine.Pin{ID: "s1"}}}}
		known, err := Knowledge{Scripts: kept, Rules: kept, Origins: originsOf{object(t, `{"s1": {"provider": "luxalgo", "slug": "one"}}`)},
			Compat: NewStore(folder), Agent: folder, Checks: summariesOf{}, Runs: runs, BacktestsOn: true}.Known([]string{"one"}, true)
		if err != nil {
			t.Fatal(err)
		}
		rules := known.In("one").Objects("rules")
		if len(rules) != 1 || written(rules[0].In("paper").Get("outside")) != want {
			t.Errorf("the days %s: %v, wanted %s outside", days, written(known.In("one").Get("rules")), want)
		}
		if len(rules) == 1 && rules[0].In("verdict").Len() == 0 {
			t.Error("the rule's verdict is not read past those of the runs")
		}
	}
}
