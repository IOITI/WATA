package record

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

// A portfolio is judged against its best member alone: ahead of it, it held; behind it, it did not; no further from it than
// chance, its days said neither.
func TestAPortfoliosCheckCounts(t *testing.T) {
	kept, checks := []*experiments.Experiment{}, &pyjson.Object{}
	for i, verdict := range []any{"ahead", "behind", "even", "too_early"} {
		id := string(rune('a' + i))
		kept = append(kept, &experiments.Experiment{ID: id, Family: "together", Verdict: experiments.Kept})
		checks.Set(id, pyjson.Obj("state", "ended", "verdict", verdict))
	}
	total := Of(kept, map[string]*pyjson.Object{"a": checks.In("a"), "b": checks.In("b"), "c": checks.In("c"), "d": checks.In("d")}).Total
	if total.Held() != 1 || total.Broken() != 1 || total.TooEarly() != 2 || total.NothingToJudge() != 0 {
		t.Errorf("held %d, broken %d, too early %d", total.Held(), total.Broken(), total.TooEarly())
	}
}
