// Package signalrules is the Signal rules section: the rules, their switch to shadow and to live, what they ran over time,
// their rule checks, and how many bars the engine runs their scripts on.
package signalrules

import (
	"fmt"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// shadowDays are the weekdays in shadow before a rule goes live: a week of the engine's signals.
const shadowDays = 5

// Edge is what readiness reads of a rule's Edge Watch: its track on paper, nil without a reference run; Off without Edge
// Watch (it needs the backtests), so that its paper trades cannot be judged.
type Edge struct {
	Off   bool
	Paper *edgewatch.Judgement
}

// weekdaysBetween are the weekdays after start up to end included.
func weekdaysBetween(start, end pytime.Date) int {
	count := 0
	for day := start.Add(1); !day.After(end); day = day.Add(1) {
		if !day.Weekend() {
			count++
		}
	}
	return count
}

func dayIn(moment any, zone *time.Location) (pytime.Date, error) {
	at, _, err := pytime.Parse(strings.ReplaceAll(pytext.Str(moment), "Z", "+00:00"))
	if err != nil {
		return pytime.Date{}, err
	}
	return pytime.DateOf(at.In(zone)), nil
}

// cannotBe is what keeps a script from being a rule as it is, by the rule check's worst finding.
var cannotBe = map[string]string{
	"no-alerts": "no alert", "alert-messages": "no alert that makes a signal", "strategy": "a strategy with no alert",
	"ticker": "a series WATA does not have", "live-ticker": "a series WATA reads only in backtests",
	"no-data": "data WATA does not have", "fails-on-bars": "it fails on WATA's bars",
	"version": "it does not compile here", "library-missing": "a library WATA does not have",
}

// scriptUnmet is what a rule's script holds back, from its rule check's summary; "" when it holds nothing, or when there
// is no check to read (the checker not built here).
func scriptUnmet(check *pyjson.Object) string {
	if check == nil || check.Len() == 0 {
		return ""
	}
	verdict := check.Get("verdict")
	switch {
	case verdict == "blocked" || verdict == "needs_alerts":
		id := check.In("worst").Get("id")
		why := "see its rule check"
		if pyjson.Truthy(id) {
			why = pytext.Str(id)
		}
		if said, known := cannotBe[why]; known && pyjson.Truthy(id) {
			why = said
		}
		return "its script cannot be a rule as it is (" + why + ")"
	case verdict == "repaints":
		return "its script repaints: its alerts differ live and in a backtest"
	case verdict == "may_repaint" && pyjson.Truthy(check.Get("as_rule")):
		// Tested as it runs, and no alert came there to compare, live or in a backtest.
		return "its script may repaint: its run test as this rule runs it had no alert to compare"
	case verdict == "may_repaint":
		return "its script may repaint, and was never tested on recorded bars as this rule runs it"
	}
	return ""
}

func edgeUnmet(edge Edge) []string {
	if edge.Off {
		return []string{"Edge Watch is not running (it needs the backtests): its paper trades are not judged"}
	}
	return edgewatch.ReadinessUnmet(edge.Paper)
}

// Unmet is what keeps a rule from being ready to go live, in words; empty once it is: a week of weekdays in shadow (its
// signals journaled, never sent), a signal journaled, its paper trades what its reference run led to expect, the engine
// running it without fault, and its script as a rule. The week counts from the later of its going into shadow and the last
// change of what it runs, whoever made it.
//
// The Signal rules page shows the same checks one by one (admin_ui/src/features/ta/signals/readiness.ts): a change to one
// is made in the other.
func Unmet(rule, state *pyjson.Object, edge Edge, now time.Time, zone *time.Location, check *pyjson.Object) ([]string, error) {
	var unmet []string
	if rule.Get("mode") != "shadow" {
		unmet = append(unmet, "it is not in shadow: what it would send is not being journaled")
	} else {
		var since pytime.Date
		found := false
		for _, key := range []string{"mode_changed_at", "run_changed_at"} {
			moment := rule.Get(key)
			if !pyjson.Truthy(moment) {
				continue
			}
			day, err := dayIn(moment, zone)
			if err != nil {
				return nil, err
			}
			if !found || day.After(since) {
				since, found = day, true
			}
		}
		days := 0
		if found {
			days = weekdaysBetween(since, pytime.DateOf(now.In(zone)))
		}
		if days < shadowDays {
			unmet = append(unmet, fmt.Sprintf("%s in shadow of %d", counted.Of(days, "weekday"), shadowDays))
		}
	}
	if !pyjson.Truthy(state.Get("last_alert_at")) {
		unmet = append(unmet, "no signal journaled yet")
	}
	unmet = append(unmet, edgeUnmet(edge)...)
	if state.Get("state") == "error" {
		why := "no more said"
		if detail := state.Get("detail"); pyjson.Truthy(detail) {
			why = pytext.Str(detail)
		}
		unmet = append(unmet, "the engine fails to run it ("+why+")")
	}
	if said := scriptUnmet(check); said != "" {
		unmet = append(unmet, said)
	}
	return unmet, nil
}
