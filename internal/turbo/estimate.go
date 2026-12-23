package turbo

import (
	"fmt"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// Smaller moves of the index between two quotes teach nothing: the quote's own moment, its spread and the issuer's
	// rounding weigh more than the move.
	leastMove = 8.0
	// The last moves a sensitivity is the median of, and how many it needs before it stands for the prior.
	keptMoves, neededMoves = 20, 5
	// Euros of turbo per index point until learned: a cent of a dollar, at the euro's rate of October 2026.
	priorSensitivity = 0.0086
	// A quote of the index is fresh for so many seconds, Saxo's last quote of the turbo for so many.
	indexFresh, QuoteFresh = 2.0, 90.0
	// MostStep is the furthest from Saxo's last bid, as a share of it, an estimate is believed: past it, the index is of
	// another market's moment, or its feed jumped.
	MostStep = 0.25
)

// reasonMost is what a close reason's column holds, "Performance ()" around it.
const reasonMost = 128 - len("Performance ()")

// IndexBetweenQuotes says whether positions are judged on the index between Saxo's quotes
// (trade.config.position_management.index_between_quotes): not unless the configuration says true.
func IndexBetweenQuotes(positionManagement *pyjson.Object) bool {
	on, _ := positionManagement.Get("index_between_quotes").(bool)
	return on
}

// FollowedEpic is the Capital.com instrument positions are judged on between quotes: the one the feed records of the
// single index the trader takes. None with several, since a position does not say which index it was bought for, nor
// while the feed is off.
func FollowedEpic(capitalFeed, indices *pyjson.Object) string {
	if indices.Len() != 1 {
		return ""
	}
	for indice := range indices.Keys() {
		return IndexEpic(capitalFeed, indice)
	}
	return ""
}

// IndexEpic is the Capital.com instrument an index is read from, while the feed records it; "" otherwise. A feed whose
// section names no instrument records US100, labelled us100.
func IndexEpic(capitalFeed *pyjson.Object, indice string) string {
	if !pyjson.Truthy(capitalFeed.Get("enabled")) {
		return ""
	}
	if !capitalFeed.Has("instruments") {
		if indice == "us100" {
			return "US100"
		}
		return ""
	}
	instruments, _ := capitalFeed.Get("instruments").([]any)
	for _, one := range instruments {
		instrument, _ := one.(*pyjson.Object)
		if label, is := instrument.Get("label").(string); is && label == indice && pyjson.Truthy(instrument.Get("epic")) {
			return pytext.Str(instrument.Get("epic"))
		}
	}
	return ""
}

// Sensitivity is how many euros a turbo moves for a point of its index, learned from its own quotes: each two between
// which the index moved enough give one, and the median of the last ones stands. It is never read from the knock-out
// level, which is not a TurboXL's financing level.
//
// Until it is learned a prior stands for it: on the eight turbos of 26-30 October 2026, long and short, every one moved
// 0.0083 to 0.0089 € a point.
type Sensitivity struct {
	direction Direction
	bid       float64 // the quote the next move is counted from, with the index then
	index     float64
	anchored  bool
	moves     [keptMoves]float64 // the last ones, oldest first
	count     int
	learned   float64
}

// NewSensitivity is that of a turbo of a direction, with nothing learned yet.
func NewSensitivity(direction Direction) Sensitivity { return Sensitivity{direction: direction} }

// Quote learns from a new quote of the turbo, with the index at that moment.
func (s *Sensitivity) Quote(bid, index float64) {
	if bid <= 0 {
		s.anchored = false
		return
	}
	if s.anchored {
		moved := index - s.index
		if math.Abs(moved) < leastMove {
			return // counted from the same quote until the index has moved enough
		}
		if ratio := (bid - s.bid) / moved * s.direction.sign(); ratio > 0 {
			s.learn(ratio)
		}
	}
	s.bid, s.index, s.anchored = bid, index, true
}

// Lost is a new quote of the turbo while the index is not known: the move is lost.
func (s *Sensitivity) Lost() { s.anchored = false }

func (s *Sensitivity) learn(ratio float64) {
	if s.count == keptMoves {
		copy(s.moves[:], s.moves[1:])
		s.count--
	}
	s.moves[s.count] = ratio
	s.count++
	if s.count >= neededMoves {
		sorted := s.moves
		slices.Sort(sorted[:s.count])
		s.learned = pynum.MedianSorted(sorted[:s.count])
	}
}

