// Package twoparts sells a position in two parts: a first one once it has gained enough, then what is left of it, its stop
// moved. Only the backtests trade by it: WATA's position monitor sells a position whole.
//
// It has a package of its own beside internal/rules, which every trading service is made of: a line added there would have a
// deploy recreate them all.
package twoparts

import (
	"fmt"
	"math"

	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
)

// What sells a part, beside what sells a whole position.
const (
	FirstTarget = "first_target"
	RestStop    = "rest_stop" // the stop of what is left, where the rule moved it
)

// Where the stop of what is left goes once the first part is sold: to the price paid, to a result, or nowhere.
const (
	PricePaid = "price_paid"
	AResult   = "result"
	Unchanged = "unchanged"
)

// Rule is how a position is sold in two parts.
type Rule struct {
	Target pynum.Number // the result, in percent, the first part is sold at; 0 for a position sold whole
	Share  pynum.Number // of its turbos, in percent, sold then
	Stop   string       // where the stop of the rest goes
	StopAt pynum.Number // the result it goes to, for AResult
}

// On says whether positions are sold in two parts.
func (r Rule) On() bool { return r.Target.Float() > 0 }

// First is how many turbos of a position are sold first: its share rounded down, one at least and all but one at most. Of a
// single turbo, none.
func (r Rule) First(units int) int {
	// A hair more than the share is what the binary writing of a percentage makes of an exact number of turbos.
	share := int(math.Floor(float64(units)*r.Share.Float()/100 + 1e-9))
	return max(0, min(units-1, max(1, share)))
}

// Reached says whether the first part is sold at a result.
func (r Rule) Reached(result float64) (rules.Exit, bool) {
	target := r.Target.Float()
	if result < target {
		return rules.Exit{}, false
	}
	return rules.Exit{Kind: FirstTarget, Reason: fmt.Sprintf("First target (%s%%) hit at %s%%", r.Target, pynum.Repr(result)), Percent: target}, true
}

// StopOf is the stop of what is left, and whether the rule moved it: never under the position's own.
func (r Rule) StopOf(own pynum.Number) (stop pynum.Number, moved bool) {
	stop = pynum.Whole(0)
	switch r.Stop {
	case AResult:
		stop = r.StopAt
	case Unchanged:
		return own, false
	}
	if stop.Float() <= own.Float() {
		return own, false
	}
	return stop, true
}

// Position is one whose first part is sold: how many turbos, at what price each, how many are left, and the price paid.
type Position struct {
	Sold, Left int
	SoldAt     float64
	Paid       float64
}

// Result is what the whole position makes with what is left of it sold at a bid: each part weighs its turbos.
func (p Position) Result(bid float64) float64 {
	return rules.Result(p.Paid, (float64(float64(p.Sold)*p.SoldAt)+float64(float64(p.Left)*bid))/float64(p.Sold+p.Left))
}

// Decide says whether what is left is sold at a bid, and why, in the order of rules.Exits.Decide: the stop, the take-profit
// and the trailing stop on what is left alone, then the day's target on what the two parts make together.
func (r Rule) Decide(exits *rules.Exits, p Position, bid float64, best, day *float64) (rules.Exit, bool) {
	rest, moved := *exits, false
	rest.StopLoss, moved = r.StopOf(exits.StopLoss)
	result := rules.Result(p.Paid, bid)
	if exit, sold := rest.Decide(result, best, nil); sold {
		if moved && exit.Kind == rules.StopLoss {
			exit.Kind, exit.Reason = RestStop, fmt.Sprintf("Stop of the rest (%s%%) hit at %s%%", rest.StopLoss, pynum.Repr(result))
		}
		return exit, true
	}
	ofTheDay := rules.Exits{StopLoss: pynum.Real(math.Inf(-1)), TakeProfit: pynum.Real(math.Inf(1)), DayTarget: exits.DayTarget}
	return ofTheDay.Decide(p.Result(bid), nil, day)
}
