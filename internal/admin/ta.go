package admin

import (
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/dayindicator"
	"github.com/IOITI/wata/internal/admin/enginemonitor"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/rulechecks"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/admin/signalrules"
	"github.com/IOITI/wata/internal/admin/studies"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

// signalCache is the folder, in that of the backtests, of the Pine runner's answers kept.
const signalCache = "_signal_cache"

// technicalAnalysis puts together the Indicators, the Signal rules and the Engine monitor, with the one service that runs
// Pine studies for the whole console.
func (c *console) technicalAnalysis() {
	scripts := pine.NewScripts(c.Scripts)
	rules := pine.NewRules(scripts)
	changes := rulehistory.New(c.Scripts, c.as("rule_history"))
	origins := indicators.NewOrigins(c.Scripts)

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
	research := experiments.Server(c.Backtests)
	checker := rulecheck.NewChecker("node")
	checker.Log = c.log.Logger
	checks := rulechecks.New(rulechecks.Settings{
		Folder: c.Scripts, Scripts: scripts, Rules: rules, Studies: c.studies, Checker: checker,
		LockBox: research.LockBox, Log: c.as("rule_checks"),
	})
	checks.Store.LooksOnly = c.looking
	c.checks = checks
	c.behind(checks.Run)
	c.atEnd(checks.Close)

	c.shelf = &indicators.Pages{
		Shelf: indicators.Shelf{Scripts: scripts, Origins: origins, Details: indicators.NewDetails(scripts)},
		Rules: rules, Checks: checks,
	}
	c.add(c.shelf)

	records := enginemonitor.Records{DB: c.reader, Zone: c.Zone}
	monitor := &enginemonitor.Pages{Records: records, Config: c.config, Rules: rules, ShadowDay: c.Endpoint.ShadowDay}
	c.health.Engine = health.AtEngine(c.engineOn, health.Database{DB: c.reader}, monitor.Warning)

	c.rules = &signalrules.Pages{
		Rules: &rulehistory.Store{Rules: rules, History: changes}, Scripts: scripts, Origins: origins, Checks: checks,
		Records: records, Config: c.config, Indices: c.indices, Desk: c.desk, Proposed: c.proposed,
		Webhook: c.services.WebhookState,
		Prices:  history.NewAssets(history.NewDukascopy(c.Prices), c.reader, nil),
		Days:    dayindicator.Source{Scripts: scripts, Rules: rules, History: changes},
		DB:      c.reader, Zone: c.Zone, Log: c.as("routers.ta"),
	}
	c.add(c.rules)
	c.monitor = monitor
	c.add(monitor)
}

// engineOn says whether the TA engine is switched on.
func (c *console) engineOn() (bool, error) {
	settings, err := pine.ReadEngineSettings(c.config)
	return settings.Enabled, err
}
