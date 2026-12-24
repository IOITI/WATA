package admin

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

// marketDays puts together the Market days: what each session of the index was, computed behind the pages.
func (c *console) marketDays() {
	log := c.as("market_days_service")
	rules := pine.NewRules(pine.NewScripts(c.Scripts))
	options := marketdays.Options{
		Backtests: c.Backtests, ConfigPath: c.ConfigPath,
		Reader: marketdays.Prices{DB: c.reader, History: c.prices},
		Rules: func() ([]*pyjson.Object, error) {
			loaded, err := rules.Load()
			if err != nil {
				return nil, err
			}
			found := make([]*pyjson.Object, len(loaded.Rules))
			for i, rule := range loaded.Rules {
				found[i] = pyjson.Obj("id", rule.ID, "name", rule.Name, "mode", string(rule.Mode),
					"mode_changed_at", rule.ModeChangedAt, "indice", rule.Indice)
			}
			return found, nil
		},
		Positions: marketdays.RulePositions(c.reader),
		LockBox:   func() *experiments.LockBox { return experiments.Server(c.Backtests).LockBox() },
		Clock:     time.Now, News: market.News(), Days: market.Days(), Log: log, Redact: c.log.Secrets.Redact,
	}
	if c.BacktestsOn {
		options.Runs = c.runs
		// Each with every run of it: a day is read from the newest that tested it.
		options.Configurations = func(context.Context) (*pyjson.Object, error) { return c.nightly.Configurations(true) }
	}
	service := marketdays.New(options)
	c.market = service
	if c.BacktestsOn {
		c.runs.OnFinished(func(string, backtests.State, *pyjson.Object) error {
			service.RunFinished()
			return nil
		})
	}
	// A run's days get their shape, their size and their gap from here as it starts: the run types nothing itself.
	c.runs.TypeDays(service.KindsBetween, service.TypingDigest)
	c.add(marketdays.Pages{Service: service})
	c.behind(service.Keep)
}
