package livecheck

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A day on paper that says what its account did stands beside what the real account did, and any other as it always was.
func TestARealDayIsMeasuredAsItsPaperDay(t *testing.T) {
	paper := []*pyjson.Object{
		pyjson.Obj("day", "2026-10-14", "day_percent", -13.5, "on_account", true), pyjson.Obj("day", "2026-10-13", "day_percent", -19.0),
		pyjson.Obj("day", "2026-10-12", "day_percent", -3.0, "on_account", true),
	}
	real := map[string]float64{"2026-10-14": -19, "2026-10-13": -18, "2026-10-12": -4}
	found := LiveDays(paper, real, map[string]float64{"2026-10-14": -13.2, "2026-10-13": -11})
	for i, want := range []any{-13.2, -18.0, nil} {
		if got := found[i].Get("real_percent"); got != want {
			t.Errorf("%s: %v, not %v", found[i].Text("day"), got, want)
		}
	}
	if found[0].Get("on_account") != true || found[1].Has("on_account") {
		t.Error("the page is not told which days say what the account did")
	}
}
