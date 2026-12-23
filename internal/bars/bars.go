// Package bars makes bars of prices: the ten seconds of an instrument's quotes that its recorder writes, and from those
// the bars of any length and the range bars that the charts show and a Pine script runs on.
//
// Everything is computed from what is given: the package reads no clock and keeps nothing on a disk. A moment is a
// number of seconds since 1970, and a bar is known by the one it begins at.
package bars

import (
	"math"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Seconds is how long a recorded bar lasts. Each begins at :00, :10, :20...
const Seconds = 10

// StartOf is when the ten seconds a moment falls in begin.
func StartOf(at time.Time) int64 { return floor(at.Unix(), Seconds) }

// floor is the last multiple of step at or before a moment.
func floor(at, step int64) int64 { return at - pynum.ModInt(at, step) }

// missing is a NaN of its own, apart from the one a calculation gives.
const missing = 0x7ff8_0000_0000_5741

// Missing is a price that is not there, such as the ask of ten seconds in which nobody offered the instrument. No
// comparison takes it for a price, so a column of prices needs no other to say which it has.
func Missing() float64 { return math.Float64frombits(missing) }

// IsMissing says whether a price is not there. One that was recorded as no number at all is there, as it is in Python.
func IsMissing(price float64) bool { return math.Float64bits(price) == missing }

// Quote is what an instrument is bid and asked. It is not a trade: it holds until the next one.
type Quote struct {
	Bid float64
	Ask float64 // Missing when there is none
	// DelayedMinutes is how late Saxo says it is.
	DelayedMinutes int
}

// Equal says whether two quotes say the same thing: nothing moved from one to the other.
func (q Quote) Equal(other Quote) bool {
	return q.Bid == other.Bid && q.DelayedMinutes == other.DelayedMinutes &&
		(q.Ask == other.Ask || IsMissing(q.Ask) && IsMissing(other.Ask))
}

// ReadQuote is the quote in a row of Saxo's stream of prices. There is none to record when the market is closed, when
// the instrument has no market (a turbo knocked out), and when its prices may not be read. An index has no bid and no
// ask of its own: its mid is both.
func ReadQuote(row *pyjson.Object) (quote Quote, priced bool) {
	said, _ := row.Get("Quote").(*pyjson.Object)
	if said.Get("MarketState") == "Closed" || noPrice(said.Get("PriceTypeBid")) || noPrice(said.Get("PriceTypeAsk")) {
		return Quote{}, false
	}
	side := func(name string) (float64, bool) {
		if !said.Has(name) {
			name = "Mid"
		}
		return pyjson.Number(said.Get(name))
	}
	bid, priced := side("Bid")
	if !priced {
		return Quote{}, false
	}
	ask, asked := side("Ask")
	if !asked {
		ask = Missing()
	}
	delayed, _ := pyjson.Real(said.Get("DelayedByMinutes"))
	return Quote{bid, ask, int(delayed)}, true
}

func noPrice(priceType any) bool { return priceType == "NoMarket" || priceType == "NoAccess" }

// OHLC are the prices of a bar: its first, its highest, its lowest and its last.
type OHLC struct{ Open, High, Low, Close float64 }

// flat are the prices of a bar that opens, and has not moved.
func flat(price float64) OHLC { return OHLC{price, price, price, price} }

// whole says whether all four are there.
func (p OHLC) whole() bool {
	return !IsMissing(p.Open) && !IsMissing(p.High) && !IsMissing(p.Low) && !IsMissing(p.Close)
}

// take moves the bar to a price.
func (p *OHLC) take(price float64) {
	if price > p.High {
		p.High = price
	}
	if price < p.Low {
		p.Low = price
	}
	p.Close = price
}

// join adds the prices of the bar that follows, each of the four from the bars that have it.
func (p *OHLC) join(next OHLC) {
	if IsMissing(p.Open) {
		p.Open = next.Open
	}
	if IsMissing(p.High) || next.High > p.High {
		p.High = next.High
	}
	if IsMissing(p.Low) || next.Low < p.Low {
		p.Low = next.Low
	}
	if !IsMissing(next.Close) {
		p.Close = next.Close
	}
}

// Bar is ten seconds of an instrument's quotes. It opens on the quote that was standing when they began.
type Bar[K comparable] struct {
	Key   K
	Start int64
	Bid   OHLC
	Ask   OHLC // Missing throughout until there is an ask
	// Updates counts the changes of the quote received in the ten seconds: 0 when the one standing before them held.
	Updates        int
	DelayedMinutes int // of its last quote
}

// OpenOn is a bar that opens on the quote standing.
func OpenOn[K comparable](key K, start int64, standing Quote) Bar[K] {
	return Bar[K]{
		Key: key, Start: start, Bid: flat(standing.Bid), Ask: flat(standing.Ask), DelayedMinutes: standing.DelayedMinutes,
	}
}

// Take adds a change of the quote. One without an ask leaves the ask as it was.
func (b *Bar[K]) Take(quote Quote) {
	b.Bid.take(quote.Bid)
	switch {
	case IsMissing(quote.Ask):
	case IsMissing(b.Ask.Open):
		b.Ask = flat(quote.Ask)
	default:
		b.Ask.take(quote.Ask)
	}
	b.Updates++
	b.DelayedMinutes = quote.DelayedMinutes
}
