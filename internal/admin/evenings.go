package admin

import (
	"context"
	"path/filepath"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/edgeguard"
	"github.com/IOITI/wata/internal/admin/forward"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/livechecks"
	"github.com/IOITI/wata/internal/admin/protections"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/saxologin"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/research/experiments"
)

// runs are the backtests as the console makes them, and what asks one of them.
func (c *console) runs() (*backtests.Runs, *backtests.Requests) {
	answers := int64(c.AnswersKept) << 20
	runs := backtests.New(backtests.Options{
		Folder: c.Backtests, Prices: c.Prices, Config: c.ConfigPath, Code: backtests.Digest(program.Root()),
		Scripts: pine.NewScripts(c.Scripts), Workers: c.Workers, Queued: c.Queued, Longest: c.Longest, AnswersKept: &answers,
		Log: c.as("backtests"), Publish: c.hub.Publish,
	})
	return runs, &backtests.Requests{
		Runs: runs, Book: c.book, Orders: c.reader, Prices: providers.NewHistory(c.Prices), Zone: c.Zone,
	}
}

// evenings puts together what is judged once the market is closed: Edge Watch and its guard, the signal rules' live check
// and protections, and the forward checks of what was concluded. Their tasks run while the backtests are on.
func (c *console) evenings() {
	runs, requests := c.runs()
	rules := pine.NewRules(pine.NewScripts(c.Scripts))

	watch := &edgeguard.Watch{
		Runs: runs, Records: edgeguard.Database{Reader: c.reader, Writer: c.writer}, Rules: rules,
		ConfigPath: c.ConfigPath, Notify: c.telegram.Send, Publish: c.hub.Publish,
		Audit: filepath.Join(c.Logs, ownLog, "audit.jsonl"), Log: c.as("edge_watch_service"), AuditLog: c.as("audit"),
	}
	live := &livechecks.Checks{
		Runs: runs, Rules: rules, Records: livechecks.Database{DB: c.reader, Zone: c.Zone},
		Measured: requests.MeasuredOrders, ConfigPath: c.ConfigPath, Log: c.as("live_check_service"),
	}
	ahead := &forward.Checks{
		Runs: runs, Journal: experiments.Server(c.Backtests), Again: requests.Again, ConfigPath: c.ConfigPath,
		Notify: c.telegram.Send, Publish: c.hub.Publish, Log: c.as("forward_checks"),
	}

	c.add(&edgeguard.Pages{Watch: watch, On: c.BacktestsOn})
	c.add(&livechecks.Pages{Checks: live, On: c.BacktestsOn})
	c.add(c.protections(runs, rules, watch, live))
	c.add(&forward.Pages{Checks: ahead, On: c.BacktestsOn})

	if c.BacktestsOn {
		c.health.EdgeWatch = watch.Health
		live.Follow()
		ahead.Follow()
		c.behind(runs.Work)
		c.behind(watch.Keep)
		c.behind(live.Keep)
		c.behind(ahead.Keep)
	}
}

func (c *console) protections(runs *backtests.Runs, rules *pine.Rules, watch *edgeguard.Watch,
	live *livechecks.Checks,
) *protections.Protections {
	login := &saxologin.Login{Config: c.config, Rows: c.reader, Writer: c.writer, Vault: c.credentials}
	return &protections.Protections{
		Rules: rules, ConfigPath: c.ConfigPath, Zone: c.Zone, Runs: runs, Linked: live.LinkedRun, Watch: watch,
		On: c.BacktestsOn, Webhook: c.services.WebhookState, Saxo: login.Status,
		Beats: health.Database{DB: c.reader}.Beats, Risk: c.reader.RiskState,
		Balance: func(ctx context.Context) (*float64, error) {
			return livechecks.Database{DB: c.reader, Zone: c.Zone}.Balance(ctx)
		},
		Telegram: c.vault.TelegramSet, Log: c.as("routers.live_safety"),
	}
}
