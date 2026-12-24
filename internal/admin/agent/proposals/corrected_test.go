package proposals

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func TestARangeIsWrittenInDecimalDigits(t *testing.T) {
	for _, bars := range []string{"R²", "R₁", "R⁰", "R6⁰", "R", "Rx"} {
		if _, err := pine.CheckBars(barsOf(bars)); err == nil || !strings.Contains(err.Error(), "Range bars are 1 to") {
			t.Errorf("%s: %v", bars, err)
		}
	}
	if bars := barsOf("r٦٠"); bars.Get("ticks") != 60 { // other scripts' digits are digits
		t.Error(bars.Get("ticks"))
	}
}

func TestARulesChangeAfterOnePutInTheEditorIsRefusedInWords(t *testing.T) {
	all := pyjson.Obj("p1", pyjson.Obj("status", Applied, "title", "Tighter", "result", pyjson.Obj("into_editor", true, "script_id", "s")))
	_, err := (&Proposals{}).applyRule(all, pyjson.Obj("changes", pyjson.Obj("after_proposal", "p1"), "rule", pyjson.Obj("id", "r")))
	if !refuse.Is(err, refuse.NotPossible) || !strings.Contains(err.Error(), "was put in the editor") {
		t.Error(err)
	}
}
