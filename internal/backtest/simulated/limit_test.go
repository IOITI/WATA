package simulated

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules/entrylimit"
	"github.com/IOITI/wata/internal/rules/twoparts"
)

// limited trades 100 € on a signal of 9:00:01, its turbo at 10 then: its order has the ask for a limit, takes ten seconds, so
// arrives at 9:00:11 to find the quote of 9:00:20, and waits 30 more, so until 9:00:41, cancelled at 9:00:51.
func limited(t *testing.T, change func(*settings.Settings), day *recorded.Day, events []Event) *Account {
	t.Helper()
	return parted(t, func(s *settings.Settings) {
		s.FirstTarget, s.OrderTime, s.LimitReference = pynum.Whole(0), pynum.Whole(10), entrylimit.OnAsk
		if change != nil {
			change(s)
		}
	}, day, events)
}

func TestAnEntryIsBoughtAtItsLimitOrUnder(t *testing.T) {
	for _, one := range []struct {
		name          string
		percent       float64
		prices        []quoted
		price         float64 // 0 when nothing is bought
		second, units int
		how           string
	}{
		{"at it as it arrives", 0.5, []quoted{{0, 10}, {20, 10.05}}, 10.05, 11, 9, OnArrival},
		{"under it as it arrives", 0, []quoted{{0, 10}, {20, 9.95}}, 9.95, 11, 10, OnArrival},
		{"a cent over it", 0.5, []quoted{{0, 10}, {20, 10.06}}, 0, 0, 0, ""},
		{"at the third quote", 0, []quoted{{0, 10}, {20, 10.2}, {30, 10.1}, {40, 10}}, 10, 50, 10, Later},
		{"a quote too late", 0, []quoted{{0, 10}, {20, 10.2}, {50, 9.9}}, 0, 0, 0, ""},
		{"a quote that stands still", -1, []quoted{{0, 10}}, 0, 0, 0, ""},
		{"a hole until it is over", 0, []quoted{{0, 10}, {20, 10.2}, {30, 0}, {60, 9.9}}, 0, 0, 0, ""},
		{"a limit far over buys fewer", 5, []quoted{{0, 10}, {20, 10}}, 10, 11, 9, OnArrival},
		{"and one under it more", -4, []quoted{{0, 10}, {20, 10}, {30, 9.5}}, 9.5, 40, 10, Later},
	} {
		day, events := path(one.prices, nil, bought)
		account := limited(t, func(s *settings.Settings) { s.LimitPercent = pynum.Real(one.percent) }, day, events)
		signal := account.Signals[0]
		if one.price == 0 {
			if signal.Fate != Failed || signal.Rule != entrylimit.NotReached || signal.Limit.Ended != entrylimit.RanOut || len(account.Trades) != 0 {
				t.Errorf("%s: %s, %s, its wait ended by %q", one.name, signal.Fate, signal.Rule, signal.Limit.Ended)
			}
			continue
		}
		if len(account.Trades) != 1 {
			t.Errorf("%s: nothing bought: %s", one.name, signal.Reason)
			continue
		}
		trade := account.Trades[0]
		if trade.Entry.Price != one.price || trade.Entry.FilledAt != at(one.second) || trade.Units != one.units || trade.Entry.Limit.Filled != one.how {
			t.Errorf("%s: %d at %v, %s, %s", one.name, trade.Units, trade.Entry.Price, trade.Entry.FilledAt, trade.Entry.Limit.Filled)
		}
	}
}

func TestAnOrderCancelledMayStillBeFilledUntilItIs(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {20, 10.2}, {40, 9.9}}, nil, bought)
	if trades := limited(t, nil, day, events).Trades; len(trades) != 1 || trades[0].Entry.FilledAt != at(50) {
		t.Errorf("a quote of 9:00:50 comes before the cancellation of 9:00:51: %+v", trades)
	}
}

