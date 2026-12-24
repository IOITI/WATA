package admin

import (
	"time"

	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

// marketDays puts together the Market days: what each session of the index was, computed behind the pages.
func (c *console) marketDays() {
	log := c.as("market_days_service")
	rules := pine.NewRules(pine.NewScripts(c.Scripts))
	service := marketdays.New(marketdays.Options{
		Backtests: c.Backtests, ConfigPath: c.ConfigPath,
		Reader: marketdays.Prices{DB: c.reader, History: providers.NewHistory(c.Prices)},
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
	})
	c.add(marketdays.Pages{Service: service})
	c.behind(service.Keep)
}
