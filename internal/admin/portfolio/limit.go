package portfolio

import (
	"cmp"
	"slices"
)

// Limits end the day of a whole portfolio once it has lost, or made, so much of the account; nil for none.
type Limits struct{ Loss, Target *float64 }

// Any says whether there is one.
func (l Limits) Any() bool { return l.Loss != nil || l.Target != nil }

func (l Limits) reached(made float64) bool {
	return l.Loss != nil && made <= -*l.Loss || l.Target != nil && made >= *l.Target
}

// held is a session of a portfolio under its limits: what it then makes, and how many trades it leaves out. The members'
// trades are taken in the order they were opened, and none once those closed before it have ended the day. What is open then
// goes on to its own end.
func (l Limits) held(members []*Member, day string) (made float64, left int) {
	type one struct {
		Deal
		made float64
	}
	var all, kept []one
	for _, member := range members {
		for _, deal := range member.Days[day].Deals {
			all = append(all, one{deal, float64(deal.Made*member.Share) / 100})
		}
	}
	slices.SortStableFunc(all, func(a, b one) int { return cmp.Compare(a.Opened, b.Opened) })
	over := func(at float64) bool {
		made := 0.0
		for _, before := range kept { // as they closed
			if before.Closed > at {
				return false
			}
			if made += before.made; l.reached(made) {
				return true
			}
		}
		return false
	}
	for i, next := range all {
		if over(next.Opened) {
			left = len(all) - i
			break
		}
		kept = append(kept, next)
		slices.SortStableFunc(kept, func(a, b one) int { return cmp.Compare(a.Closed, b.Closed) })
		made += next.made
	}
	return made, left
}
