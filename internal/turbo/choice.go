package turbo

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/IOITI/wata/internal/pynum"
)

// CandidateLimit is how many turbos of a search the trader looks at: the nearest to their knock-out level.
const CandidateLimit = 20

// Prices are what Saxo says of a turbo when it is asked what it costs.
type Prices struct {
	Bid, Ask     float64
	HasBid       bool
	HasAsk       bool
	NoMarket     bool // Saxo says there is no market for its bid or its ask, or that its market is closed
	DelayMinutes int  // how late Saxo says the quote is: a session below FullTradingAndChat is served delayed prices
}

// Open says whether the turbo can be bought now: it has a bid, on an open market, and its quote is not late.
func (p Prices) Open() bool { return p.HasBid && !p.NoMarket && p.DelayMinutes == 0 }

// spread is the quote's spread in percent of its ask; false when it cannot be read.
func (p Prices) spread() (float64, bool) {
	if !p.HasBid || !p.HasAsk || p.Ask <= 0 {
		return 0, false
	}
	return (p.Ask - p.Bid) / p.Ask * 100, true
}

// Preference is which turbos the operator wants (trade.config.turbo_preference): a price range, and the widest spread
// bought, in percent of the ask; no limit at 0.
type Preference struct {
	MinPrice, MaxPrice pynum.Number
	MaxSpread          pynum.Number
}

// InRange says whether a bid is in the price range.
func (p Preference) InRange(bid float64) bool {
	return p.MinPrice.Float() <= bid && bid <= p.MaxPrice.Float()
}

// Shortage is why no turbo can be bought among the candidates.
type Shortage int

// They come in the order the trader finds them out.
const (
	NoBid        Shortage = iota + 1 // none has a bid
	NoMarket                         // none is on a market open to it
	Delayed                          // Saxo's quotes are late: nothing is bought on them
	NoneInRange                      // none is in the price range
	SpreadTooBig                     // none of those has a spread narrow enough
)

// NotFound says why no turbo is bought, in the trader's words but for NoMarket, where the trader names what it looked
// for.
type NotFound struct {
	Shortage Shortage
	Reason   string
	// How many turbos came that far: those on an open market when none is in the price range, those in the range when
	// no spread is narrow enough.
	Left int
}

func (n *NotFound) Error() string { return n.Reason }

// ByLevel orders turbos as the trader looks at them: the nearest to their knock-out level first, a long's the highest
// and a short's the lowest. It is given the levels of two turbos.
func ByLevel(direction Direction, a, b float64) int {
	if direction == Short {
		return cmp.Compare(a, b)
	}
	return cmp.Compare(b, a)
}

// Choose gives the place, among the candidates, of the turbo to buy: the cheapest bid of those quoted now, on an open
// market, in the price range, with a spread that is not too wide. The first of two alike is taken.
func Choose(candidates []Prices, preference Preference) (int, *NotFound) {
	chosen := -1
	quoted, open, inRange, delay := 0, 0, 0, 0
	narrowest, readable := 0.0, false
	for i, one := range candidates {
		if !one.HasBid {
			continue
		}
		quoted++
		delay = max(delay, one.DelayMinutes)
		if !one.Open() {
			continue
		}
		open++
		if !preference.InRange(one.Bid) {
			continue
		}
		inRange++
		if limit := preference.MaxSpread.Float(); limit != 0 {
			spread, read := one.spread()
			if read && (!readable || spread < narrowest) {
				narrowest, readable = spread, true
			}
			if !read || spread > limit {
				continue
			}
		}
		if chosen < 0 || one.Bid < candidates[chosen].Bid {
			chosen = i
		}
	}
	switch {
	case quoted == 0:
		return -1, &NotFound{Shortage: NoBid, Reason: "No instruments with Bid data after filtering."}
	case open == 0 && delay > 0:
		return -1, &NotFound{Shortage: Delayed, Reason: fmt.Sprintf("Saxo's quotes of the turbos are delayed by %d min: none is bought "+
			"on them (is WATA's session at Saxo below FullTradingAndChat?)", delay)}
	case open == 0:
		return -1, &NotFound{Shortage: NoMarket, Reason: "No markets available"}
	case inRange == 0:
		return -1, &NotFound{NoneInRange, fmt.Sprintf("No turbos in price range %s-%s.", preference.MinPrice, preference.MaxPrice), open}
	case chosen < 0:
		said := ""
		if readable {
			said = fmt.Sprintf("; the narrowest was %.2f %%", narrowest)
		}
		return -1, &NotFound{SpreadTooBig, fmt.Sprintf("No turbo in price range %s-%s with a spread of %s %% or less%s.",
			preference.MinPrice, preference.MaxPrice, pynum.General(preference.MaxSpread.Float(), 6), said), inRange}
	}
	return chosen, nil
}

// Nearest keeps the turbos the trader looks at of those a search gave, in its order. level is a turbo's knock-out level.
func Nearest[T any](found []T, direction Direction, level func(T) float64) []T {
	sorted := slices.Clone(found)
	slices.SortStableFunc(sorted, func(a, b T) int { return ByLevel(direction, level(a), level(b)) })
	return sorted[:min(len(sorted), CandidateLimit)]
}
