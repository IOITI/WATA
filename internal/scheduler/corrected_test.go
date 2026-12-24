package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rabbit"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way. The first
// turn of a service started on the eve of a change of the clocks, and an hour that falls on another day of UTC, are in
// TestAJobOfEveryDayIsDoneOnceADayAtItsHour.

func TestAnHourOfOneDigitIsOne(t *testing.T) {
	paris, err := pytime.Zone("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"9:55", "09:55", " 9:55 "} {
		if at, err := hourOf(text, paris); err != nil || at.Hour != 9 || at.Minute != 55 {
			t.Errorf("%q is read %v, %v", text, at.Clock, err)
		}
	}
	for _, text := range []string{"", "9h55", "9:55:30"} {
		if at, err := hourOf(text, paris); err == nil {
			t.Errorf("%q is read %v", text, at.Clock)
		}
	}
}

// Day trading alone closes the day at an hour. The rest is done all the same in another mode.
func TestAServiceWithoutDayTradingDoesTheRest(t *testing.T) {
	c, err := configured(`{"trade.config.trading_mode": "swing", "trade.rules": [
		{"rule_type": "allowed_indices", "rule_name": "a", "rule_config": {"indice_ids": {}}},
		{"rule_type": "market_closed_dates", "rule_name": "b", "rule_config": {"market_closed_dates": []}},
		{"rule_type": "signal_validation", "rule_name": "c", "rule_config": {"max_signal_age_seconds": 8}},
		{"rule_type": "market_hours", "rule_name": "d", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22, "risky_trading_start_hour": 21, "risky_trading_start_minute": 54}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	did := &diary{}
	s, err := newService(c, slog.New(did))
	if err != nil {
		t.Fatal(err)
	}
	if all := s.agenda(); len(all) != 5 || !slices.Contains(did.said(), "WARN: No close of the day: the configuration has no day_trading rule") {
		t.Errorf("%d jobs, and %q said", len(all), did.said())
	}
}

func TestWhatRabbitMQDoesNotTakeIsTriedAgain(t *testing.T) {
	s, did := aService(t, nil)
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		var back time.Time // when RabbitMQ is
		s.put = func(_ context.Context, queue rabbit.Queue, message []byte) error {
			if time.Now().Before(back) {
				return errors.New("nobody is there")
			}
			did.add(queue.Name, string(message))
			return nil
		}
		minutes := func(n int) {
			for range n {
				time.Sleep(time.Minute)
				s.sendAgain(t.Context())
			}
		}
		taken := func() (what []string) {
			for _, e := range did.events {
				if e[1] == rabbit.Ops.Name || e[1] == rabbit.Telegram.Name {
					at, _, _ := pytime.Parse(e[0])
					what = append(what, at.Sub(began).String()+" "+e[1])
				}
			}
			did.events = nil
			return what
		}

		back = began.Add(150 * time.Second)
		s.askReport(t.Context())
		time.Sleep(10 * time.Second)
		s.tell(t.Context(), "the disk is low")
		minutes(4)
		if got, want := taken(), []string{"3m10s trading-ops", "3m10s telegram_channel"}; !slices.Equal(got, want) {
			t.Errorf("once RabbitMQ is back, it has %q, not %q", got, want)
		}

		// Two hours after its hour, the day's report would be the next day's.
		back = time.Now().Add(24 * time.Hour)
		s.askReport(t.Context())
		minutes(125)
		if said := did.said(); len(s.untaken) != 0 || len(taken()) != 0 || !strings.HasPrefix(said[len(said)-1], "ERROR: Given up, RabbitMQ not having taken it for 2h0m0s: a message to channel trading-ops, ") {
			t.Errorf("%d are kept, and the last word is %q", len(s.untaken), said[len(said)-1])
		}
	})
}