func TestAWaitOfNothingFillsAtOnceOrNotAtAll(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {20, 10.05}, {30, 9.5}}, nil, bought, asked{12, "close-position"})
	account := limited(t, func(s *settings.Settings) { s.LimitWait = pynum.Whole(0) }, day, events)
	if signal := account.Signals[0]; signal.Rule != entrylimit.NotReached || signal.Reason != "Limit not reached: 10, the turbo offered at 10.05 as the order arrived" {
		t.Errorf("%s: %s", signal.Rule, signal.Reason)
	}
	if after := account.Signals[1]; after.DecidedAt != at(12) {
		t.Errorf("the trader is free at once: the next signal is read at %s", after.DecidedAt)
	}
}

func TestANewerSignalEndsTheWait(t *testing.T) {
	for action, fate := range map[string]string{"long": Executed, "short": Unpriced, "close-position": Ignored} {
		day, events := path([]quoted{{0, 10}, {20, 10.2}, {40, 9.9}}, nil, bought, asked{25, action})
		account := limited(t, nil, day, events)
		first, second := account.Signals[0], account.Signals[1]
		if first.Rule != entrylimit.NotReached || first.Limit.Ended != entrylimit.Signal ||
			first.Reason != "Limit not reached: 10, the turbo offered at 10.2 as the order arrived, at 10.2 at best in the 14 s it waited; a newer "+action+" came" {
			t.Errorf("%s: %s: %s", action, first.Limit.Ended, first.Reason)
		}
		// Heard at 25 s, and read once the order is cancelled, ten seconds later.
		if second.DecidedAt != at(35) || second.Fate != fate {
			t.Errorf("the %s is read at %s: %s", action, second.DecidedAt, second.Fate)
		}
	}
}

func TestTheClockEndsTheWait(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {20, 10.2}, {70, 9}}, nil, bought)
	hours := limited(t, func(s *settings.Settings) {
		s.LimitWait, s.RiskyHour, s.RiskyMinute = pynum.Whole(120), pynum.Whole(9), pynum.Whole(1)
	}, day, events).Signals[0]
	if hours.Limit.Ended != entrylimit.Hours || !strings.HasSuffix(hours.Reason, "in the 49 s it waited; no entry is taken from 09:01:00") {
		t.Errorf("%s: %s", hours.Limit.Ended, hours.Reason)
	}

	// The CPI of that day came at 14:30 in Paris: nothing is bought from five minutes before.
	const minute = (5*60 + 24) * 60
	day, events = path([]quoted{{0, 10}, {minute + 40, 10.2}, {minute + 80, 9}}, nil, asked{minute + 21, "long"})
	release := limited(t, func(s *settings.Settings) { s.LimitWait, s.News = pynum.Whole(120), true }, day, events).Signals[0]
	if release.Limit.Ended != entrylimit.Release || !strings.HasSuffix(release.Reason, "in the 29 s it waited; no entry is taken from 14:25:00, a US release being near") {
		t.Errorf("%s: %s", release.Limit.Ended, release.Reason)
	}
}

func TestAMarketOrderFollowsAWaitThatRanOut(t *testing.T) {
	market := func(s *settings.Settings) { s.LimitUnfilled = entrylimit.Market }
	day, events := path([]quoted{{0, 10}, {20, 10.2}, {60, 11.5}}, nil, bought)
	account := limited(t, market, day, events)
	if len(account.Trades) != 1 {
		t.Fatalf("nothing is bought: %s", account.Signals[0].Reason)
	}
	// Cancelled at 51 s, sized on the ask of 60 s, which pays for 8, and filled at 61 s.
	trade := account.Trades[0]
	if trade.Units != 8 || trade.Entry.Price != 11.5 || trade.Entry.FilledAt != at(61) || trade.Entry.Limit.Then != entrylimit.Market || trade.Entry.Limit.Filled != "" {
		t.Errorf("%d at %v, %s: %+v", trade.Units, trade.Entry.Price, trade.Entry.FilledAt, trade.Entry.Limit)
	}
	day, events = path([]quoted{{0, 10}, {20, 10.2}}, nil, bought, asked{25, "close-position"})
	if account = limited(t, market, day, events); len(account.Trades) != 0 {
		t.Error("none does when a newer signal ended it")
	}
}

