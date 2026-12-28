package autopsy

import (
	"testing"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pynum"
)

// With orders sized to the day's loss, a day is what the account did of it: the second trade weighs what it was given.
func TestADayReplayedWithItsOrdersSized(t *testing.T) {
	day := []dayTrade{{result: -10}, {result: -10}, {result: -10}}
	s := settings.Default()
	s.MaxDayLoss, s.StopLoss, s.DayTarget, s.NoEntryAbove = pynum.Whole(-14), pynum.Whole(-8), pynum.Whole(5), pynum.Whole(5)
	for _, c := range []struct {
		sized  bool
		day    []dayTrade
		bound  string
		result float64
		target bool
	}{
		{false, day, resultsOnly, -19, false},
		// 4 points are left of the 14 after the first, at 10 % a turbo: 44.4 % of the account goes on the second. The day is then
		// at -19 % for the rules, one trade after the other, and stops there.
		{true, day, resultsOnly, -14, false},
		// The rules are at their target with 0.9 × 1.2 = 1.08; the account, half of it on the second, is not.
		{false, []dayTrade{{result: -10}, {result: 20}}, resultsOnly, 8, true},
		{true, []dayTrade{{result: -10}, {result: 20}}, resultsOnly, -2, true},
		{false, []dayTrade{{result: -10}, {result: -10, best: 20}}, bestFirst, 5, true},
		{true, []dayTrade{{result: -10}, {result: -10, best: 20}}, bestFirst, -3.33, true},
	} {
		s.SizeToDayLoss = c.sized
		r := dayRulesOf(&s)
		if result, target := replay(c.day, &r, c.bound, nil); result != c.result || target != c.target {
			t.Errorf("sized %v, %s: %v, at its target %v, not %v and %v", c.sized, c.bound, result, target, c.result, c.target)
		}
	}
	// Without the caps of the day nothing is held: the twin's orders are whole.
	s.MaxDayLoss = pynum.Whole(-100)
	r := dayRulesOf(&s)
	if result, _ := replay(day, &r, resultsOnly, nil); result != -27.1 {
		t.Errorf("without a limit, the day is at %v", result)
	}
}
