package admin

import (
	"context"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/edgeguard"
	"github.com/IOITI/wata/internal/admin/forward"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/livechecks"
	"github.com/IOITI/wata/internal/admin/protections"
	"github.com/IOITI/wata/internal/admin/saxologin"
	"github.com/IOITI/wata/internal/admin/signalrules"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/research/experiments"
)

// evenings puts together what is judged once the market is closed: Edge Watch and its guard, the signal rules' live check
// and protections, and the forward checks of what was concluded. Their tasks run while the backtests are on.
func (c *console) evenings() {
	runs, rules := c.runs, pine.NewRules(pine.NewScripts(c.Scripts))
	// A configuration's nightly run goes before what these ask for.
	nightly := func(time.Time) (bool, error) { return c.nightly.Due() }

	watch := &edgeguard.Watch{
		Runs: runs, Records: edgeguard.Database{Reader: c.reader, Writer: c.writer}, Rules: rules,
		ConfigPath: c.ConfigPath, Notify: c.telegram.Send, Publish: c.hub.Publish,
		Audit: filepath.Join(c.Logs, ownLog, "audit.jsonl"), Log: c.as("edge_watch_service"), AuditLog: c.as("audit"),
	}
	live := &livechecks.Checks{
		Runs: runs, Rules: rules, Records: livechecks.Database{DB: c.reader, Zone: c.Zone},
		Measured: c.requests.MeasuredOrders, ConfigPath: c.ConfigPath, NightlyDue: nightly, Log: c.as("live_check_service"),
	}
	ahead := &forward.Checks{
		Runs: runs, Journal: experiments.Server(c.Backtests), Again: c.requests.Again, ConfigPath: c.ConfigPath,
		Notify: c.telegram.Send, Publish: c.hub.Publish, NightlyDue: nightly, Log: c.as("forward_checks"),
	}

	c.watch, c.live, c.forward = watch, live, ahead

	c.add(&edgeguard.Pages{Watch: watch, On: c.BacktestsOn})
	c.add(&livechecks.Pages{Checks: live, On: c.BacktestsOn})
	c.add(c.protections(runs, rules, watch, live))
	c.add(&forward.Pages{Checks: ahead, On: c.BacktestsOn})

	if c.BacktestsOn {
		c.health.EdgeWatch = watch.Health
		c.rules.Edge = edgeOf(watch)
		ahead.Follow()
		live.Follow()
		c.behind(watch.Keep)
		c.behind(live.Keep)
		c.behind(ahead.Keep)
	}
}

// edgeOf reads a rule's Edge Watch as its readiness asks for it: how its days on paper are judged.
func edgeOf(watch *edgeguard.Watch) func(context.Context, string) (signalrules.Edge, error) {
	return func(ctx context.Context, rule string) (signalrules.Edge, error) {
		judged, err := watch.Judgements(ctx, edgeguard.Fresh)
		if err != nil {
			return signalrules.Edge{}, err
		}
		for _, one := range judged.Rules {
			if one.Owner == rule {
				return signalrules.Edge{Paper: one.Paper.Judgement}, nil
			}
		}
		return signalrules.Edge{}, nil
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
