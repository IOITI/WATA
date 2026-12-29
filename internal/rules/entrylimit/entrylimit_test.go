package entrylimit

import (
	"math"
	"testing"

	"github.com/IOITI/wata/internal/pynum"
)

func cents(price float64) float64 { return math.Floor(pynum.Round(price*100, 6)) / 100 }

func TestTheLimitIsOnATickAtItsPercentageOrUnder(t *testing.T) {
	for _, one := range []struct{ reference, percent, want float64 }{
		{10, 0, 10}, {10, 0.5, 10.05}, {10.03, 0.5, 10.08}, {10, -1, 9.9}, {9.99, -1, 9.89},
	} {
		if limit := (Rule{Percent: pynum.Real(one.percent)}).Price(one.reference, cents); limit != one.want {
			t.Errorf("%v %+v %%: a limit of %v, not %v", one.reference, one.percent, limit, one.want)
		}
	}
}

func TestWhatAnOrderPaysUnderItsLimit(t *testing.T) {
	for _, one := range []struct {
		paid          string
		offered, pays float64
		filled        bool
	}{
		{Live, 10.01, 0, false}, {Live, 10, 10, true}, {Live, 9.98, 9.98, true},
		{AtLimit, 10.01, 0, false}, {AtLimit, 9.98, 10, true},
	} {
		if pays, filled := (Rule{Paid: one.paid}).Pays(one.offered, 10); pays != one.pays || filled != one.filled {
			t.Errorf("%s, offered at %v: %v, %v", one.paid, one.offered, pays, filled)
		}
	}
}

func TestAnEntryWithoutItsLimitSaysWhy(t *testing.T) {
	for want, said := range map[string]string{
		"Limit not reached: 10, the turbo offered at 10.04 as the order arrived": Unreached(10, 10.04, 10.04, 0, ""),
		"Limit not reached: 10, the turbo offered at 10.04 as the order arrived, at 10.02 at best in the 30 s it waited; a newer short came": Unreached(10, 10.04, 10.02, 30,
			"a newer short came"),
	} {
		if said != want {
			t.Errorf("%q, not %q", said, want)
		}
	}
	if (Rule{}).On() || (Rule{Reference: Off}).On() || !(Rule{Reference: OnIndex}).On() {
		t.Error("a run made before the rule has none")
	}
}
