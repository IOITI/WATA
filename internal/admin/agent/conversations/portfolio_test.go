package conversations

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// A portfolio is asked about from its page, by its name, and shared as Claude's tools read it.
func TestAPortfolioIsASubject(t *testing.T) {
	agent := (&world{}).agent(t, t.TempDir())
	asked := pyjson.Obj("kind", "portfolio", "id", "p0123abcd")
	if _, err := agent.subject(t.Context(), asked); !refuse.Is(err, refuse.NotPossible) {
		t.Errorf("without portfolios: %v", err)
	}
	agent.PortfolioName = func(id string) (string, error) {
		if id != "p0123abcd" {
			return "", refuse.NotFoundf("No portfolio %s", id)
		}
		return "Two sides", nil
	}
	subject, err := agent.subject(t.Context(), asked)
	if err != nil || subject.Get("label") != "Two sides" {
		t.Fatalf("%v, %v", subject, err)
	}
	if _, err := agent.subject(t.Context(), pyjson.Obj("kind", "portfolio", "id", "p00000000")); !refuse.Is(err, refuse.NotFound) {
		t.Errorf("of none: %v", err)
	}
	session := &told{calls: []*toldCall{{Tool: "portfolio", Arguments: `{"part": "one", "portfolio_id": "p0123abcd"}`, Text: "20 sessions together"}}}
	said, _, err := agent.shared(reader{t.Context(), session, 0}, "", subject)
	if err != nil || session.wrong != nil || len(session.calls) > 0 || !strings.Contains(said, "20 sessions together") || !strings.Contains(said, "Two sides (p0123abcd)") {
		t.Errorf("%q, %v, %v", said, err, session.wrong)
	}
}
