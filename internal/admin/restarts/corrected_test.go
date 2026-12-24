package restarts

import (
	"net/http"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/deploy"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// Of two restarts asked at one moment, both find no plan under way, and the second is told so by the plans themselves: a
// refusal, where Python answers a failure.
func TestTheSecondOfTwoRestartsIsRefusedInWords(t *testing.T) {
	p := paged(t, refusing(http.StatusInternalServerError, `{"detail": "Docker is gone"}`))
	p.Plans.mu.Lock()
	p.Plans.stop = func() {}
	p.Plans.mu.Unlock()
	if _, err := p.Plans.Start([]string{"telegram"}, false, "x"); !refuse.Is(err, refuse.NotPossible) || err.Error() != "A restart is already under way: one at a time" {
		t.Errorf("the second is answered %v", err)
	}
	p.Plans.mu.Lock()
	p.Plans.stop = nil
	p.Plans.mu.Unlock()
}

// Python answers the page of restarts with a failure while config.json is written oddly.
func TestAnOddConfigurationHoldsBackInWords(t *testing.T) {
	quiet := func(open, job string) string {
		return `{"positions_open": 0, "positions_listed": 0, "close_intents": [], "market_open": ` + open + `, "live_rules": 0, "backtests_running": 0, ` +
			`"study_running": false, "scheduler_job_near": ` + job + `, "agent_requests": 0}`
	}
	for _, odd := range []string{"[1]", "5", `{"trade": [1]}`, `{"trade": {"config": {"general": "x"}}}`} {
		at(t, "2026-10-24 10:00", odd, nil, quiet("true", "null"))
	}
	at(t, "2026-10-24 10:00", `{"trade": {"config": {"general": null}, "rules": [
		{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 9, "trading_end_hour": 16}},
		{"rule_type": "day_trading", "rule_config": {"close_position_time": "25:00"}}]}}`, nil, quiet("false", "null"))
}

func TestSignalRulesThatCannotBeReadAreNotSaidToBeNone(t *testing.T) {
	found := (&deploy.Situation{MarketOpen: true}).Object()
	if found.Get("live_rules") != 0 {
		t.Fatalf("%v live rules", found.Get("live_rules"))
	}
	at(t, "2026-10-23 10:00", hours, func(g *Guards) { g.LiveRules = func() (int, bool) { return 0, false } },
		`{"positions_open": 0, "positions_listed": 0, "close_intents": [], "market_open": true, "live_rules": null, "backtests_running": 0, `+
			`"study_running": false, "scheduler_job_near": null, "agent_requests": 0}`)
}
