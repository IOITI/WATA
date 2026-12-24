package deploy

import (
	"errors"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func trading(hours string, others ...string) string {
	rules := `{"rule_type": "market_hours", "rule_config": ` + hours + `}`
	for _, other := range others {
		rules += ", " + other
	}
	return `{"trade": {"config": {"general": {"timezone": "Europe/Paris"}}, "rules": [` + rules + `]}}`
}

const (
	parisHours   = `{"trading_start_hour": 8, "trading_end_hour": 22}`
	newYorkHours = `{"trading_start_hour": 2, "trading_end_hour": 16, "timezone": "America/New_York"}`
)

func seconds(t *testing.T, text string) float64 {
	t.Helper()
	moment, err := time.ParseInLocation("2006-01-02 15:04:05", text, pytime.MustZone("Europe/Paris"))
	if err != nil {
		t.Fatal(err)
	}
	return pytime.Timestamp(moment)
}

func mayTrade(t *testing.T, config, paris string, days *market.DaysCalendar) bool {
	t.Helper()
	open, err := MayTrade(configuration(t, config), seconds(t, paris), days)
	if err != nil {
		t.Fatal(err)
	}
	return open
}

func TestADeployWaitsForAnOpenMarketAndForNoOther(t *testing.T) {
	closed := `{"rule_type": "market_closed_dates", "rule_config": {"market_closed_dates": ["24/11/2026"]}}`
	for _, c := range []struct {
		why, config, paris string
		calendar           *market.DaysCalendar
		open               bool
	}{
		{"a Wednesday afternoon", trading(parisHours), "2026-11-25 15:00:00", market.Days(), true},
		{"a second before the hours", trading(parisHours), "2026-11-25 07:59:59", market.Days(), false},
		{"their end", trading(parisHours), "2026-11-25 22:00:00", market.Days(), false},
		{"a Saturday", trading(parisHours), "2026-11-28 15:00:00", market.Days(), false},
		{"Thanksgiving", trading(parisHours), "2026-11-26 15:00:00", market.Days(), false},
		{"Thanksgiving, no calendar at hand", trading(parisHours), "2026-11-26 15:00:00", nil, true},
		{"the day after, before the early close", trading(parisHours), "2026-11-27 18:59:59", market.Days(), true},
		{"the day after, from the early close on", trading(parisHours), "2026-11-27 19:00:00", market.Days(), false},
		{"the same in New York's hours", trading(newYorkHours), "2026-11-27 19:00:00", market.Days(), false},
		{"a day the configuration closes", trading(parisHours, closed), "2026-11-24 15:00:00", market.Days(), false},
		// New York changed its clocks on 8 March and Paris on the 29th: 02:00 there is 07:00 here in between.
		{"New York's hours, the clocks of one side changed", trading(newYorkHours), "2026-03-09 07:00:00", market.Days(), true},
		{"New York's hours, before either changed", trading(newYorkHours), "2026-03-06 07:59:59", market.Days(), false},
		{"New York's hours, once both have", trading(newYorkHours), "2026-03-30 07:59:59", market.Days(), false},
		{"Paris's hours, whatever New York's clocks", trading(parisHours), "2026-03-09 07:00:00", market.Days(), false},
		{"no rule says the hours", `{}`, "2026-11-28 03:00:00", market.Days(), true},
		{"a zone that is none", trading(`{"trading_start_hour": 8, "trading_end_hour": 22, "timezone": "Mars/Olympus"}`), "2026-11-28 03:00:00", market.Days(), true},
		// The server's files know it by its capitals alone. Taken for Paris here, a deploy would go where Python holds it.
		{"a zone without its capitals", trading(`{"trading_start_hour": 8, "trading_end_hour": 22, "timezone": "europe/paris"}`), "2026-11-28 03:00:00", market.Days(), true},
	} {
		if open := mayTrade(t, c.config, c.paris, c.calendar); open != c.open {
			t.Errorf("%s (%s in Paris): open is %v", c.why, c.paris, open)
		}
	}
}

func TestWhatWaitsForTheDaysCloseDoesNotWaitOnAHoliday(t *testing.T) {
	config := configuration(t, trading(parisHours))
	open, err := MarketOpen(config, seconds(t, "2026-11-26 15:00:00"))
	if err != nil || !open {
		t.Errorf("the hours of Thanksgiving are a day's as another: %v, %v", open, err)
	}
	hours, err := TradingHours(config)
	if err != nil || hours.Zone.String() != "Europe/Paris" || hours.Start != 8 || hours.End != 22 {
		t.Errorf("the hours are %v, %v", hours, err)
	}
}

func TestAConfigurationNobodyCouldReadIsNoAnswer(t *testing.T) {
	config := configuration(t, `{"trade": {"config": {"general": "abc"}, "rules": [{"rule_type": "market_hours", "rule_config": `+parisHours+`}]}}`)
	var crash *Crash
	if open, err := MayTrade(config, 0, market.Days()); !errors.As(err, &crash) || crash.Kind != "AttributeError" || open {
		t.Errorf("read all the same: %v, %v", open, err)
	}
	if open, err := MarketOpen(config, 0); !errors.As(err, &crash) || open {
		t.Errorf("read all the same: %v, %v", open, err)
	}
	if near, err := SchedulerJobNear(config, 0); !errors.As(err, &crash) || near != "" {
		t.Errorf("read all the same: %q, %v", near, err)
	}
}

func TestTheSchedulerIsHeldAroundItsJobs(t *testing.T) {
	closing := func(at string) *pyjson.Object {
		return configuration(t, trading(newYorkHours, `{"rule_type": "day_trading", "rule_config": {"close_position_time": "`+at+`"}}`))
	}
	for paris, want := range map[string]string{
		"2026-11-25 21:52:59": "",
		"2026-11-25 21:53:00": "the close of the day at 15:55 (America/New_York)",
		"2026-11-25 21:57:00": "the close of the day at 15:55 (America/New_York)",
		"2026-11-25 21:57:01": "",
		"2026-11-25 22:01:00": "the daily report at 22:00 (Europe/Paris)",
		"2026-11-25 08:59:00": "the calendars' check at 09:00 (Europe/Paris)",
		// Between the two changes of the clocks, 15:55 in New York is 20:55 in Paris.
		"2026-10-27 20:55:00": "the close of the day at 15:55 (America/New_York)",
		"2026-10-27 21:55:00": "",
	} {
		if near, err := SchedulerJobNear(closing("15:55"), seconds(t, paris)); near != want || err != nil {
			t.Errorf("at %s in Paris: %q, %v", paris, near, err)
		}
	}
	// A minute after midnight, yesterday's; a minute before it, tomorrow's.
	midnight := configuration(t, `{"trade": {"rules": [{"rule_type": "day_trading", "rule_config": {"close_position_time": "23:59"}}]}}`)
	if near, _ := SchedulerJobNear(midnight, seconds(t, "2026-11-26 00:00:30")); near != "the close of the day at 23:59 (Europe/Paris)" {
		t.Errorf("past midnight: %q", near)
	}
	first := configuration(t, `{"trade": {"rules": [{"rule_type": "day_trading", "rule_config": {"close_position_time": "0:01"}}]}}`)
	if near, _ := SchedulerJobNear(first, seconds(t, "2026-11-25 23:59:30")); near != "the close of the day at 00:01 (Europe/Paris)" {
		t.Errorf("before midnight: %q", near)
	}
	// The trading zone is none, and the market's is one: the close of the day alone can be told.
	unknown := configuration(t, `{"trade": {"config": {"general": {"timezone": "Mars/Olympus"}}, "rules": [
		{"rule_type": "market_hours", "rule_config": `+newYorkHours+`}, {"rule_type": "day_trading", "rule_config": {"close_position_time": "15:55"}}]}}`)
	if near, err := SchedulerJobNear(unknown, seconds(t, "2026-11-25 21:55:00")); near != "the close of the day at 15:55 (America/New_York)" || err != nil {
		t.Errorf("without a trading zone: %q, %v", near, err)
	}
	for at, said := range map[string]string{"25:00": "hour must be in 0..23, not 25", "15:75": "minute must be in 0..59, not 75"} {
		if _, err := SchedulerJobNear(closing(at), 0); err == nil || err.Error() != said {
			t.Errorf("a close at %s: %v", at, err)
		}
	}
}

func TestTheRecordersAreHeldByADeployAlone(t *testing.T) {
	open := &Situation{PositionsOpen: new(int), MarketOpen: true}
	for _, recorder := range []string{"price_recorder", "capital_feed"} {
		if held := open.HoldsRestart(recorder); held != "" {
			t.Errorf("a restart of %s is held: %s", recorder, held)
		}
		if held := open.HoldsDeploy(recorder); held != "the market is open by WATA's hours, and the bars it would miss are never fetched again" {
			t.Errorf("a deploy of %s: %q", recorder, held)
		}
		if held := (&Situation{PositionsOpen: new(int)}).HoldsDeploy(recorder); held != "" {
			t.Errorf("a deploy of %s with the market closed is held: %s", recorder, held)
		}
	}
}

func TestADatabaseThatDoesNotAnswerHoldsWhatTrades(t *testing.T) {
	silent := &Situation{}
	for _, service := range Order {
		if held := silent.HoldsDeploy(service) == "the open positions cannot be read"; held != Trades(service) {
			t.Errorf("%s: held is %v", service, held)
		}
	}
	silent.PositionsListed = 2 // what Saxo lists counts all the same
	if held := silent.HoldsDeploy("trader"); held != "the open positions cannot be read; 2 positions open" {
		t.Errorf("the trader: %q", held)
	}
}
