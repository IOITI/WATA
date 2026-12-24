package admin

import (
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/enginemonitor"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/rulechecks"
	"github.com/IOITI/wata/internal/admin/signalrules"
	"github.com/IOITI/wata/internal/admin/studies"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

// signalCache is the folder, in that of the backtests, of the Pine runner's answers kept.
const signalCache = "_signal_cache"

// technicalAnalysis puts together the Indicators, the Signal rules and the Engine monitor, with the one service that runs
// Pine studies for the whole console.
func (c *console) technicalAnalysis() {
	// There whatever is switched on: a study starts only when one is asked.
	c.studies = studies.New(studies.Settings{
		Folder: filepath.Join(c.Backtests, "_studies"), Scripts: c.Scripts, Prices: c.Prices,
		// The runner's answers the backtests keep: a study and a run of the same days share them.
		SignalCache: filepath.Join(c.Backtests, signalCache),
		MemoryMB:    c.Endpoint.StudyMemory, Timeout: time.Duration(c.Endpoint.StudySeconds) * time.Second, PerHour: c.Endpoint.StudyMinutes,
	})
	c.atEnd(c.studies.Close)
	c.cleanups.Studies = c.studies

	// Claude's research lock box, beside the backtests: a run test asked without its days leaves those out.
	checker := rulecheck.NewChecker("node")
	checker.Log = c.log.Logger
	checks := rulechecks.New(rulechecks.Settings{
		Folder: c.Scripts, Scripts: c.scripts, Rules: c.rules.Rules, Studies: c.studies, Checker: checker,
		LockBox: c.journal.LockBox, Log: c.as("rule_checks"),
	})
	checks.Store.LooksOnly = c.looking
	c.checks = checks
	c.behind(checks.Run)
	c.atEnd(checks.Close)

	c.shelf = &indicators.Pages{
		Shelf: indicators.Shelf{Scripts: c.scripts, Origins: c.origins, Details: c.details},
		Rules: c.rules.Rules, Checks: checks,
	}
	c.add(c.shelf)

	records := enginemonitor.Records{DB: c.reader, Zone: c.Zone}
	monitor := &enginemonitor.Pages{Records: records, Config: c.config, Rules: c.rules.Rules, ShadowDay: c.Endpoint.ShadowDay}
	c.health.Engine = health.AtEngine(c.engineOn, health.Database{DB: c.reader}, monitor.Warning)

	c.rulePages = &signalrules.Pages{
		Rules: c.rules, Scripts: c.scripts, Origins: c.origins, Checks: checks,
		Records: records, Config: c.config, Indices: c.indices, Desk: c.desk, Proposed: c.proposed,
		Webhook: c.services.WebhookState,
		Prices:  history.NewAssets(history.NewDukascopy(c.Prices), c.reader, nil),
		Days:    c.drawn(),
		DB:      c.reader, Zone: c.Zone, Log: c.as("routers.ta"),
	}
	c.add(c.rulePages)
	c.monitor = monitor
	c.add(monitor)
}

// engineOn says whether the TA engine is switched on.
func (c *console) engineOn() (bool, error) {
	settings, err := pine.ReadEngineSettings(c.config)
	return settings.Enabled, err
}
