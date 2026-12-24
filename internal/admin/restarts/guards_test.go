package restarts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
)

const hours = `{"trade": {"config": {"general": {"timezone": "Europe/Paris"}}, "rules": [
	{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 9, "trading_end_hour": 16, "timezone": "America/New_York"}},
	{"rule_type": "day_trading", "rule_config": {"close_position_time": "15:55"}}]}}`

// guarded are the guards of a console at a moment in New York, over a configuration ("" for none on the disk).
func guarded(t *testing.T, at, config string) *Guards {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if config != "" {
		if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	then, err := time.ParseInLocation("2006-01-02 15:04", at, zone)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(then)) // the clock of a test starts in 2000
	return &Guards{
		ConfigPath: path,
		Positions:  func(context.Context) ([]*pyjson.Object, error) { return nil, nil },
		Beats:      func(context.Context) (map[string]health.Beat, error) { return nil, nil },
	}
}

// held is the situation as the page is given it.
func (g *Guards) said(t *testing.T) string {
	t.Helper()
	found, err := g.Situation(t.Context())
	if err != nil {
		return "raised " + err.Error()
	}
	return string(pyjson.MustMarshal(found.Object(), pyjson.Style{}))
}

func at(t *testing.T, moment, config string, change func(g *Guards), want string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		g := guarded(t, moment, config)
		if change != nil {
			change(g)
		}
		if got := g.said(t); got != want {
			t.Errorf("at %s the situation is\n%s, not\n%s", moment, got, want)
		}
	})
}

func one(n int) func() int { return func() int { return n } }

func monitored(ago time.Duration, figures *pyjson.Object) func(context.Context) (map[string]health.Beat, error) {
	return func(context.Context) (map[string]health.Beat, error) {
		return map[string]health.Beat{"trader": {At: time.Now(), Figures: pyjson.Obj("positions_listed", 9)}, "position_monitor": {At: time.Now().Add(-ago), Figures: figures}}, nil
	}
}

func TestTheSituationIsReadFromWhatTheConsoleSees(t *testing.T) {
	trying := pyjson.Obj("positions_listed", 2, "close_intents", []any{pyjson.Obj("position_id", 5001)})
	busy := func(g *Guards) {
		g.Positions = func(context.Context) ([]*pyjson.Object, error) { return make([]*pyjson.Object, 1), nil }
		g.Beats, g.LiveRules, g.Backtests, g.Requests = monitored(program.SilentAfter, trying), one(2), one(3), one(4)
		g.Study = func() bool { return true }
	}
	at(t, "2026-10-23 10:00", hours, busy, `{"positions_open": 1, "positions_listed": 2, "close_intents": ["5001"], "market_open": true, `+
		`"live_rules": 2, "backtests_running": 3, "study_running": true, "scheduler_job_near": null, "agent_requests": 4}`)
	quiet := func(open, job string) string {
		return `{"positions_open": 0, "positions_listed": 0, "close_intents": [], "market_open": ` + open + `, "live_rules": 0, "backtests_running": 0, ` +
			`"study_running": false, "scheduler_job_near": ` + job + `, "agent_requests": 0}`
	}
	at(t, "2026-10-23 15:54", hours, nil, quiet("true", `"the close of the day at 15:55 (America/New_York)"`))
	at(t, "2026-10-24 10:00", hours, nil, quiet("false", "null"))
	// Thanksgiving: WATA takes no entry, whatever its hours say.
	at(t, "2026-11-26 10:00", hours, nil, quiet("false", "null"))
	// A monitor that beats no more says nothing of today's positions.
	at(t, "2026-10-24 10:00", hours, func(g *Guards) { g.Beats = monitored(program.SilentAfter+time.Millisecond, trying) }, quiet("false", "null"))
	at(t, "2026-10-24 10:00", hours, func(g *Guards) {
		g.Beats = func(context.Context) (map[string]health.Beat, error) {
			beats, _ := monitored(0, trying)(t.Context())
			return beats, errors.New("the database went away meanwhile")
		}
	}, quiet("false", "null"))
	// What cannot be read: the market counts as open.
	for _, unread := range []string{"", "{", "{}", "[]", "null"} {
		at(t, "2026-10-24 10:00", unread, nil, quiet("true", "null"))
	}
}

func TestAnUnreadableDatabaseHoldsTheTradingPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := guarded(t, "2026-10-24 10:00", hours)
		g.Positions = func(context.Context) ([]*pyjson.Object, error) { return nil, errors.New("down") }
		found, err := g.Situation(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if found.PositionsOpen != nil || found.HoldsRestart("trader") == "" || found.HoldsRestart("telegram") != "" {
			t.Errorf("the trader is held back by %q", found.HoldsRestart("trader"))
		}
	})
}

func TestAConfigurationNobodyWritesIsNoAnswer(t *testing.T) {
	at(t, "2026-10-24 10:00", "[1]", nil, "raised 'list' object has no attribute 'get'")
	at(t, "2026-10-24 10:00", `{"trade": [1]}`, nil, "raised 'list' object has no attribute 'get'")
	at(t, "2026-10-24 10:00", hours, func(g *Guards) { g.Beats = monitored(0, pyjson.Obj("close_intents", []any{"5001"})) },
		"raised 'str' object has no attribute 'get'")
}
