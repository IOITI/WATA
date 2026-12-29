package twoparts

import (
	"testing"

	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
)

func TestTheFirstPartIsAShareRoundedDown(t *testing.T) {
	for _, one := range []struct {
		units, share, first int
	}{
		{10, 50, 5}, {5, 50, 2}, {3, 50, 1}, {2, 50, 1}, {1, 50, 0}, // one turbo has no first part
		{3, 10, 1}, // one at least
		{3, 99, 2}, // all but one at most
		{100, 29, 29}, {0, 50, 0},
	} {
		rule := Rule{Target: pynum.Whole(3), Share: pynum.Whole(int64(one.share))}
		if first := rule.First(one.units); first != one.first {
			t.Errorf("%d %% of %d turbos: %d sold first, not %d", one.share, one.units, first, one.first)
		}
	}
}

func TestTheStopOfTheRestIsNeverUnderThePositionsOwn(t *testing.T) {
	own := pynum.Whole(-8)
	for _, one := range []struct {
		stop  string
		at    pynum.Number
		want  float64
		moved bool
	}{
		{PricePaid, pynum.Whole(-3), 0, true},
		{AResult, pynum.Real(-2.5), -2.5, true},
		{AResult, pynum.Whole(-12), -8, false},
		{Unchanged, pynum.Whole(-3), -8, false},
	} {
		stop, moved := Rule{Stop: one.stop, StopAt: one.at}.StopOf(own)
		if stop.Float() != one.want || moved != one.moved {
			t.Errorf("%s at %s: the stop is at %s, moved %v", one.stop, one.at, stop, moved)
		}
	}
}

// Bought at 10: 2 turbos sold at 10.40, 3 left.
func TestWhatIsLeftIsSoldOnItsOwnExitsThenOnTheDayOfBoth(t *testing.T) {
	rule := Rule{Target: pynum.Whole(4), Share: pynum.Whole(50), Stop: PricePaid}
	held := Position{Sold: 2, Left: 3, SoldAt: 10.4, Paid: 10}
	exits := &rules.Exits{StopLoss: pynum.Whole(-8), TakeProfit: pynum.Whole(20), DayTarget: pynum.Real(5),
		Trailing: rules.TrailingStop{On: true, Activation: pynum.Whole(6), Drawdown: pynum.Whole(3)}}
	zero := 0.0
	for _, one := range []struct {
		name      string
		bid, best float64
		day       *float64
		kind      string
		reason    string
	}{
		{"above the price paid", 10.01, 4, &zero, "", ""},
		{"back at the price paid", 10, 4, &zero, RestStop, "Stop of the rest (0%) hit at 0.0%"},
		{"far under it", 9.1, 4, &zero, RestStop, "Stop of the rest (0%) hit at -9.0%"},
		{"its take-profit", 12, 12, nil, rules.TakeProfit, "Takeprofit (20%) hit at 20.0%"},
		{"its trailing stop", 10.4, 7, &zero, rules.Trailing, "Trailing Stop: peak 7.0%, now 4.0% (dd 3.0% >= 3%)"},
		// 2 x 4 % and 3 x 5.6 % are 4.96 % together: not the day's 5 % yet, which the rest alone has passed.
		{"the day, before both make it", 10.56, 5.6, &zero, "", ""},
		{"the day, once both make it", 10.57, 5.7, &zero, rules.DayTarget, "Daily profit target (5.0%) potentially met (5.02%)"},
	} {
		exit, sold := rule.Decide(exits, held, one.bid, &one.best, one.day)
		if sold != (one.kind != "") || exit.Kind != one.kind || exit.Reason != one.reason {
			t.Errorf("%s: %q %q", one.name, exit.Kind, exit.Reason)
		}
	}
}

func TestAWinInItsFirstPartIsALossWhenTheRestLosesMore(t *testing.T) {
	held := Position{Sold: 1, Left: 3, SoldAt: 10.3, Paid: 10}
	if result := held.Result(9.2); result != -5.25 { // (3 - 3 x 8) / 4
		t.Errorf("a quarter sold at +3 %%, the rest at -8 %%: %v %%", result)
	}
}

func TestTheFirstTargetIsReachedAtIt(t *testing.T) {
	rule := Rule{Target: pynum.Real(2.5)}
	if _, reached := rule.Reached(2.49); reached {
		t.Error("reached before it was")
	}
	if exit, reached := rule.Reached(2.5); !reached || exit.Reason != "First target (2.5%) hit at 2.5%" || exit.Percent != 2.5 {
		t.Errorf("%+v", exit)
	}
	if (Rule{Target: pynum.Whole(0)}).On() || !rule.On() {
		t.Error("0 is a position sold whole")
	}
}