// Value is the sensitivity as learned, else the prior while it is below the turbo's price for each point between the
// index and its knock-out level, at a quote and the index then: what any turbo of that kind is above. False when neither
// can be believed. level is the knock-out level, 0 when it is not known.
func (s *Sensitivity) Value(bid, index, level float64) (float64, bool) {
	if s.count >= neededMoves {
		return s.learned, true
	}
	if level == 0 || bid <= 0 {
		return 0, false
	}
	distance := math.Abs(index - level)
	return priorSensitivity, distance > 0 && priorSensitivity <= bid/distance
}

// EstimatedBid is a turbo's bid now: Saxo's last, moved as the index moved since.
func EstimatedBid(lastBid, lastIndex, index, sensitivity float64, direction Direction) float64 {
	return lastBid + float64(direction.sign()*sensitivity*(index-lastIndex))
}

// Quote is Saxo's last quote of a turbo: its bid, when it came, and the index then, when it was known.
type Quote struct {
	Bid, At, Index float64
	IndexKnown     bool
}

// Estimate is a turbo's bid estimated between Saxo's quotes, from the last of them.
type Estimate struct {
	Bid  float64
	From Quote
}

// Between is what is kept of a position to judge it between Saxo's quotes: the last of them, and how its turbo follows
// the index. One per position. Only quotes it may be judged on are given to it (Fresh).
//
// Measured on the turbos of 26-30 October 2026 (57,468 pairs of quotes), the estimate was 0.12 % from Saxo's next quote
// at the median and 0.59 % at the 95th percentile, Saxo's standing bid 0.25 % and 1.37 %.
type Between struct {
	last        Quote
	quoted      bool
	sensitivity Sensitivity
}

// Quoted is a new quote of Saxo's, of a turbo of that direction.
func (b *Between) Quoted(quote Quote, direction Direction) {
	if b.sensitivity.direction != direction {
		b.sensitivity = NewSensitivity(direction)
	}
	if quote.IndexKnown {
		b.sensitivity.Quote(quote.Bid, quote.Index)
	} else {
		b.sensitivity.Lost()
	}
	b.last, b.quoted = quote, true
}

// Last is Saxo's last quote of it, if there was one.
func (b *Between) Last() (Quote, bool) { return b.last, b.quoted }

// Estimate is the bid at now, estimated from a quote of the index that came at indexAt; or why it is not to be judged on.
// level is the turbo's knock-out level, 0 when it is not known.
func (b *Between) Estimate(index, indexAt, now, level float64) (Estimate, string) {
	if !b.quoted {
		return Estimate{}, "no quote of Saxo's to start from"
	}
	if now-indexAt > indexFresh {
		return Estimate{}, "no fresh quote of the index"
	}
	if !b.last.IndexKnown {
		return Estimate{}, "the index was not known at Saxo's last quote"
	}
	if now-b.last.At > QuoteFresh {
		return Estimate{}, "Saxo's last quote of it is too old"
	}
	// The prior is checked against the price a point of distance of that quote: its bid, and the index then.
	sensitivity, known := b.sensitivity.Value(b.last.Bid, b.last.Index, level)
	if !known {
		return Estimate{}, "its sensitivity to the index is not known yet"
	}
	if level != 0 && (index-level)*b.sensitivity.direction.sign() <= 0 {
		return Estimate{}, "the index is at or past its knock-out level"
	}
	bid := EstimatedBid(b.last.Bid, b.last.Index, index, sensitivity, b.sensitivity.direction)
	if bid <= 0 || b.last.Bid <= 0 || math.Abs(bid/b.last.Bid-1) > MostStep {
		return Estimate{}, "the estimate is too far from Saxo's last bid"
	}
	return Estimate{bid, b.last}, ""
}

// Reason is the reason of a sale decided on the estimate: the threshold's own words, then the index, the estimate and
// Saxo's last bid with its age, held to what the close reason's column takes.
func (e Estimate) Reason(reason, epic string, now float64) string {
	reason = fmt.Sprintf("%s; %s between quotes", reason, epic)
	said := fmt.Sprintf("%s: %s from %s, %d s", reason, price(e.Bid), price(e.From.Bid), max(0, pynum.RoundInt(now-e.From.At)))
	if pytext.Len(said) <= reasonMost {
		return said
	}
	return pytext.Head(reason, reasonMost)
}

func price(x float64) string { return pynum.General(pynum.Round(x, 4), 6) }
