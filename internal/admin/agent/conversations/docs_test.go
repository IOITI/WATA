package conversations

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// A page of the documentation is asked about from itself, by its title, and shared as the agent's own tool reads it.
func TestAPageOfTheDocumentationIsASubject(t *testing.T) {
	agent := (&world{}).agent(t, t.TempDir())
	subject, err := agent.subject(t.Context(), pyjson.Obj("kind", "doc", "id", "trading/exits"))
	if err != nil || subject.Get("label") != "Exits" {
		t.Fatalf("%v, %v", subject, err)
	}
	for _, none := range []string{"trading/nowhere", "exits", "trading/exits/more", "../trading/exits"} {
		if _, err := agent.subject(t.Context(), pyjson.Obj("kind", "doc", "id", none)); !refuse.Is(err, refuse.NotFound) {
			t.Errorf("%s: %v", none, err)
		}
	}
	session := &told{calls: []*toldCall{{Tool: "docs_read", Arguments: `{"page": "trading/exits"}`, Text: "# Exits"}}}
	said, _, err := agent.shared(reader{t.Context(), session, 0}, "", subject)
	if err != nil || session.wrong != nil || len(session.calls) > 0 || !strings.Contains(said, "a page of WATA's documentation, Exits (trading/exits)") || !strings.HasSuffix(said, "# Exits") {
		t.Errorf("%q, %v, %v", said, err, session.wrong)
	}
}
