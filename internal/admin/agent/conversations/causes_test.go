package conversations

import (
	"context"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// A cause of a strategy's sessions is asked about from its page, and shared as the day map's tool reads it.
func TestACauseIsASubject(t *testing.T) {
	agent := (&world{}).agent(t, t.TempDir())
	const strategy = "rule:00000000000a"
	about := pyjson.Obj("kind", "cause", "id", strategy+"/stop_tight")
	if _, err := agent.subject(t.Context(), about); !refuse.Is(err, refuse.NotPossible) {
		t.Errorf("without the market days: %v", err)
	}
	agent.StrategyName = func(_ context.Context, asked string) (string, error) {
		if asked != strategy {
			return "", refuse.NotFoundf("No signal rule")
		}
		return "Cross", nil
	}
	found, err := agent.subject(t.Context(), about)
	if err != nil || found.Text("label") != "stop tight, Cross" || found.Text("id") != strategy+"/stop_tight" {
		t.Fatalf("%v, %v", found, err)
	}
	for id, kind := range map[string]refuse.Kind{
		"rule:00000000000b/stop_tight": refuse.NotFound, strategy + "/luck": refuse.Invalid, strategy: refuse.Invalid, "stop_tight": refuse.Invalid,
	} {
		if _, err := agent.subject(t.Context(), pyjson.Obj("kind", "cause", "id", id)); !refuse.Is(err, kind) {
			t.Errorf("%s: %v", id, err)
		}
	}
	session := &told{calls: []*toldCall{{
		Tool: "day_map", Arguments: `{"part": "causes", "about": "rule:00000000000a", "cause": "stop_tight"}`, Text: "its sessions",
	}}}
	said, _, err := agent.shared(reader{t.Context(), session, 0}, "", found)
	if err != nil || session.wrong != nil || len(session.calls) > 0 || !strings.Contains(said, "its sessions") || !strings.Contains(said, "stop tight, Cross") {
		t.Errorf("%q, %v, %v", said, err, session.wrong)
	}
}
