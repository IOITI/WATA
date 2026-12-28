package rules

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

func limited(loss, stop int64, overshoot float64) DayLimit {
	return DayLimit{On: true, MaxLoss: pynum.Whole(loss), StopLoss: pynum.Whole(stop), Overshoot: overshoot}
}

// drawnDay trades one day, each trade losing what its stop and the allowance may lose at worst, and gives the account's
// result on it, in percent. most says how many turbos an order may have, given what the size makes it.
func drawnDay(draw *rand.Rand, limit DayLimit, most func(units int, left, ask float64) int) float64 {
	size := Size{FundsPercent: pynum.Whole(100), SafetyUnits: pynum.Whole(int64(draw.IntN(2)))}
	opened := 50 + draw.Float64()*5000
	worth := opened
	for range 1 + draw.IntN(12) {
		ask := pynum.Round(1+draw.Float64()*14, 2)
		units := most(size.Units(worth, ask, 1), limit.Left(worth, opened), ask)
		result := -limit.Risk() // half of them lose all that one is expected to
		if draw.IntN(2) == 0 {
			result += draw.Float64() * 0.25
		}
		worth += float64(float64(units)*ask) * result
	}
	return (worth/opened - 1) * 100
}

func TestNoDayEndsPastItsLimit(t *testing.T) {
	draw := rand.New(rand.NewPCG(1, 2))
	deepest, without := 0.0, 0.0
	for range 20_000 {
		limit := limited(-int64(5+draw.IntN(26)), -int64(3+draw.IntN(13)), float64(draw.IntN(5)))
		day := drawnDay(draw, limit, func(units int, left, ask float64) int { return min(units, limit.Most(left, ask)) })
		if past := day - limit.MaxLoss.Float(); past < -1e-6 {
			t.Fatalf("a day limited to %s%% ended at %.4f%%", limit.MaxLoss, day)
		}
		deepest = min(deepest, day)
		without = min(without, drawnDay(draw, limit, func(units int, _, _ float64) int { return units })-limit.MaxLoss.Float())
	}
	// The same days with whole orders go far past it: it is the size that holds them.
	if deepest > -20 || without > -20 {
		t.Errorf("the days drawn prove nothing: the deepest is %.1f%%, and %.1f points past its limit without the size", deepest, without)
	}
}

func TestTheFirstOrderOfADayIsWholeAndTheNextSmaller(t *testing.T) {
	limit := limited(-14, -8, 2)
	if share := limit.Share(1000, 1000); share != 1 {
		t.Errorf("the first order may use %v of the account", share)
	}
	if share := limit.Share(900, 1000); math.Abs(share-0.4444) > 0.0001 { // 40 of the 900 may go, at 10 %
		t.Errorf("after -10%%, the next may use %v of the account", share)
	}
	for _, c := range []struct {
		left, ask float64
		most      int
	}{{50, 5, 100}, {49.99, 5, 99}, {50, 10, 50}, {0.49, 5, 0}, {0.5, 5, 1}, {0, 5, 0}, {-3, 5, 0}} {
		if got := limit.Most(c.left, c.ask); got != c.most {
			t.Errorf("%v left buys %d turbos at %v, not %d", c.left, got, c.ask, c.most)
		}
	}
	if tight := limited(-9, -8, 2); math.Abs(tight.Share(1000, 1000)-0.9) > 1e-12 {
		t.Errorf("a limit under the stop leaves the first order at %v", tight.Share(1000, 1000))
	}
	if all := limited(-100, -100, 20); all.Risk() != 1 || all.Most(50, 5) != 10 {
		t.Errorf("a turbo loses %v of its price at most", all.Risk())
	}
	if none := limited(-14, 0, 0); none.Share(1000, 1000) != 1 || none.Most(1, 5) != math.MaxInt32 {
		t.Error("a position that is not expected to lose is held to a size")
	}
	if words := limit.NoRoom(0.31, 5); words != "No room left under the day's limit (-14%): 0.31 more may be lost today, and one turbo at "+
		"5.0 may lose 0.50 (its stop -8%, and 2 points for a late sale)" {
		t.Error(words)
	}
}

func TestTheLimitIsOffUnlessTrue(t *testing.T) {
	for _, c := range []struct {
		settings, refused string
		on                bool
		overshoot         float64
	}{
		{`{}`, "", false, 2},
		{`{"size_to_day_loss": null, "stop_overshoot_percent": null}`, "", false, 2},
		{`{"size_to_day_loss": true}`, "", true, 2},
		{`{"size_to_day_loss": true, "stop_overshoot_percent": 0}`, "", true, 0},
		{`{"size_to_day_loss": false, "stop_overshoot_percent": 3.5}`, "", false, 3.5},
		{`{"size_to_day_loss": 1}`, "size_to_day_loss must be true or false", false, 2},
		{`{"stop_overshoot_percent": -1}`, "stop_overshoot_percent must be between 0 and 20", false, -1},
		{`{"stop_overshoot_percent": 21}`, "stop_overshoot_percent must be between 0 and 20", false, 21},
		{`{"stop_overshoot_percent": "2"}`, "stop_overshoot_percent must be between 0 and 20", false, 2},
	} {
		read, err := pyjson.UnmarshalString(c.settings)
		if err != nil {
			t.Fatal(err)
		}
		settings := read.(*pyjson.Object)
		said := ""
		if err := CheckDayLimit(settings); err != nil {
			said = err.Error()
		}
		if said != c.refused {
			t.Errorf("%s: %q, not %q", c.settings, said, c.refused)
		}
		limit := DayLimitFrom(settings, pynum.Whole(-14), pynum.Whole(-8))
		if limit.On != c.on || limit.Overshoot != c.overshoot {
			t.Errorf("%s: %+v", c.settings, limit)
		}
	}
	if missing := DayLimitFrom(nil, pynum.Whole(-14), pynum.Whole(-8)); missing.On || strings.Contains(missing.MaxLoss.String(), "8") {
		t.Errorf("without a rule: %+v", missing)
	}
}
