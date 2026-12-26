package monitor

import (
	"cmp"
	"slices"

	"github.com/IOITI/wata/internal/rules"
)

// fillWithin is how many seconds a sale that Saxo took is given to be filled in, before the position is looked at again.
const fillWithin = 20.0

// intent is a position to be sold, kept until Saxo no longer lists it.
//
// A sale can fail and work a little later: no quote around a release, Saxo saying that the position cannot be closed now, a
// request refused, an order taken that waits for a quote. So its tries are spaced, and what fails is said less and less
// often: on 14 October 2026 the turbo held through a release was quoted for none of 250 seconds, and each price that came
// had it tried and said again.
type intent struct {
	id, direction string  // the direction "" while it is not known
	reason        string  // the first one it was decided for
	since         float64 // every moment here is in seconds since 1970
	// A threshold was just crossed: the first try asks nothing of Saxo before it sells.
	urgent bool
	left   bool // the monitor before this one was to sell it, and left it in the table (tosell.go)

	attempts  int    // the tries that failed
	lastError string // why the last one did
	nextAt    float64
	taken     bool // Saxo took an order for it, and still lists it

	alerts    int // how many times its failures were said, and when last
	alertedAt float64
	bid       float64 // the last one seen, to know when it is quoted again; 0 for none
}

// alertGap is how long after its failures were said so many times they are said again: 5, 10 and 15 minutes after the
// first, then half an hour, then every hour.
func alertGap(alerts int) float64 {
	switch {
	case alerts <= 3:
		return 300
	case alerts == 4:
		return 1800
	}
	return 3600
}

// intents are the positions to sell, in the order that was decided.
type intents []*intent

// of is what was decided of a position, nil when nothing was.
func (all intents) of(id string) *intent {
	if at := slices.IndexFunc(all, func(one *intent) bool { return one.id == id }); at >= 0 {
		return all[at]
	}
	return nil
}

// want has a position sold: it is due at once. One already to be sold keeps its first reason.
func (all *intents) want(decided intent, now float64) *intent {
	one := all.of(decided.id)
	if one == nil {
		decided.since, decided.nextAt = now, now
		one = &decided
		*all = append(*all, one)
	} else if one.direction == "" {
		one.direction = decided.direction
	}
	return one
}

// due are those to try now, the oldest first: still listed by Saxo, their wait over.
func (all intents) due(now float64, listed func(id string) bool) []*intent {
	var due []*intent
	for _, one := range all {
		if now >= one.nextAt && listed(one.id) {
			due = append(due, one)
		}
	}
	slices.SortStableFunc(due, func(a, b *intent) int { return cmp.Compare(a.since, b.since) })
	return due
}

// accepted notes that Saxo took the order that sells a position: nothing more is sent before it had time to be filled.
func (all intents) accepted(id string, now float64) {
	if one := all.of(id); one != nil {
		one.taken, one.nextAt = true, now+fillWithin
	}
}

// quoted notes a bid of a position to be sold. When it moved its market is back, and the next try comes soon.
func (one *intent) quoted(bid, now float64) {
	if one.bid != 0 && bid != one.bid {
		one.nextAt = min(one.nextAt, now+rules.MaxRetryWait)
	}
	one.bid = bid
}

// failed notes a try that did not sell a position, and says whether the operator is to be told of it now.
func (all intents) failed(id, why string, now float64) bool {
	one := all.of(id)
	if one == nil {
		return false
	}
	one.attempts++
	one.lastError = why
	one.nextAt = now + rules.RetryAfter(one.attempts, now-one.since)
	if one.alerts > 0 && now-one.alertedAt < alertGap(one.alerts) {
		return false
	}
	one.alerts++
	one.alertedAt = now
	return true
}

// gone takes out those that Saxo no longer lists: sold, by WATA or by anyone else.
func (all *intents) gone(listed func(id string) bool) []*intent {
	var ended []*intent
	*all = slices.DeleteFunc(*all, func(one *intent) bool {
		if listed(one.id) {
			return false
		}
		ended = append(ended, one)
		return true
	})
	return ended
}
