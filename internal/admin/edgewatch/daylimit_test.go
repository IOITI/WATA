package edgewatch

import (
	"math"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// The totals of a run whose orders are sized are on the account: what a trade made is read where the run says it.
func TestTheRandomEntriesOfARunOnTheAccount(t *testing.T) {
	baseline := pyjson.Obj("totals", []any{-14.0, -9.0, 0.0}, "trades", []any{int64(3), int64(2), int64(0)})
	whole, _ := randomMean(baseline, 0)
	if want := (math.Pow(0.86, 1.0/3) - 1 + math.Pow(0.91, 1.0/2) - 1) * 50; math.Abs(whole-want) > 1e-9 {
		t.Errorf("without its means, a trade made %v, not %v", whole, want)
	}
	if mean, found := randomMean(baseline.Set("mean_trade", []any{-6.5, -4.5, nil}), 8); !found || mean != -5.5 {
		t.Errorf("a trade made %v (%v), not -5.5", mean, found)
	}
}

// How much is staked, or whether an entry is, is not what a trade makes of its stake.
func TestTheDaysLimitDoesNotSetAReferenceApart(t *testing.T) {
	reference := pyjson.Obj("stoploss_percent", int64(-8), "size_to_day_loss", true, "stop_overshoot_percent", 2.0)
	live := pyjson.Obj("stoploss_percent", int64(-8), "size_to_day_loss", true, "stop_overshoot_percent", 3.0)
	if differ := SettingsDiffer(reference, live); len(differ) != 0 {
		t.Errorf("a reference is set apart for %v", differ)
	}
	if differ := SettingsDiffer(reference, live.Set("stoploss_percent", int64(-7))); len(differ) != 1 {
		t.Errorf("a reference made with another stop differs by %v", differ)
	}
}
