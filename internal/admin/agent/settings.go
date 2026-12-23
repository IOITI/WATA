// Package agent is the console's AI agent: Claude, asked from the pages, which reads WATA through the tools of Claude's
// endpoint and proposes what only the operator applies.
package agent

import (
	"github.com/IOITI/wata/internal/admin/section"
	"github.com/IOITI/wata/internal/pyjson"
)

// What may be chosen.
var (
	Providers = []string{"anthropic"}
	Models    = []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2", "claude-fable-5-1"}
	Efforts   = []string{"low", "medium", "high", "xhigh", "max"}
)

// Job is a work the agent does by itself: which model works on it, how much it thinks, what it may cost in dollars, and
// whether what it wrote is said on Telegram.
type Job struct {
	On            bool
	Model, Effort string
	Dollars       float64
	Telegram      bool
}

// Settings are what the agent may do and spend (admin.ai_agent). No key of them has "token" in its name: the editor hides
// such keys as secrets.
type Settings struct {
	On                      bool // off until the operator switches it on, and sets the key of the Claude API
	Provider, Model, Effort string
	// What one request may do and spend, and a month; the spending in dollars, as the Claude API bills it.
	ToolCalls, Backtests   int
	Dollars, MonthsDollars float64
	Running                int  // requests worked on at once: the others wait their turn
	DaysKept               int  // of a conversation, from its last change
	ReadsLogs              bool // the services' lines, cleaned of secrets, may go to Anthropic with a request
	// What a research task may be given at most, over all its requests.
	TaskDollars   float64
	TaskBacktests int
	TaskHours     float64

	Debrief  Job // of each trading day, once the market is closed
	Memory   bool
	Briefing Job  // before each trading day begins
	Before   int  // that, in minutes
	Triage   Job  // of an alert, as it comes
	PerDay   int  // alerts triaged in a day at most
	Actions  bool // it may propose actions on live trading, applied by the operator's click alone
	Dossier  bool // a go-live dossier, written by itself once a rule in shadow is ready
	Routines int  // kept at most: tasks that come back by themselves
	Skeptic  Job  // a review of each kept conclusion of the experiment journal, which only reads
}

func (s *Settings) fields() []section.Field {
	const opus, sonnet, haiku = "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"
	return []section.Field{
		section.Switch("enabled", &s.On, false),
		section.Choice("provider", &s.Provider, "anthropic", Providers),
		section.Choice("model", &s.Model, opus, Models),
		section.Choice("effort", &s.Effort, "high", Efforts), // an analysis is worth it
		section.Whole("max_tool_calls", &s.ToolCalls, 60, 5, 200),
		section.Whole("max_backtests", &s.Backtests, 8, 0, 30),
		section.Amount("max_request_usd", &s.Dollars, 5, 0.5, 100),
		section.Amount("monthly_budget_usd", &s.MonthsDollars, 50, 1, 10_000),
		section.Whole("max_running", &s.Running, 2, 1, 4),
		section.Whole("keep_days", &s.DaysKept, 365, 30, 3650),
		section.Switch("read_logs", &s.ReadsLogs, true),
		section.Amount("max_task_usd", &s.TaskDollars, 20, 1, 1000),
		section.Whole("max_task_backtests", &s.TaskBacktests, 40, 0, 200),
		section.Amount("max_task_hours", &s.TaskHours, 12, 0.5, 72),
		section.Switch("debrief_enabled", &s.Debrief.On, false),
		section.Choice("debrief_model", &s.Debrief.Model, sonnet, Models),
		section.Choice("debrief_effort", &s.Debrief.Effort, "medium", Efforts),
		section.Amount("debrief_max_usd", &s.Debrief.Dollars, 0.5, 0.1, 5),
		section.Switch("debrief_telegram", &s.Debrief.Telegram, true),
		section.Switch("memory", &s.Memory, true),
		section.Switch("briefing_enabled", &s.Briefing.On, false),
		section.Choice("briefing_model", &s.Briefing.Model, haiku, Models), // an account of facts the tools give
		section.Choice("briefing_effort", &s.Briefing.Effort, "low", Efforts),
		section.Amount("briefing_max_usd", &s.Briefing.Dollars, 0.3, 0.05, 2),
		section.Whole("briefing_minutes_before", &s.Before, 30, 5, 240),
		section.Switch("briefing_telegram", &s.Briefing.Telegram, true),
		section.Switch("triage_enabled", &s.Triage.On, false),
		section.Choice("triage_model", &s.Triage.Model, sonnet, Models), // a diagnosis, worth a model that reasons
		section.Choice("triage_effort", &s.Triage.Effort, "medium", Efforts),
		section.Amount("triage_max_usd", &s.Triage.Dollars, 0.5, 0.1, 5),
		section.Whole("triage_max_per_day", &s.PerDay, 6, 1, 30),
		section.Switch("triage_telegram", &s.Triage.Telegram, true),
		section.Switch("action_proposals", &s.Actions, true),
		section.Switch("dossier_when_ready", &s.Dossier, false),
		section.Whole("max_routines", &s.Routines, 10, 1, 50),
		section.Switch("skeptic_review", &s.Skeptic.On, false),
		section.Choice("skeptic_model", &s.Skeptic.Model, sonnet, Models),
		section.Choice("skeptic_effort", &s.Skeptic.Effort, "medium", Efforts),
		section.Amount("skeptic_max_usd", &s.Skeptic.Dollars, 0.5, 0.1, 5),
	}
}

// SettingsFrom reads them in the configuration's section.
func SettingsFrom(given any) (s Settings, err error) {
	err = section.Read("admin.ai_agent", given, s.fields())
	return s, err
}

// Object is how they are given.
func (s Settings) Object() *pyjson.Object { return section.Object(s.fields()) }
