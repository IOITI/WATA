package edgewatch

import (
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pynum"
)

func TestPaperTradesThatAnotherScriptsBacktestLedToExpectMakeNoRuleReady(t *testing.T) {
	rank := pynum.Real(40)
	j := &Judgement{Verdict: AsExpected, N: 30, Rank: &rank}
	if unmet := ReadinessUnmet(j); len(unmet) != 0 {
		t.Fatalf("unmet %q", unmet)
	}
	j.RuleDiffers = []string{"script", "chart"}
	want := []string{"the rule no longer runs what its reference was made with (script, asset, side or bars): make a run from the rule and set it as its reference"}
	if unmet := ReadinessUnmet(j); !slices.Equal(unmet, want) {
		t.Errorf("unmet %q, want %q", unmet, want)
	}
}

func TestTheGuardDoesNotPauseOnAnotherScriptsBacktest(t *testing.T) {
	j := &Judgement{Verdict: Broken, N: 30, Tested: 30}
	if refusal := j.GuardRefusal(); refusal != "" {
		t.Fatalf("it does not pause: %s", refusal)
	}
	j.RuleDiffers = []string{"inputs"}
	if refusal := j.GuardRefusal(); refusal != "the rule no longer runs what its reference was made with (inputs)" {
		t.Errorf("why it does not pause: %q", refusal)
	}
}
