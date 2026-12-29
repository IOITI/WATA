package prompts

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A portfolio is reviewed for what it is, not as a run.
func TestASkepticReviewsAPortfolioAsOne(t *testing.T) {
	asked := pyjson.Obj("id", "e1", "candidate", "p0123abcd", "family", "f", "hypothesis", "h")
	said := Skeptic(asked)
	if !strings.Contains(said, "kept portfolio p0123abcd") || !strings.Contains(said, "set_verdict on the portfolio") || strings.Contains(said, "backtest_days") {
		t.Error(said)
	}
	if said = Skeptic(asked.Set("candidate", "20261019-200000-abcdef")); !strings.Contains(said, "kept run 20261019") || !strings.Contains(said, "set_verdict on the run") {
		t.Error(said)
	}
}
