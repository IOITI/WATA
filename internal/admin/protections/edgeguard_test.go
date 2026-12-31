package protections

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestTheEdgeGuardCannotActOnARuleThatChangedSinceItsReference(t *testing.T) {
	rule := pyjson.Obj("id", "a1b2c3d4e5f6", "mode", "live")
	facts := func(track *pyjson.Object) guardFacts {
		return guardFacts{enabled: true, on: true, riskRule: true, leastTrades: 20, entry: pyjson.Obj(
			"reference", pyjson.Obj("run_id", "20261001-100000-000001", "name", "Reference"), "tracks", pyjson.Obj("real", track))}
	}
	track := func() *pyjson.Object { return pyjson.Obj("verdict", "as_expected", "tested", 12, "sample", "few") }
	if said := edgeGuard(rule, facts(track())); said.Get("state") != pass {
		t.Fatalf("a rule that is what it was: %s", written(said))
	}
	said := edgeGuard(rule, facts(track().Set("rule_differs", []string{"script"})))
	want := "On, but it cannot act on this rule: the rule no longer runs what its reference was made with (script)."
	if said.Get("state") != fail || said.Text("detail") != want || said.In("link").Get("href") != "/backtests/new?rule=a1b2c3d4e5f6" {
		t.Errorf("%s, want %q", written(said), want)
	}
}
