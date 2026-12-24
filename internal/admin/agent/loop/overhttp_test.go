//go:build conformance

package loop

import (
	"os"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/reference"
)

// conformance/test_agent_core.py runs this with a stand-in for the API and Python's conversation beside it.
func TestConversationOverHTTP(t *testing.T) {
	if os.Getenv(claude.StandIn) == "" {
		t.Skip("no stand-in for the Claude API: conformance/test_agent_core.py names one")
	}
	reference.Each(t, "conversations", func(q playedConversation) error { return compare(t, q, true) })
}
