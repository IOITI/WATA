// Package deploy says what a release changes, container by container, and what holds a service back from being restarted.
//
// It computes from what it is given. The deploy tool gathers it on the server, from Docker, the database and the files; the
// console gathers what it can see from its own container. Both are then told the same, by one set of rules: these are what
// keeps a restart off an open position, and a deploy off an open market.
package deploy

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Order is the order in which services are restarted: what the others call first, the trading pair after, the console last.
var Order = []string{
	"web_server", "telegram", "watchlist_manager", "price_recorder", "capital_feed", "ta_engine",
	"scheduler", "position_monitor", "trader", "admin",
}

// Ordered are services in the order they are restarted, each once. A name that is no service's is refused.
func Ordered(names []string) ([]string, error) {
	unknown := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(Order, name) })
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("Not WATA services: %s", strings.Join(slices.Compact(unknown), ", "))
	}
	return slices.DeleteFunc(slices.Clone(Order), func(name string) bool { return !slices.Contains(names, name) }), nil
}

// Trades says whether a service trades, or decides when to: none is restarted with a position open or the market open,
// unless it is forced.
func Trades(service string) bool {
	return service == "trader" || service == "position_monitor" || service == "watchlist_manager" || service == "web_server" ||
		service == "scheduler"
}

// records says whether a service keeps prices nobody will give again: a deploy holds it back while the market is open. The TA
// engine's live rules also ride on the Capital.com feed's (the operator's choice, 2026-10-29). A restart from the console
// keeps its own rule, and lets them go.
func records(service string) bool { return service == "price_recorder" || service == "capital_feed" }

// Situation is what the guards read, gathered when a restart is asked for and again before each step of a plan.
type Situation struct {
	// PositionsOpen is nil when the database could not say.
	PositionsOpen *int
	// PositionsListed is how many positions Saxo lists, as the position monitor's heartbeat says: one bought and not in a
	// row yet counts.
	PositionsListed int
	// CloseIntents are the positions whose sale is still being tried.
	CloseIntents []string
	MarketOpen   bool
	LiveRules    int
	// RulesUnread says that the signal rules are there and could not all be read: one more of them may be live.
	RulesUnread bool
	// HoursUnread and JobsUnread are why nothing could be made of WATA's hours, or of those of the scheduler's jobs, in the
	// configuration, "" otherwise.
	HoursUnread, JobsUnread string
	BacktestsRunning        int
	StudyRunning            bool
	// SchedulerJobNear is the scheduler's job that is due, said ("the close of the day at 15:55 (America/New_York)"), or "".
	SchedulerJobNear string
	// AgentRequests are the AI agent's, waiting or worked on: taken up again after a restart, a study or a wait cut short.
	AgentRequests int
}

// Monitored takes into the situation what the position monitor says of the positions, in the figures of a heartbeat that is
// not too old: how many Saxo lists, and the sales that are still being tried.
func (s *Situation) Monitored(figures *pyjson.Object) error {
	intents, err := items(figures.Get("close_intents"))
	if err != nil {
		return err
	}
	for _, one := range intents {
		intent, is := one.(*pyjson.Object)
		if !is {
			return NoObject(one)
		}
		s.CloseIntents = append(s.CloseIntents, pytext.Str(intent.Get("position_id")))
	}
	if listed := figures.Get("positions_listed"); pyjson.Truthy(listed) {
		s.PositionsListed, err = wholeOf(listed)
	}
	return err
}

// LiveRules counts the signal rules that are live in their file, and says whether every rule of it could be read.
func LiveRules(file *pyjson.Object) (live int, read bool) {
	rules, read := file.Get("rules").([]any)
	for _, one := range rules {
		rule, is := one.(*pyjson.Object)
		if !is {
			read = false
		} else if rule.Get("mode") == "live" {
			live++
		}
	}
	return live, read
}

// Hours takes into the situation what the configuration says of a moment: whether WATA may trade then, and which of the
// scheduler's jobs is near. What nothing can be made of holds back what it would have, and is said: a configuration written
// oddly ends neither a deploy nor a page of the console.
func (s *Situation) Hours(config *pyjson.Object, now float64, days *market.DaysCalendar) {
	open, err := MayTrade(config, now, days)
	if s.MarketOpen = open; err != nil {
		s.MarketOpen, s.HoursUnread = true, err.Error()
	}
	if s.SchedulerJobNear, err = SchedulerJobNear(config, now); err != nil {
		s.JobsUnread = err.Error()
	}
}

