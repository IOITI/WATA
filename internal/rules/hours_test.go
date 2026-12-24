package rules

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestTheMarketIsOpenOnItsDaysAndInItsHours(t *testing.T) {
	hours, err := HoursFrom(
		pyjson.Obj("trading_start_hour", 8, "trading_end_hour", 22, "risky_trading_start_hour", 21, "risky_trading_start_minute", 30),
		pyjson.Obj("market_closed_dates", []any{"24/12/2026"}), time.UTC,
	)
	if err != nil {
		t.Fatal(err)
	}
	for moment, open := range map[string]bool{
		"2026-12-23T08:00": true, "2026-12-23T21:59": true, "2026-12-23T07:59": false, "2026-12-23T22:00": false,
		"2026-12-24T12:00": false, // the operator's
		"2026-12-25T12:00": false, // the US market's
		"2026-12-26T12:00": false, "2026-12-27T12:00": false,
	} {
		at, err := time.Parse("2006-01-02T15:04", moment)
		if err != nil {
			t.Fatal(err)
		}
		if hours.Open(at) != open {
			t.Errorf("at %s the market is said to be open: %t", moment, !open)
		}
	}
}

func TestTheHoursAreReadOnTheirOwnClockWhenTheyNameOne(t *testing.T) {
	named := func(zone string) (Hours, error) {
		return HoursFrom(pyjson.Obj("trading_start_hour", 8, "trading_end_hour", 16, "timezone", zone), &pyjson.Object{}, time.UTC)
	}
	hours, err := named("America/New_York")
	if at := time.Date(2026, 12, 23, 20, 30, 0, 0, time.UTC); err != nil || !hours.Open(at) {
		t.Errorf("half past three in New York is out of its hours, until four (%v)", err)
	}
	if hours, err := named(""); err != nil || hours.Zone != time.UTC {
		t.Errorf("without a clock of their own they are read on %s, not the trading one (%v)", hours.Zone, err)
	}
	if _, err := named("Mars/Olympus"); err == nil {
		t.Error("a clock that does not exist is taken")
	}
}
