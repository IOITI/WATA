package prices

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// mostLag is how many seconds one price is looked for behind the other, or ahead of it.
	mostLag = 90
	// leastOverlap is over how many seconds both must stand for a shift between them to count.
	leastOverlap = 30
)

// price is a bid or an ask, which Saxo may not give.
type price struct {
	of float64
	is bool
}

func priceIn(value any) price {
	number, is := pyjson.Number(value)
	return price{number, is}
}

func (p price) orNull() any {
	if !p.is {
		return nil
	}
	return p.of
}

// quote is what one of the two prices of a turbo stood at, once one of Saxo's messages was taken.
type quote struct {
	at                         float64 // seconds since the stream opened
	feed                       string  // info or tradable
	uic                        int
	bid, ask                   price
	priceTypeBid, priceTypeAsk any
	marketState                any
	delayed                    any // in minutes, an int
	updated                    any // Saxo's own time of it, when it says one
}

func quoteIn(row *pyjson.Object, feed string, uic int, at float64) quote {
	said := row.In("Quote")
	q := quote{
		at: pynum.Round(at, 3), feed: feed, uic: uic, bid: priceIn(said.Get("Bid")), ask: priceIn(said.Get("Ask")),
		priceTypeBid: said.Get("PriceTypeBid"), priceTypeAsk: said.Get("PriceTypeAsk"), marketState: said.Get("MarketState"),
		updated: row.Get("LastUpdated"),
	}
	if minutes, is := pyjson.Real(said.Get("DelayedByMinutes")); is {
		q.delayed = int(minutes)
	}
	return q
}

// object is the quote as the file of a run has it.
func (q quote) object() *pyjson.Object {
	return pyjson.Obj(
		"kind", "quote", "at", q.at, "feed", q.feed, "uic", q.uic, "bid", q.bid.orNull(), "ask", q.ask.orNull(),
		"price_type_bid", q.priceTypeBid, "price_type_ask", q.priceTypeAsk, "market_state", q.marketState,
		"delayed_minutes", q.delayed, "last_updated", q.updated,
	)
}

// percentile is the value under which a share of the values lie, between the two nearest.
func percentile(sorted []float64, share float64) float64 {
	place := float64(float64(len(sorted)-1) * share)
	low := int(place)
	high := min(low+1, len(sorted)-1)
	return sorted[low] + float64((sorted[high]-sorted[low])*(place-float64(low)))
}

// spread is how far values go: nil for none.
type spread struct{ median, p90, most float64 }

func spreadOf(values []float64, digits int) *spread {
	if len(values) == 0 {
		return nil
	}
	sorted := slices.Sorted(slices.Values(values))
	return &spread{
		pynum.Round(percentile(sorted, 0.5), digits), pynum.Round(percentile(sorted, 0.9), digits), pynum.Round(sorted[len(sorted)-1], digits),
	}
}

func (s *spread) object() any {
	if s == nil {
		return nil
	}
	return pyjson.Obj("median", s.median, "p90", s.p90, "max", s.most)
}

// changes are the moments a price changed: a bid or an ask other than those before. The first quote is no change, and a
// message without one is passed over.
func changes(quotes []quote) []float64 {
	var moments []float64
	var last *quote
	for i, q := range quotes {
		if !q.bid.is && !q.ask.is {
			continue
		}
		if last != nil && (q.bid != last.bid || q.ask != last.ask) {
			moments = append(moments, q.at)
		}
		last = &quotes[i]
	}
	return moments
}

// heard is what came of one price of a turbo.
type heard struct {
	messages, changes int
	between           *spread // of the seconds between two changes
	priceTypes        []string
	marketStates      []string
	delayed           any // the most minutes it was late, null when nothing came
}

func heardIn(quotes []quote) heard {
	moments := changes(quotes)
	h := heard{messages: len(quotes), changes: len(moments)}
	var between []float64
	for i := 1; i < len(moments); i++ {
		between = append(between, moments[i]-moments[i-1])
	}
	h.between = spreadOf(between, 3)
	for _, q := range quotes {
		h.priceTypes = append(h.priceTypes, pytext.Str(q.priceTypeBid)+"/"+pytext.Str(q.priceTypeAsk))
		if pyjson.Truthy(q.marketState) {
			h.marketStates = append(h.marketStates, pytext.Str(q.marketState))
		}
		late, _ := q.delayed.(int)
		if most, told := h.delayed.(int); !told || late > most {
			h.delayed = late
		}
	}
	h.priceTypes, h.marketStates = eachOnce(h.priceTypes), eachOnce(h.marketStates)
	return h
}

