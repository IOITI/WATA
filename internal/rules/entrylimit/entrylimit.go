// Package entrylimit buys at a price or better: the most a turbo may cost, how long its order waits for it, and what is done
// without it. Only the backtests trade by it: WATA's trader sends market orders, and Saxo's answer to one with a limit on a
// turbo was never seen. What fills one here is a model.
//
// It has a package of its own beside internal/rules, which every trading service is made of: a line added there would have a
// deploy recreate them all.
package entrylimit

import (
	"fmt"

	"github.com/IOITI/wata/internal/pynum"
)

// NotReached is the name of what an entry fails on when no quote came down to its limit.
const NotReached = "limit_not_reached"

// What the limit is counted from: the ask standing as the order is sized, or that ask as the index says it is by then.
const (
	Off     = "off"
	OnAsk   = "ask"
	OnIndex = "index"
)

// What is done once the wait has run out: nothing, or a market order.
const (
	Nothing = "nothing"
	Market  = "market"
)

// What an order pays that finds the turbo under its limit: that price, or the limit itself, the harsher case.
const (
	Live    = "live"
	AtLimit = "limit"
)

// LongestWait is the most an order may wait, in seconds.
const LongestWait = 120

// What ends the wait of an order that was not filled.
const (
	RanOut  = "wait"
	Signal  = "signal" // a newer one of its index, or one that closes
	Hours   = "hours"
	Release = "release"
	Day     = "day"
)

// Rule is how an entry is bought with a limit.
type Rule struct {
	Reference string
	Percent   pynum.Number // over the reference, or under it
	Wait      pynum.Number // seconds
	Unfilled  string
	Paid      string
}

// On says whether entries are bought with a limit.
func (r Rule) On() bool { return r.Reference != "" && r.Reference != Off }

// Price is the limit, given its reference and the last price at which the turbo may be quoted that is not above one.
func (r Rule) Price(reference float64, tickBelow func(float64) float64) float64 {
	return tickBelow(reference * (1 + r.Percent.Float()/100))
}

// Pays is what an order with a limit pays of a turbo offered at a price; false when that is over the limit.
func (r Rule) Pays(offered, limit float64) (float64, bool) {
	switch {
	case offered > limit:
		return 0, false
	case r.Paid == AtLimit:
		return limit, true
	}
	return offered, true
}

// Unreached says why an entry bought nothing: its limit, what the turbo was offered at as the order arrived, the least it was
// while it waited, and how long that was. why is what ended the wait before its time, "" when it ran out.
func Unreached(limit, offered, least, waited float64, why string) string {
	said := fmt.Sprintf("Limit not reached: %s, the turbo offered at %s as the order arrived", pynum.General(limit, 6), pynum.General(offered, 6))
	if waited > 0 {
		said += fmt.Sprintf(", at %s at best in the %s s it waited", pynum.General(least, 6), pynum.General(pynum.Round(waited, 1), 6))
	}
	if why != "" {
		said += "; " + why
	}
	return said
}
