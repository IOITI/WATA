package simulated

import (
	"math"
	"slices"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules/entrylimit"
)

// How an order with a limit was filled.
const (
	OnArrival = "on_arrival" // the turbo was offered at its limit or under as it arrived
	Later     = "later"      // by a quote that came while it waited
)

// Limit is what a run keeps of an order bought with a limit.
type Limit struct {
	Reference string  // what it was counted from
	Counted   float64 // the price of that
	Price     float64
	ArrivedAt float64
	Offered   float64 // what a market order would have paid as it arrived
	Least     float64 // the least it was offered at until it was filled or cancelled
	Filled    string  // "" when it was not
	Ended     string  // what ended its wait, "" when it was filled
	OverAt    float64 // when it was filled, or its cancellation was over
	Then      string  // a market order followed
}

// Object is the limit as the files of a run have it.
func (l *Limit) Object() *pyjson.Object {
	var arrived, over any
	if l.ArrivedAt > 0 {
		arrived, over = recorded.UTC(l.ArrivedAt), recorded.UTC(l.OverAt)
	}
	return pyjson.Obj(
		"reference", l.Reference, "counted_from", l.Counted, "price", l.Price, "arrived_at", arrived, "offered", l.Offered, "least", l.Least,
		"filled", textOrNull(l.Filled), "ended", textOrNull(l.Ended), "over_at", over, "then", textOrNull(l.Then),
	)
}

// following is the next signal the trader would hear of while an order of one waits: a newer one of its index, which replaces
// it in the web server's store, or one that closes. Nil when none comes.
func following(event *Event, coming []Event) *Event {
	i := slices.IndexFunc(coming, func(one Event) bool { return one.Indice == event.Indice || Closes(one.Action) })
	if i < 0 {
		return nil
	}
	return &coming[i]
}

// limited is the limit of an order: over the ask it would be sized on, or over that ask as the index says it is by then. The
// standing one serves when the index is not known.
func (a *Account) limited(p *purchase) *Limit {
	limit := &Limit{Reference: entrylimit.OnAsk, Counted: p.choice.ask}
	if a.rules.Limit.Reference == entrylimit.OnIndex {
		if bid, known := a.bidByIndex(p.choice.series, recorded.Boundary(p.chosenAt)); known {
			limit.Reference, limit.Counted = entrylimit.OnIndex, pynum.Round(bid+p.choice.ask-p.choice.bid, p.choice.series.Decimals())
		}
	}
	limit.Price = a.rules.Limit.Price(limit.Counted, p.choice.series.TickBelow)
	return limit
}

// await is an order at Saxo with its limit. It is filled as it arrives when a market order would have paid no more, else at
// the first quote of the turbo that is no more while it waits, a cancellation taking the time of an order: never on a quote
// that stood still, nor in a hole. What it draws of WATA's own orders, it draws once.
func (a *Account) await(p *purchase, next *Event) *failure {
	limit, rule := p.limit, a.rules.Limit
	limit.ArrivedAt, limit.Offered, limit.Least = p.filledAt, p.price, p.price
	if a.filled(p, p.price, OnArrival) {
		return nil
	}
	until, ended, why := a.waitsUntil(p.filledAt, next)
	p.left = until
	if rule.Wait.Float() > 0 {
		p.left += a.fills.OrderTime()
	}
	series, over := p.choice.series, p.price-p.priced
	first := series.From(recorded.Boundary(p.filledAt))
	for i := first; i < len(series.Bars) && float64(series.Bars[i].At+recorded.Step) <= p.left; i++ {
		bar := &series.Bars[i]
		if math.IsNaN(bar.AskClose) || !series.ChangedInside(i) && (i == first || !series.Changed(i)) {
			continue
		}
		offered := pynum.Round(bar.AskClose+over, 6)
		limit.Least = min(limit.Least, offered)
		p.filledAt = float64(bar.At + recorded.Step)
		if a.filled(p, offered, Later) {
			p.quote, p.notes, p.flags = recorded.Quote{Bid: bar.Close, Ask: bar.AskClose}, nil, nil
			return nil
		}
	}
	limit.Ended, limit.OverAt = ended, p.left
	return &failure{fate: Failed, rule: entrylimit.NotReached, refusals: p.refusals,
		reason: entrylimit.Unreached(limit.Price, limit.Offered, limit.Least, until-limit.ArrivedAt, why)}
}

// filled fills an order with a limit of a turbo offered at a price, and says whether it did.
func (a *Account) filled(p *purchase, offered float64, how string) bool {
	price, filled := a.rules.Limit.Pays(offered, p.limit.Price)
	if !filled {
		return false
	}
	p.price, p.cost = price, float64(float64(p.units)*price)
	p.fee = a.commission(p.cost)
	p.limit.Filled, p.limit.OverAt = how, p.filledAt
	return true
}

// waitsUntil is when an order that arrived at a moment is cancelled, what ends its wait, and the words of what does so before
// its time. Nothing is held while it waits: of the trader's checks, those of the clock alone may come to refuse it.
func (a *Account) waitsUntil(arrived float64, next *Event) (until float64, ended, why string) {
	until, ended = arrived+a.rules.Limit.Wait.Float(), entrylimit.RanOut
	if next != nil && next.ArrivedAt < until {
		until, ended, why = max(arrived, next.ArrivedAt), entrylimit.Signal, "a newer "+next.Action+" came"
	}
	if over := float64(a.day.End); over < until {
		until, ended, why = max(arrived, over), entrylimit.Day, "the day was over"
	}
	for at := recorded.Boundary(arrived); float64(at) < until; at += recorded.Step {
		if refused := a.rules.Entry.Market(float64(at)); refused != nil {
			return float64(at), entrylimit.Hours, "no entry is taken from " + a.clock(float64(at))
		}
		if refused := a.rules.Entry.Release(float64(at)); refused != nil {
			return float64(at), entrylimit.Release, "no entry is taken from " + a.clock(float64(at)) + ", a US release being near"
		}
	}
	return until, ended, why
}
