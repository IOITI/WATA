// Package endpoint is Claude's way into the console: WATA's research side as tools of the Model Context Protocol, behind
// tokens made on the server.
package endpoint

import (
	"github.com/IOITI/wata/internal/admin/section"
	"github.com/IOITI/wata/internal/pyjson"
)

// Limits are what Claude may use of the server through the endpoint (admin.mcp). The console shares one processor and its
// memory with the backtests, and the disk with PostgreSQL: an agent left to work through a night must stay inside these.
type Limits struct {
	WaitingRuns    int  // Claude's runs waiting at once: the operator's and the nightly ones always find room
	RunsPerDay     int  // runs and sweeps it may start in a day, of UTC
	DaySimulations int  // days simulated by one request: days × (combinations of a sweep, or 1 + the random entries)
	StudyMinutes   int  // of Pine studies in any hour
	StudyMemory    int  // the study's Node heap, in MB, which fits beside a backtest in the console's memory
	StudySeconds   int  // what one study may take
	Scripts        int  // scripts it keeps at once
	ShadowRules    int  // shadow rules it keeps at once
	ShadowDay      int  // what a day of the engine may cost one of them, in ms
	FreeDisk       int  // nothing is started with less than this free on the disk, in GB
	ShadowAllowed  bool // its shadow rules: off until the operator has watched the isolated TA engine at work
}

func (l *Limits) fields() []section.Field {
	return []section.Field{
		section.Whole("max_waiting_runs", &l.WaitingRuns, 3, 1, 10),
		section.Whole("runs_per_day", &l.RunsPerDay, 60, 1, 1000),
		section.Whole("max_day_simulations", &l.DaySimulations, 10_000, 100, 1_000_000),
		section.Whole("study_minutes_per_hour", &l.StudyMinutes, 20, 1, 60),
		section.Whole("study_memory_mb", &l.StudyMemory, 768, 128, 1024),
		section.Whole("study_timeout_seconds", &l.StudySeconds, 90, 10, 300),
		section.Whole("max_scripts", &l.Scripts, 100, 1, 500),
		section.Whole("max_shadow_rules", &l.ShadowRules, 3, 0, 10),
		section.Whole("shadow_day_ms", &l.ShadowDay, 2000, 500, 10_000),
		section.Whole("min_free_disk_gb", &l.FreeDisk, 5, 1, 1000),
		section.Switch("shadow_rules", &l.ShadowAllowed, false),
	}
}

// LimitsFrom reads them in the configuration's section.
func LimitsFrom(given any) (l Limits, err error) {
	err = section.Read("admin.mcp", given, l.fields())
	return l, err
}

// Object is how they are given.
func (l Limits) Object() *pyjson.Object { return section.Object(l.fields()) }
