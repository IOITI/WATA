package restarts

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Guards read what holds a restart back, as the console can see it: the database, the heartbeats, the configuration as it is
// on the disk, and its own work. What is nil here is not there, and holds nothing back.
type Guards struct {
	ConfigPath string
	// Positions are those open. While the database cannot say, nothing that trades is restarted.
	Positions func(ctx context.Context) ([]*pyjson.Object, error)
	Beats     func(ctx context.Context) (map[string]health.Beat, error)
	LiveRules func() int  // the signal rules that are live
	Backtests func() int  // those under way
	Study     func() bool // whether a Pine study runs
	Requests  func() int  // the AI agent's under way
}

// Situation is how it all is now.
func (g *Guards) Situation(ctx context.Context) (*deploy.Situation, error) {
	now, found := time.Now(), &deploy.Situation{MarketOpen: true}
	config, err := g.config()
	if err != nil {
		return nil, err
	}
	if positions, err := g.Positions(ctx); err == nil {
		open := len(positions)
		found.PositionsOpen = &open
	}
	beats, err := g.Beats(ctx)
	if err != nil {
		beats = nil
	}
	// A monitor that beats no more says nothing of the positions there are now.
	if beat, beats := beats["position_monitor"]; beats && !beat.At.IsZero() && time.Since(beat.At) <= program.SilentAfter {
		if err := found.Monitored(beat.Figures); err != nil {
			return nil, err
		}
	}
	found.LiveRules, found.BacktestsRunning, found.AgentRequests = many(g.LiveRules), many(g.Backtests), many(g.Requests)
	found.StudyRunning = g.Study != nil && g.Study()
	if config.Len() == 0 {
		return found, nil
	}
	at := pytime.Timestamp(now)
	if found.MarketOpen, err = deploy.MayTrade(config, at, market.Days()); err != nil {
		return nil, err
	}
	found.SchedulerJobNear, err = deploy.SchedulerJobNear(config, at)
	return found, err
}

func many(count func() int) int {
	if count == nil {
		return 0
	}
	return count()
}

// config is the configuration as it is on the disk, nil when it cannot be read or holds nothing.
func (g *Guards) config() (*pyjson.Object, error) {
	value, err := jsonfile.Read(g.ConfigPath)
	if err != nil || !pyjson.Truthy(value) {
		return nil, nil //nolint:nilerr // the market is then taken for open
	}
	config, is := value.(*pyjson.Object)
	if !is {
		return nil, deploy.NoObject(value)
	}
	return config, nil
}
