package deploy

import (
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// Python counts the digits of the offset with those of the fraction, and the offset is lost.
func TestAMomentWithAFractionKeepsItsOffset(t *testing.T) {
	for text, want := range map[string]string{
		"2026-12-24T10:00:00.5+01:00":            "2026-12-24T09:00:00.5Z",
		"2026-12-24T10:00:00.123456789-05:30":    "2026-12-24T15:30:00.123456Z",
		"2026-12-24T10:00:00.123456+0200":        "2026-12-24T08:00:00.123456Z",
		"2026-12-24T10:00:00.1234567891Z":        "2026-12-24T10:00:00.123456Z",
		"2026-12-24T10:00:00.5":                  "2026-12-24T10:00:00.5Z",
		"2026-12-24T10:00:00.+01:00":             "2026-12-24T09:00:00Z",
		"2026-12-24T10:00:00.5+25:00":            "",
		"2026-12-24T10:00:00.5+01:00 and more 9": "",
	} {
		moment, is := Moment(text)
		if got := moment.UTC().Format(time.RFC3339Nano); is != (want != "") || is && got != want {
			t.Errorf("%s is %s, %v", text, got, is)
		}
	}
}

func TestAZoneSettingsThatHoldsNothingIsTheUsualZone(t *testing.T) {
	for _, general := range []string{"null", "{}", `""`, "[]", "0"} {
		hours, err := TradingHours(configuration(t, `{"trade": {"config": {"general": `+general+`}, "rules": [{"rule_type": "market_hours", "rule_config": `+parisHours+`}]}}`))
		if err != nil || hours.Zone.String() != "Europe/Paris" {
			t.Errorf("with %s the hours are %v, %v", general, hours, err)
		}
	}
}

// Python ends the deploy on it, and the console's page of restarts.
func TestAConfigurationNothingCanBeMadeOfHoldsBackAndIsSaid(t *testing.T) {
	const closed = "2026-11-28 03:00:00" // a Saturday, whatever the hours
	rule := func(general, close string) *pyjson.Object {
		return configuration(t, `{"trade": {"config": {"general": `+general+`}, "rules": [{"rule_type": "market_hours", "rule_config": `+parisHours+`},
			{"rule_type": "day_trading", "rule_config": {"close_position_time": "`+close+`"}}]}}`)
	}
	of := func(config *pyjson.Object) *Situation {
		s := &Situation{PositionsOpen: new(int)}
		s.Hours(config, seconds(t, closed), market.Days())
		return s
	}
	if s := of(rule(`{"timezone": "Europe/Paris"}`, "21:55")); s.MarketOpen || s.HoldsDeploy("trader")+s.HoldsDeploy("scheduler")+s.HoldsDeploy("price_recorder") != "" {
		t.Errorf("a usual one holds back: %+v", s)
	}
	odd := of(rule(`"abc"`, "21:55"))
	const why = "the market is taken for open, WATA's hours being unreadable in the configuration ('str' object has no attribute 'get')"
	if held := odd.HoldsRestart("trader"); held != why {
		t.Errorf("the trader is held by %q", held)
	}
	if held := odd.HoldsDeploy("price_recorder"); held != why+", and the bars it would miss are never fetched again" {
		t.Errorf("the recorder is held by %q", held)
	}
	if held := odd.HoldsRestart("telegram"); held != "" {
		t.Errorf("Telegram's service is held by %q", held)
	}
	late := of(rule(`{"timezone": "Europe/Paris"}`, "25:00"))
	if late.MarketOpen || late.HoldsRestart("trader") != "" || late.SchedulerJobNear != "" {
		t.Errorf("a close at 25:00 holds more than the scheduler: %+v", late)
	}
	if held := late.HoldsRestart("scheduler"); !strings.HasPrefix(held, "the hours of its jobs cannot be read in the configuration (") || !strings.HasSuffix(held, "): one may be near") {
		t.Errorf("the scheduler is held by %q", held)
	}
}

// Python takes a file of signal rules that it cannot read for one without a live rule.
func TestSignalRulesThatCannotBeReadHoldTheEngineBack(t *testing.T) {
	for _, c := range []struct {
		file string
		live int
		read bool
	}{
		{`{"rules": []}`, 0, true}, {`{"rules": [{"mode": "live"}, {"mode": "shadow"}, {}, {"mode": "live"}]}`, 2, true}, {`{}`, 0, false}, {`{"rules": null}`, 0, false},
		{`{"rules": {"a": {"mode": "live"}}}`, 0, false}, {`{"rules": ["x", {"mode": "live"}, null]}`, 1, false},
	} {
		if live, read := LiveRules(configuration(t, c.file)); live != c.live || read != c.read {
			t.Errorf("%s: %d live, %v", c.file, live, read)
		}
	}
	if _, read := LiveRules(nil); read {
		t.Error("a file that holds no object is read")
	}
	// Those that were read and are live are said, whatever the others are.
	if s := (&Situation{MarketOpen: true, LiveRules: 1, RulesUnread: true}); s.Object().Get("live_rules") != 1 ||
		s.HoldsRestart("ta_engine") != "1 live rule with the market open: a signal could be missed" {
		t.Errorf("with one live and one that cannot be read: %v, %q", s.Object().Get("live_rules"), s.HoldsRestart("ta_engine"))
	}
	s := &Situation{PositionsOpen: new(int), MarketOpen: true, RulesUnread: true}
	if held := s.HoldsRestart("ta_engine"); held != "the signal rules cannot be read, with the market open: one may be live" || s.HoldsDeploy("ta_engine") != held {
		t.Errorf("the engine is held by %q", held)
	}
	if s.Object().Get("live_rules") != nil {
		t.Errorf("the page is told of %v live rules", s.Object().Get("live_rules"))
	}
	if s.MarketOpen = false; s.HoldsDeploy("ta_engine") != "" {
		t.Error("they hold it back while the market is closed")
	}
}
