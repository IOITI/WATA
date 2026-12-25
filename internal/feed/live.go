package feed

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
)

const (
	// mostWaiting is how many live prices wait for RabbitMQ, and longestWait how long one may: it is dropped then, rather
	// than sent late.
	mostWaiting = 2000
	longestWait = 3 * time.Second
	// leftAlone is how long RabbitMQ is, once it failed.
	leftAlone = 5 * time.Second
	// lasts is how long RabbitMQ keeps a price that it could not hand over yet, and how long it has to take one.
	lasts = 10 * time.Second
)

// forming is the bar of an instrument's ten seconds in progress, so that the live chart moves before it is closed. It
// follows the rules of bars.Builder, whose own bar is the one recorded: a test holds the two to the same.
type forming struct {
	bar      bars.Bar[string]
	moved    bool // in the ten seconds of bar, which is made then
	standing bars.Quote
	quoted   bool // something is standing
}

// take adds a quote received in the ten seconds that begin at start, and gives their bar.
func (f *forming) take(start int64, quote bars.Quote) bars.Bar[string] {
	f.at(start)
	switch {
	case f.quoted && f.standing.Equal(quote):
		if !f.moved { // it stood through them so far
			return bars.OpenOn("", start, f.standing)
		}
		return f.bar
	case f.moved:
		f.bar.Take(quote)
	case f.quoted:
		f.bar = bars.OpenOn("", start, f.standing)
		f.bar.Take(quote)
	default:
		// The first one: the bar opens on it, and it is one update.
		f.bar = bars.OpenOn("", start, quote)
		f.bar.Updates = 1
	}
	f.moved, f.standing, f.quoted = true, quote, true
	return f.bar
}

// stop takes that the instrument is no longer quoted. The bar of these ten seconds keeps what it had.
func (f *forming) stop(start int64) {
	f.at(start)
	if f.quoted && !f.moved {
		f.bar, f.moved = bars.OpenOn("", start, f.standing), true
	}
	f.quoted = false
}

func (f *forming) at(start int64) { f.moved = f.moved && f.bar.Start == start }

// exchange is where the live prices go: RabbitMQ's (rabbit.Broadcaster), or a test's.
type exchange interface {
	Send(ctx context.Context, key string, message []byte, lasts time.Duration) error
}

// publisher sends the live chart each quote as it arrives, with the bar it is part of, and each bar once it is closed.
// They are for whoever is looking now. Handing it one never waits: what RabbitMQ does not take in time is dropped, and
// counted.
type publisher struct {
	exchange exchange
	log      *slog.Logger
	waiting  chan price

	mu    sync.Mutex
	again time.Time // when RabbitMQ is tried again; zero while it takes what it is sent
	done  published
}

type price struct {
	key     string
	message []byte
	since   time.Time
}

// published is what became of the live prices.
type published struct {
	sent, dropped int
	failing       bool
	lastError     string // "" when none ever did
}

func newPublisher(to exchange, log *slog.Logger) *publisher {
	return &publisher{exchange: to, log: logging.Named(log, "src.capital_feed.live"), waiting: make(chan price, mostWaiting)}
}

// quote sends one, received at a moment: rx is that in milliseconds, and t is when Capital.com says it quoted.
func (p *publisher) quote(q capital.Quote, rx int64, bar bars.Bar[string]) {
	var t any
	if !q.Quoted.IsZero() {
		t = q.Quoted.UnixMilli()
	}
	p.put(q.Epic, "quote", "t", t, "rx", rx, "bid", q.Bid, "ask", q.Ask, "bar", row(bar))
}

// bar sends one that is closed.
func (p *publisher) bar(epic string, bar bars.Bar[string]) { p.put(epic, "bar", "bar", row(bar)) }

// state sends that a market opened, or closed.
func (p *publisher) state(epic, status string) {
	is := "closed"
	if status == capital.Tradeable {
		is = "open"
	}
	p.put(epic, "state", "market", is, "status", status)
}

// row is a bar in the columns that the console's charts read.
func row(b bars.Bar[string]) []any {
	return []any{b.Start, b.Bid.Open, b.Bid.High, b.Bid.Low, b.Bid.Close, b.Ask.Open, b.Ask.High, b.Ask.Low, b.Ask.Close, b.Updates}
}

func (p *publisher) put(epic, kind string, what ...any) {
	now := time.Now()
	if p.pausing(now) {
		p.drop()
		return
	}
	message := pyjson.MustMarshal(pyjson.Obj(append([]any{"type", kind, "ref", "capital/" + epic}, what...)...), pyjson.Style{Compact: true})
	select {
	case p.waiting <- price{"capital." + epic + "." + kind, message, now}:
	default:
		p.drop()
	}
}

func (p *publisher) pausing(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.again)
}

func (p *publisher) drop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done.dropped++
}

func (p *publisher) figures() published {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done
}

// run sends what waits, one after the other, until ctx ends.
func (p *publisher) run(ctx context.Context) {
	for ctx.Err() == nil { // asked by itself: of a select whose cases are all ready, one is taken at random
		select {
		case <-ctx.Done():
			return
		case one := <-p.waiting:
			if now := time.Now(); now.Sub(one.since) > longestWait || p.pausing(now) {
				p.drop()
				continue
			}
			sending, sent := context.WithTimeout(ctx, lasts)
			err := fault.Try(func() error { return p.exchange.Send(sending, one.key, one.message, lasts) })
			sent()
			if ctx.Err() == nil {
				p.settle(err)
			}
		}
	}
}

// settle takes what became of the price sent last.
func (p *publisher) settle(err error) {
	p.mu.Lock()
	before := p.done.failing
	if p.done.failing = err != nil; err == nil {
		p.done.sent++
		p.again = time.Time{}
	} else {
		p.done.dropped++
		p.done.lastError = withKind(rabbit.Kind(err), words(err))
		p.again = time.Now().Add(leftAlone)
	}
	now := p.done
	p.mu.Unlock()
	switch {
	case now.failing && !before:
		p.log.Warn(fmt.Sprintf("Live prices cannot be sent to RabbitMQ (%s): the chart is not live meanwhile.", now.lastError))
	case before && !now.failing:
		p.log.Info("Live prices are sent to RabbitMQ again.")
	}
}