// Object is the situation as the pages read it.
func (s *Situation) Object() *pyjson.Object {
	var live any = s.LiveRules
	if s.RulesUnread && s.LiveRules == 0 {
		live = nil
	}
	return pyjson.Obj(
		"positions_open", pyjson.OrNull(s.PositionsOpen),
		"positions_listed", s.PositionsListed,
		"close_intents", s.CloseIntents,
		"market_open", s.MarketOpen,
		"live_rules", live,
		"backtests_running", s.BacktestsRunning,
		"study_running", s.StudyRunning,
		"scheduler_job_near", pyjson.TextOrNull(s.SchedulerJobNear),
		"agent_requests", s.AgentRequests,
	)
}

// open says that the market is, by WATA's hours or for want of them.
func (s *Situation) open() string {
	if s.HoursUnread != "" {
		return "the market is taken for open, WATA's hours being unreadable in the configuration (" + s.HoursUnread + ")"
	}
	return "the market is open by WATA's hours"
}

// HoldsRestart is why a service should not be restarted now, "" when nothing holds it back. A restart that is forced goes ahead
// all the same, and the audit says so.
func (s *Situation) HoldsRestart(service string) string { return strings.Join(s.held(service), "; ") }

// HoldsDeploy is why a deploy should not recreate a service now, "" when nothing holds it back: what holds a restart, and the
// bars that the recorders would miss.
func (s *Situation) HoldsDeploy(service string) string {
	reasons := s.held(service)
	if records(service) && s.MarketOpen {
		reasons = append(reasons, s.open()+", and the bars it would miss are never fetched again")
	}
	return strings.Join(reasons, "; ")
}

func (s *Situation) held(service string) []string {
	var reasons []string
	if Trades(service) {
		open := s.PositionsListed
		if s.PositionsOpen == nil {
			reasons = append(reasons, "the open positions cannot be read")
		} else {
			open = max(open, *s.PositionsOpen)
		}
		if open > 0 {
			reasons = append(reasons, Count(open, "position")+" open")
		}
		if s.MarketOpen {
			reasons = append(reasons, s.open())
		}
	}
	switch service {
	case "position_monitor":
		if len(s.CloseIntents) > 0 {
			reasons = append(reasons, fmt.Sprintf("%s still being tried (position %s), which the restart puts off",
				Count(len(s.CloseIntents), "sale"), strings.Join(s.CloseIntents, ", ")))
		}
	case "scheduler":
		if s.SchedulerJobNear != "" {
			reasons = append(reasons, fmt.Sprintf("%s is within %d minutes", s.SchedulerJobNear, int(jobMargin.Minutes())))
		}
		if s.JobsUnread != "" {
			reasons = append(reasons, "the hours of its jobs cannot be read in the configuration ("+s.JobsUnread+"): one may be near")
		}
	case "ta_engine":
		switch {
		case !s.MarketOpen:
		case s.LiveRules > 0:
			reasons = append(reasons, Count(s.LiveRules, "live rule")+" with the market open: a signal could be missed")
		case s.RulesUnread:
			reasons = append(reasons, "the signal rules cannot be read, with the market open: one may be live")
		}
	case "admin":
		if s.BacktestsRunning > 0 {
			reasons = append(reasons, Count(s.BacktestsRunning, "backtest")+" running")
		}
		if s.StudyRunning {
			reasons = append(reasons, "one of Claude's studies is running")
		}
		if s.AgentRequests > 0 {
			reasons = append(reasons, "the AI agent is working on "+Count(s.AgentRequests, "request"))
		}
	}
	return reasons
}

// Count is "1 position", "2 positions".
func Count(number int, noun string) string {
	if number != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", number, noun)
}

// jobMargin is how long a scheduled job keeps the scheduler from being restarted, before and after it. The scheduler works out
// its day when it starts: restarted just past a job, it misses that day's.
const jobMargin = 2 * time.Minute

// Crash is a configuration the guards could not even look at, a text where it has an object for one. Python stopped there on
// an error of its own, which is no answer: neither open nor closed.
type Crash struct{ Kind, Said string }

func (c *Crash) Error() string { return c.Said }

// unanswered says whether an error only leaves a question open, an unknown timezone or an hour that is no number: the guards
// then take the market for open.
func unanswered(err error) bool {
	var crash *Crash
	return errors.As(err, &crash) && (crash.Kind == "ValueError" || crash.Kind == "KeyError" || crash.Kind == "TypeError")
}