func eachOnce[T cmp.Ordered](values []T) []T {
	slices.Sort(values)
	return slices.Compact(values)
}

func (h *heard) object() *pyjson.Object {
	return pyjson.Obj(
		"messages", h.messages, "changes", h.changes, "seconds_between_changes", h.between.object(),
		"price_types", h.priceTypes, "market_states", h.marketStates, "delayed_minutes", h.delayed,
	)
}

// asksEachSecond is the ask that stood at each whole second of a run: the last one received by then.
func asksEachSecond(quotes []quote, seconds float64) []price {
	sorted := slices.SortedStableFunc(slices.Values(quotes), func(a, b quote) int { return cmp.Compare(a.at, b.at) })
	asks := make([]price, int(seconds)+1)
	standing, next := price{}, 0
	for second := range asks {
		for ; next < len(sorted) && sorted[next].at <= float64(second); next++ {
			if sorted[next].ask.is {
				standing = sorted[next].ask
			}
		}
		asks[second] = standing
	}
	return asks
}

// gap is how far the InfoPrice's ask stood from the tradable one, in percent of it, over the seconds both stood.
type gap struct {
	seconds int
	percent *spread
	signed  float64 // the median, over zero when the InfoPrice is the dearer
}

func apart(info, tradable []price) *gap {
	var signed, far []float64
	for second := range min(len(info), len(tradable)) {
		one, other := info[second], tradable[second]
		if one.is && other.is && other.of != 0 {
			percent := (one.of - other.of) / other.of * 100
			signed, far = append(signed, percent), append(far, math.Abs(percent))
		}
	}
	if len(signed) == 0 {
		return nil
	}
	slices.Sort(signed)
	return &gap{len(signed), spreadOf(far, 4), pynum.Round(percentile(signed, 0.5), 4)}
}

func (g *gap) object() any {
	if g == nil {
		return nil
	}
	return pyjson.Obj("seconds", g.seconds, "percent", g.percent.object(), "signed_median_percent", g.signed)
}

// lead is by how many seconds the InfoPrice trails the tradable price: how much later the tradable asks must be read for them
// to stand closest to the InfoPrice's. Over zero, the InfoPrice shows so many seconds later what the tradable price showed.
type lead struct {
	seconds      int
	then, atOnce float64 // how far apart they stand on average, in percent, read so and at the same moment
}

func leadOf(info, tradable []price) *lead {
	// distance is how far apart they stand when the tradable price is read some seconds before.
	distance := func(lag int) (percent float64, enough bool) {
		var differences []float64
		for second, one := range info {
			source := second - lag
			if !one.is || source < 0 || source >= len(tradable) || !tradable[source].is || tradable[source].of == 0 {
				continue
			}
			differences = append(differences, math.Abs(one.of-tradable[source].of)/tradable[source].of*100)
		}
		if len(differences) < leastOverlap {
			return 0, false
		}
		return pynum.Sum(differences) / float64(len(differences)), true
	}
	atOnce, enough := distance(0)
	if !enough {
		return nil
	}
	best, closest := 0, atOnce
	for lag := -mostLag; lag <= mostLag; lag++ {
		percent, enough := distance(lag)
		if enough && (percent < closest || percent == closest && abs(lag) < abs(best)) {
			best, closest = lag, percent
		}
	}
	return &lead{best, pynum.Round(closest, 4), pynum.Round(atOnce, 4)}
}

func abs(n int) int { return max(n, -n) }

func (l *lead) object() any {
	if l == nil {
		return nil
	}
	return pyjson.Obj("seconds", l.seconds, "mean_percent_then", l.then, "mean_percent_at_once", l.atOnce)
}

// figures are the two prices of a turbo, side by side.
type figures struct {
	info, tradable heard
	apart          *gap
	lead           *lead
}

func (f *figures) object() *pyjson.Object {
	return pyjson.Obj("info", f.info.object(), "tradable", f.tradable.object(), "apart", f.apart.object(), "lead", f.lead.object())
}

// figuresOf compares the two prices of a turbo over a run.
func figuresOf(quotes []quote, uic int, seconds float64) *figures {
	of := func(feed string) (mine []quote) {
		for _, q := range quotes {
			if q.feed == feed && q.uic == uic {
				mine = append(mine, q)
			}
		}
		return mine
	}
	info, tradable := of(infoFeed), of(tradableFeed)
	infoAsks, tradableAsks := asksEachSecond(info, seconds), asksEachSecond(tradable, seconds)
	return &figures{heardIn(info), heardIn(tradable), apart(infoAsks, tradableAsks), leadOf(infoAsks, tradableAsks)}
}
