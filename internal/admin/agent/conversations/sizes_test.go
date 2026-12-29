package conversations

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A family of bar sizes is asked about from its page, and shared as Claude's tools read it.
func TestAFamilyOfSizesIsASubject(t *testing.T) {
	agent := (&world{}).agent(t, t.TempDir())
	const run = "20261019-200000-abcdef"
	session := &told{calls: []*toldCall{{Tool: "backtest_result", Arguments: `{"run_id": "` + run + `", "part": "sizes"}`, Text: "R30 beside R60"}}}
	said, _, err := agent.shared(reader{t.Context(), session, 0}, "", pyjson.Obj("kind", "sizes", "id", run, "label", "Bar sizes, Cross"))
	if err != nil || session.wrong != nil || len(session.calls) > 0 || !strings.Contains(said, "R30 beside R60") || !strings.Contains(said, "Bar sizes, Cross") {
		t.Errorf("%q, %v, %v", said, err, session.wrong)
	}
}
