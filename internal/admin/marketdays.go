package admin

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/barsizes"
	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/causes"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/admin/twins"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
)

// marketDays puts together the Market days: what each session of the index was, computed behind the pages.
func (c *console) marketDays() {
	log := c.as("market_days_service")
	options := marketdays.Options{
		Backtests: c.Backtests, ConfigPath: c.ConfigPath,
		Reader: marketdays.Prices{DB: c.reader, History: c.prices},
		Rules: func() ([]*pyjson.Object, error) {
			loaded, err := c.rules.Load()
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
		LockBox:   c.journal.LockBox,
		Kept:      marketdays.Kept{Changes: c.changesOf, Scripts: c.scriptVersions, Experiments: c.journal.Experiments},
		Clock:     time.Now, News: market.News(), Days: market.Days(), Log: log, Redact: c.log.Secrets.Redact,
	}
	if c.BacktestsOn {
		options.Runs = c.runs
		options.Kept.Linked, options.Kept.ConfigurationOf = c.live.Linked, c.configurationOf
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
	c.sizes = &barsizes.Sizes{
		Runs: c.runs, Prices: history.NewAssets(history.NewDukascopy(c.Prices), c.reader, nil), Journal: c.journal,
		Folder: c.Prices, Label: c.feedLabel, Kinds: service.KindsBetween,
	}
	c.add(barsizes.Pages{Sizes: c.sizes, On: c.BacktestsOn})
	c.twins = &twins.Service{Runs: c.runs, Journal: c.journal}
	c.add(twins.Pages{Twins: c.twins, On: c.BacktestsOn})
	c.portfolios = &portfolios.Service{
		Folder: filepath.Join(c.Backtests, "portfolios"), Runs: c.runs, Journal: c.journal, Strategies: service.Strategies,
		Kinds: service.KindsBetween, Now: time.Now,
		Cause: func(ctx context.Context, about, cause string) (*pyjson.Object, error) {
			return service.Cause(ctx, marketdays.CausesAsked{Strategy: about}, cause)
		},
	}
	c.add(portfolios.Pages{Portfolios: c.portfolios, On: c.BacktestsOn})
	c.forward.Portfolios = c.portfolios
}

// feedLabel is what the Capital.com feed keeps an instrument's files under, "" for one it does not follow.
func (c *console) feedLabel(epic string) string {
	followed, err := capital.ReadSettings(c.config)
	if err != nil {
		return ""
	}
	for _, one := range followed.Instruments {
		if one.Epic == epic {
			return one.Label
		}
	}
	return ""
}

// What was done is looked for among this many of the audit trail's entries, and of the configuration's saves.
const doneLookedAt = 1000

// changesOf are what a signal rule ran, or was traded with, made otherwise: what its history and the audit trail say of it,
// and the saves of the trading settings that a backtest reads, in the order of their moments.
func (c *console) changesOf(id string) ([]causes.Change, error) {
	rule, err := c.rules.Rule(id)
	if err != nil {
		return nil, err
	}
	lines, err := c.rules.History.Lines()
	if err != nil {
		return nil, err
	}
	audit, err := c.desk.Trail.Read(doneLookedAt)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, script := range c.scripts.All() {
		names[script.ID] = script.Name
	}
	paths := []string{"trade.rules[macro_news]"}
	for _, field := range settings.Fields {
		if field.Source != "" {
			paths = append(paths, catalog.PathOf(field.Source))
		}
	}
	found := append(causes.OfRule(rulehistory.Timeline(lines, audit, rule.Kept, names)),
		causes.OfSettings(c.editor.History(doneLookedAt), causes.ReadBy(paths))...)
	slices.SortStableFunc(found, func(a, b causes.Change) int { return cmp.Compare(a.At, b.At) })
	return found, nil
}

func (c *console) scriptVersions() []*pyjson.Object {
	var found []*pyjson.Object
	for _, script := range c.scripts.All() {
		versions := make([]*pyjson.Object, len(script.Versions))
		for i, version := range script.Versions {
			versions[i] = pyjson.Obj("number", version.Number, "saved_at", version.SavedAt)
		}
		found = append(found, pyjson.Obj("id", script.ID, "name", script.Name, "versions", versions))
	}
	return found
}

// configurationOf is the configuration a run is of, or was: a nightly run goes once a later one takes its place.
func (c *console) configurationOf(run string) string {
	return cmp.Or(c.runs.ConfigurationOf(run), c.runs.Configurations.Replaced(run).Text("configuration"))
}
