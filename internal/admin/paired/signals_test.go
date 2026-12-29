package paired

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// signal is one of a bar of 2 November 2026 or of the day after, by its minute; trade 0 is none.
func signal(day, at, fate string, trade int, rule any) *pyjson.Object {
	var made any
	if trade > 0 {
		made = trade
	}
	return pyjson.Obj("day", day, "action", "long", "fate", fate, "rule", rule, "trade_id", made, "arrived_at", day+"T"+at+":04Z",
		"bar_time", day+"T"+at+":00Z", "alert", pyjson.Obj("title", "Up"))
}

func trades(percents ...float64) []*pyjson.Object {
	found := make([]*pyjson.Object, len(percents))
	for i, percent := range percents {
		found[i] = pyjson.Obj("id", i+1, "performance_percent", percent, "profit_loss", percent*10)
	}
	return found
}

func ruled(signal *pyjson.Object) bool { return signal.Get("rule") == "the_rule" }

const monday, tuesday = "2026-11-02", "2026-11-03"

func TestNothingIsPairedOnceADayPartedWays(t *testing.T) {
	one := Side{Signals: []*pyjson.Object{
		signal(monday, "09:00", "executed", 1, nil), signal(monday, "10:00", "failed", 0, "the_rule"),
		signal(monday, "11:00", "executed", 2, nil), signal(monday, "12:00", "executed", 3, nil), signal(tuesday, "09:00", "executed", 4, nil),
	}, Trades: trades(3, 1, -2, 5)}
	other := Side{Signals: []*pyjson.Object{
		signal(monday, "09:00", "executed", 1, nil), signal(monday, "10:00", "executed", 2, nil),
		signal(monday, "11:00", "refused", 0, "duplicate"), signal(monday, "12:00", "executed", 3, nil), signal(tuesday, "09:00", "executed", 4, nil),
	}, Trades: trades(2, -4, 7, 5)}
	found := BySignal(one, other, ruled)
	if len(found.Both) != 2 || len(found.Left) != 1 || len(found.After) != 2 || len(found.Parted) != 1 {
		t.Fatalf("%d of both, %d left out, %d after, parted %v", len(found.Both), len(found.Left), len(found.After), found.Parted)
	}
	// The rule itself left the second signal out: the day goes on. The third found a position still open in the other run alone.
	if found.Left[0].One != nil || found.Left[0].Other.Get("id") != 2 {
		t.Errorf("left out: %v", found.Left[0])
	}
	if found.Parted[monday] != monday+"T11:00:04Z" {
		t.Errorf("parted at %v", found.Parted)
	}
	if last := found.After[1]; last.One.Get("id") != 3 || last.Other.Get("id") != 3 {
		t.Error("a signal of both after that is not paired")
	}
	if points, euros := found.Both[0].Difference(); points != 1 || euros != 10 {
		t.Errorf("a difference of %v points and %v €", points, euros)
	}
}

func TestSignalsAreKnownByWhatTheyWereReceivedUnder(t *testing.T) {
	received := func(id string, trade int) *pyjson.Object {
		return signal(monday, "09:00", "executed", trade, nil).Set("signal_uuid", id)
	}
	// Two alerts of one bar, that WATA received under two names: each is its own.
	one := Side{Signals: []*pyjson.Object{received("a", 1), received("b", 2)}, Trades: trades(1, 2)}
	other := Side{Signals: []*pyjson.Object{received("b", 1), received("a", 2)}, Trades: trades(20, 10)}
	found := BySignal(one, other, ruled)
	if len(found.Both) != 2 {
		t.Fatalf("%d pairs", len(found.Both))
	}
	for _, both := range found.Both {
		if points, _ := both.Difference(); points != -9 && points != -18 {
			t.Errorf("a pair of two signals: %v", points)
		}
	}
	closing := signal(monday, "09:00", "closed", 0, nil).Set("action", "close-position")
	if found := BySignal(Side{Signals: []*pyjson.Object{closing}}, Side{}, ruled); len(found.Both)+len(found.After) != 0 {
		t.Error("a signal that closes bought something")
	}
}
