package recorded

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// NextQuoteWithin is how long, in seconds, the next quote of a turbo is looked for: Saxo's came every 30 seconds, 80
	// apart at most on 19 October 2026. Without one by then, the quote standing is the price.
	NextQuoteWithin = 120
	// How far back a turbo's last new quote is looked for.
	lastChangeWithin = 3600
	// The bids a turbo's decimals are read from.
	decimalsRead = 200
)

// Turbo says which turbo a series is of, as the recorder named it.
type Turbo struct {
	ID          int64 // the recorder's own number of it
	UIC         *int64
	AssetType   string
	Symbol      *string
	Description *string
	Issuer      *string
	Level       float64 // its knock-out level
	Direction   turbo.Direction
	Currency    *string
}

// Object is how a trade's file says it.
func (t *Turbo) Object() *pyjson.Object {
	return pyjson.Obj(
		"instrument_id", t.ID, "uic", orNull(t.UIC), "asset_type", t.AssetType, "symbol", orNull(t.Symbol),
		"description", orNull(t.Description), "issuer", orNull(t.Issuer), "barrier", t.Level,
		"direction", string(t.Direction), "currency", orNull(t.Currency),
	)
}

func orNull[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

// Bar is ten seconds of a turbo's quotes. An ask is NaN where it had none.
type Bar struct {
	At                int64
	Open, High, Low   float64 // of its bid
	Close             float64
	AskOpen, AskClose float64
	DelayMinutes      int32 // how late Saxo said its last quote was
	changed, renewed  bool  // a new quote in it, or as it opened; during it alone
}

// Quote is a bid and an ask, NaN when the turbo had none.
type Quote struct{ Bid, Ask float64 }

// HasAsk says whether the turbo could be bought at that quote.
func (q Quote) HasAsk() bool { return !math.IsNaN(q.Ask) }

// Series are the bars of a turbo for a day, oldest first.
type Series struct {
	Turbo Turbo
	Bars  []Bar

	studied  bool
	decimals int
	high     float64
}

// study works out what a trade asks again and again of the bars.
func (s *Series) study() {
	if s.studied {
		return
	}
	s.studied = true
	s.high = math.NaN()
	for i := range s.Bars {
		bar := &s.Bars[i]
		if i == 0 || bar.High > s.high {
			s.high = bar.High
		}
		noOpen, noClose := math.IsNaN(bar.AskOpen), math.IsNaN(bar.AskClose)
		inside := bar.High != bar.Low || bar.Open != bar.Close || noOpen != noClose || !noOpen && bar.AskOpen != bar.AskClose
		bar.renewed = inside
		bar.changed = inside || i > 0 && bar.Open != s.Bars[i-1].Close
	}
	s.decimals = 2
	for _, bar := range s.Bars[:min(len(s.Bars), decimalsRead)] {
		s.decimals = max(s.decimals, decimalsOf(bar.Close), decimalsOf(bar.Open))
	}
	s.decimals = min(s.decimals, 4)
}

// decimalsOf is how many decimals a price is written with, of the first six.
func decimalsOf(price float64) int {
	if math.IsNaN(price) {
		return 0
	}
	text := strings.TrimRight(pynum.Fixed(price, 6), "0")
	return len(text) - strings.IndexByte(text, '.') - 1
}

// ChangedInside says whether Saxo sent the turbo a new quote during bar i, as its prices tell it: they agree with the
// recorder's count of updates in 99.8 % of the bars of October 2026.
func (s *Series) ChangedInside(i int) bool {
	s.study()
	return s.Bars[i].renewed
}

// Changed says whether bar i has a new quote: during it, or the one it opened on after a hole.
func (s *Series) Changed(i int) bool {
	s.study()
	return s.Bars[i].changed
}

// Decimals are those its quotes have: two at least, since a turbo is quoted to the cent.
func (s *Series) Decimals() int {
	s.study()
	return s.decimals
}

// High is the day's highest bid, NaN without a bar.
func (s *Series) High() float64 {
	s.study()
	return s.high
}

// From is the place of the first bar that begins at or after a moment.
func (s *Series) From(moment int64) int {
	if len(s.Bars) == 0 || moment <= s.Bars[0].At {
		return 0
	}
	// Where it is when no bar is missing.
	guess := int((moment - s.Bars[0].At) / Step)
	if guess < len(s.Bars) && s.Bars[guess].At == moment && s.Bars[guess-1].At < moment {
		return guess
	}
	return sort.Search(len(s.Bars), func(i int) bool { return s.Bars[i].At >= moment })
}

// At is the place of the bar that begins at a boundary; false when the turbo was not quoted then.
func (s *Series) At(boundary int64) (int, bool) {
	i := s.From(boundary)
	return i, i < len(s.Bars) && s.Bars[i].At == boundary
}

// QuoteAt is the quote standing at a boundary, which the bar that begins there opened on.
func (s *Series) QuoteAt(boundary int64) (Quote, bool) {
	i, there := s.At(boundary)
	if !there {
		return Quote{}, false
	}
	return Quote{s.Bars[i].Open, s.Bars[i].AskOpen}, true
}

// NextQuote is the quote Saxo sent the turbo after the one standing at a boundary: the bid and ask at the end of the
// first bar from there in which it changed. False when it did not within NextQuoteWithin. The first bar opens on the
// quote standing: only what changed during it counts.
func (s *Series) NextQuote(boundary int64) (Quote, bool) {
	s.study()
	first := s.From(boundary)
	for i := first; i < len(s.Bars) && s.Bars[i].At < boundary+NextQuoteWithin; i++ {
		bar := &s.Bars[i]
		if bar.renewed || i != first && bar.changed {
			return Quote{bar.Close, bar.AskClose}, true
		}
	}
	return Quote{}, false
}

// LastChange is when Saxo last sent the turbo a new quote before a boundary, taken to be the middle of the ten seconds
// it came in, and the place of that bar; false when that is over an hour. While Saxo sends nothing the recorder writes
// the standing quote again every ten seconds: the bars alone tell how old it is.
func (s *Series) LastChange(boundary int64) (at float64, place int, found bool) {
	s.study()
	for i := s.From(boundary) - 1; i >= 0 && s.Bars[i].At >= boundary-lastChangeWithin; i-- {
		if i == 0 || s.Bars[i].changed { // the day's first bar is its first quote
			return float64(s.Bars[i].At) + Step/2, i, true
		}
	}
	return 0, 0, false
}

// Alive says whether the turbo was recorded around a boundary: before it and after.
func (s *Series) Alive(boundary int64) bool {
	return len(s.Bars) > 0 && s.Bars[0].At <= boundary && boundary <= s.Bars[len(s.Bars)-1].At
}

// TickBelow is the last price the turbo can be quoted at that is not above one.
func (s *Series) TickBelow(price float64) float64 {
	ticks := math.Pow10(s.Decimals())
	return math.Floor(pynum.Round(price*ticks, 6)) / ticks
}

// sorted puts the bars in the order of their time.
func (s *Series) sorted() {
	byTime := func(a, b Bar) int { return int(a.At - b.At) }
	if !slices.IsSortedFunc(s.Bars, byTime) {
		slices.SortStableFunc(s.Bars, byTime)
	}
}