func TestTheHarsherCasePaysTheLimit(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {20, 9.9}}, nil, bought)
	trade := limited(t, func(s *settings.Settings) { s.LimitPaid = entrylimit.AtLimit }, day, events).Trades[0]
	if trade.Entry.Price != 10 || trade.Entry.Ask != 9.9 || trade.Entry.Limit.Offered != 9.9 {
		t.Errorf("it pays %v of a turbo at %v", trade.Entry.Price, trade.Entry.Ask)
	}
}

func TestALimitMayBeCountedFromTheAskTheIndexSays(t *testing.T) {
	rising := func(second int) float64 { return 25000 + 20*float64(min(1, second/10)) }
	for name, index := range map[string]func(int) float64{entrylimit.OnIndex: rising, entrylimit.OnAsk: nil} {
		day, events := path([]quoted{{0, 10}, {20, 10.1}}, index, bought)
		signal := limited(t, func(s *settings.Settings) { s.LimitReference = entrylimit.OnIndex }, day, events).Signals[0]
		want := map[string]float64{entrylimit.OnIndex: 10.17, entrylimit.OnAsk: 10}[name] // 20 points at 0.0086 €
		if signal.Limit.Reference != name || signal.Limit.Price != want {
			t.Errorf("counted from the %s, the limit is %v", signal.Limit.Reference, signal.Limit.Price)
		}
	}
}

func TestAnEntryWithALimitMayBeSoldInTwoParts(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {20, 10.2}, {30, 10}, {600, 10.3}, {1200, 9.9}}, nil, bought)
	trade := limited(t, func(s *settings.Settings) { s.FirstTarget = pynum.Whole(3) }, day, events).Trades[0]
	if trade.Entry.Limit.Filled != Later || len(trade.Parts) != 2 || trade.Parts[0].Kind != twoparts.FirstTarget || trade.Result != 1 {
		t.Errorf("%+v", trade)
	}
}

func TestTheFilesSayTheLimitOnlyOfAnEntryThatHadOne(t *testing.T) {
	prices := []quoted{{0, 10}, {20, 10.2}, {40, 9.95}}
	day, events := path(prices, nil, bought)
	account := limited(t, nil, day, events)
	want := `{"reference": "ask", "counted_from": 10.0, "price": 10.0, "arrived_at": "` + at(11) + `", "offered": 10.2, "least": 9.95, ` +
		`"filled": "later", "ended": null, "over_at": "` + at(50) + `", "then": null}`
	for _, said := range []any{account.Trades[0].Object().In("entry").Get("limit"), account.Signals[0].Object().Get("limit")} {
		if got := string(pyjson.MustMarshal(said, pyjson.Style{})); got != want {
			t.Errorf("%s, not %s", got, want)
		}
	}
	day, events = path(prices, nil, bought)
	account = limited(t, func(s *settings.Settings) { s.LimitReference, s.SafetyUnits = entrylimit.Off, pynum.Whole(1) }, day, events)
	if account.Trades[0].Object().In("entry").Has("limit") || account.Signals[0].Object().Has("limit") {
		t.Error("an entry at the market says nothing of a limit")
	}
}

func TestWhatADrawAddsToAnOrderIsDrawnOnce(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {20, 10.2}, {30, 9.99}, {40, 9.97}}, nil, bought)
	trade := limited(t, func(s *settings.Settings) { s.Slippage = pynum.Real(0.02) }, day, events).Trades[0]
	if trade.Entry.Price != 9.99 || trade.Entry.FilledAt != at(50) {
		t.Errorf("9.99 and 0.02 more is over the limit, 9.97 and 0.02 is not: %v at %s", trade.Entry.Price, trade.Entry.FilledAt)
	}
}
