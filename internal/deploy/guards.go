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

// trades says whether a service trades, or decides when to: none is restarted with a position open or the market open,
// unless it is forced.
func trades(service string) bool {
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
	CloseIntents     []string
	MarketOpen       bool
	LiveRules        int
	BacktestsRunning int
	StudyRunning     bool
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
			return noObject(one)
		}
		s.CloseIntents = append(s.CloseIntents, pytext.Str(intent.Get("position_id")))
	}
	if listed := figures.Get("positions_listed"); pyjson.Truthy(listed) {
		s.PositionsListed, err = wholeOf(listed)
	}
	return err
}

// Object is the situation as the pages read it.
func (s *Situation) Object() *pyjson.Object {
	return pyjson.Obj(
		"positions_open", pyjson.OrNull(s.PositionsOpen),
		"positions_listed", s.PositionsListed,
		"close_intents", s.CloseIntents,
		"market_open", s.MarketOpen,
		"live_rules", s.LiveRules,
		"backtests_running", s.BacktestsRunning,
		"study_running", s.StudyRunning,
		"scheduler_job_near", orNull(s.SchedulerJobNear),
		"agent_requests", s.AgentRequests,
	)
}

// orNull is a text, or null for none.
func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

const marketOpen = "the market is open by WATA's hours"

// HoldsRestart is why a service should not be restarted now, "" when nothing holds it back. A restart that is forced goes ahead
// all the same, and the audit says so.
func (s *Situation) HoldsRestart(service string) string { return strings.Join(s.held(service), "; ") }

// HoldsDeploy is why a deploy should not recreate a service now, "" when nothing holds it back: what holds a restart, and the
// bars that the recorders would miss.
func (s *Situation) HoldsDeploy(service string) string {
	reasons := s.held(service)
	if records(service) && s.MarketOpen {
		reasons = append(reasons, marketOpen+", and the bars it would miss are never fetched again")
	}
	return strings.Join(reasons, "; ")
}

func (s *Situation) held(service string) []string {
	var reasons []string
	if trades(service) {
		open := s.PositionsListed
		if s.PositionsOpen == nil {
			reasons = append(reasons, "the open positions cannot be read")
		} else {
			open = max(open, *s.PositionsOpen)
		}
		if open > 0 {
			reasons = append(reasons, count(open, "position")+" open")
		}
		if s.MarketOpen {
			reasons = append(reasons, marketOpen)
		}
	}
	switch service {
	case "position_monitor":
		if len(s.CloseIntents) > 0 {
			reasons = append(reasons, fmt.Sprintf("%s still being tried (position %s), which the restart drops",
				count(len(s.CloseIntents), "sale"), strings.Join(s.CloseIntents, ", ")))
		}
	case "scheduler":
		if s.SchedulerJobNear != "" {
			reasons = append(reasons, fmt.Sprintf("%s is within %d minutes", s.SchedulerJobNear, int(jobMargin.Minutes())))
		}
	case "ta_engine":
		if s.LiveRules > 0 && s.MarketOpen {
			reasons = append(reasons, count(s.LiveRules, "live rule")+" with the market open: a signal could be missed")
		}
	case "admin":
		if s.BacktestsRunning > 0 {
			reasons = append(reasons, count(s.BacktestsRunning, "backtest")+" running")
		}
		if s.StudyRunning {
			reasons = append(reasons, "one of Claude's studies is running")
		}
		if s.AgentRequests > 0 {
			reasons = append(reasons, "the AI agent is working on "+count(s.AgentRequests, "request"))
		}
	}
	return reasons
}

// count is "1 position", "2 positions".
func count(number int, noun string) string {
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
