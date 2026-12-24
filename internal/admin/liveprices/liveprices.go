// Package liveprices hands the prices the Capital.com feed sends to RabbitMQ to the browsers watching an asset, as soon as
// they arrive.
//
// The console listens only while a chart does: the first subscriber has a queue of the console's own opened on RabbitMQ,
// and it is closed a minute after the last one left. Nothing is acknowledged or kept: these are the prices of now. Each
// subscriber has a bounded queue. A quote that does not fit is dropped: the next one carries the whole bar of its ten
// seconds anyway. A bar or a state that does not fit empties the queue for "resync", which tells the browser to read the
// bars again rather than show a chart with a hole in it.
package liveprices

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	subscriberQueue = 256
	// BrokerQueue is how many messages RabbitMQ holds of the console's queue, the oldest going first.
	BrokerQueue = 1000
	// Binding is the key of what the console listens to.
	Binding = "capital.#"
	// Retry is the wait after a try that failed.
	Retry = 5 * time.Second

	idleClose = 60 * time.Second
	tick      = time.Second

	quote, bar, state, resync, live = "quote", "bar", "state", "resync", "live"
)

// Source listens to the feed until ctx ends: take is given each message, reading is called each time the queue is read,
// failed each time it could not be.
type Source func(ctx context.Context, take func([]byte), reading func(), failed func(error))

// Prices are the live prices and who watches them.
type Prices struct {
	source Source
	log    *slog.Logger
	now    func() time.Time

	mu            sync.Mutex
	subscribers   map[string]map[chan *pyjson.Object]struct{}
	quotes        map[string]*pyjson.Object
	states        map[string]*pyjson.Object
	wanted        chan struct{} // told when someone subscribes
	idleSince     time.Time     // when the last one left, zero while someone watches
	connected     bool
	lastError     string
	idle, between time.Duration
}

// New are the prices of a source; with none, live prices are not available.
func New(source Source, log *slog.Logger) *Prices {
	return &Prices{
		source: source, log: log, now: time.Now, idle: idleClose, between: tick,
		subscribers: map[string]map[chan *pyjson.Object]struct{}{},
		quotes:      map[string]*pyjson.Object{}, states: map[string]*pyjson.Object{},
		wanted: make(chan struct{}, 1),
	}
}

// Available says whether there is anything to listen to.
func (p *Prices) Available() bool { return p != nil && p.source != nil }

// Subscribe gives the queue of what is said of an asset from now on.
func (p *Prices) Subscribe(ref string) chan *pyjson.Object {
	queue := make(chan *pyjson.Object, subscriberQueue)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.subscribers[ref] == nil {
		p.subscribers[ref] = map[chan *pyjson.Object]struct{}{}
	}
	p.subscribers[ref][queue] = struct{}{}
	p.idleSince = time.Time{}
	select {
	case p.wanted <- struct{}{}:
	default:
	}
	return queue
}

// Unsubscribe takes a queue away.
func (p *Prices) Unsubscribe(ref string, queue chan *pyjson.Object) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if listeners, is := p.subscribers[ref]; is {
		delete(listeners, queue)
		if len(listeners) == 0 {
			delete(p.subscribers, ref)
		}
	}
	if len(p.subscribers) == 0 {
		p.idleSince = p.now()
	}
}

// Snapshot is what a chart that opens needs at once: the last quote and state known of the asset, and whether it is live.
func (p *Prices) Snapshot(ref string) *pyjson.Object {
	p.mu.Lock()
	defer p.mu.Unlock()
	var detail any
	if !p.connected {
		detail = "Connecting to the live prices"
		if p.lastError != "" {
			detail = p.lastError
		}
	}
	return pyjson.Obj("live", p.connected, "detail", detail, "quote", p.quotes[ref], "state", p.states[ref])
}

// Dispatch hands one message of the feed to whoever watches its asset.
func (p *Prices) Dispatch(message *pyjson.Object) {
	kind, ref := message.Get("type"), message.Get("ref")
	name, is := ref.(string)
	if !is || (kind != quote && kind != bar && kind != state) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch kind {
	case quote:
		p.quotes[name] = message
	case state:
		p.states[name] = message
	}
	for queue := range p.subscribers[name] {
		put(queue, message)
	}
}

// put adds a message to a queue, which only the holder of the lock does.
func put(queue chan *pyjson.Object, message *pyjson.Object) {
	select {
	case queue <- message:
		return
	default:
	}
	if message.Get("type") == quote {
		return
	}
	// A bar would be missing from the chart: everything is read again instead.
	for empty := false; !empty; {
		select {
		case <-queue:
		default:
			empty = true
		}
	}
	queue <- pyjson.Obj("type", resync, "ref", message.Get("ref"))
}

// tell says to everyone whether the prices are live. The caller holds the lock.
func (p *Prices) tell(on bool, detail any) {
	for ref, queues := range p.subscribers {
		for queue := range queues {
			put(queue, pyjson.Obj("type", live, "ref", ref, "live", on, "detail", detail))
		}
	}
}

// Run listens while someone watches, until ctx ends. A failure is said to the charts and tried again.
func (p *Prices) Run(ctx context.Context) {
	if p.source == nil {
		return
	}
	for {
		p.mu.Lock()
		watched := len(p.subscribers) > 0
		p.mu.Unlock()
		if !watched {
			select {
			case <-ctx.Done():
				return
			case <-p.wanted:
				continue
			}
		}
		if p.listen(ctx); ctx.Err() != nil {
			return
		}
	}
}

// listen reads the source until nobody has watched for a while.
func (p *Prices) listen(ctx context.Context) {
	listening, stop := context.WithCancel(ctx)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		fault.Guard(p.log, "Live prices: the reading failed", func() { p.source(listening, p.take, p.reading, p.failed) })
	}()
	every := time.NewTicker(p.between)
	defer every.Stop()
	for done := false; !done; {
		select {
		case <-ctx.Done():
			done = true
		case <-every.C:
			p.mu.Lock()
			// Before the queue was ever read, a chart that left is enough not to try again.
			done = !p.idleSince.IsZero() && (p.now().Sub(p.idleSince) >= p.idle || !p.connected && p.lastError != "")
			p.mu.Unlock()
		}
	}
	stop()
	<-ended
	p.mu.Lock()
	defer p.mu.Unlock()
	p.connected = false
	clear(p.quotes)
	clear(p.states)
}

func (p *Prices) take(body []byte) {
	read, err := pyjson.Unmarshal(body)
	if message, is := read.(*pyjson.Object); err == nil && is {
		p.Dispatch(message)
	}
}

func (p *Prices) reading() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.connected {
		return
	}
	p.log.Info("Live prices: listening to RabbitMQ.")
	p.connected, p.lastError = true, ""
	p.tell(true, nil)
}

// failed says that RabbitMQ could not be reached. A connection lost once it was made is made again without a word.
func (p *Prices) failed(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.connected {
		return
	}
	p.lastError = "Live prices unavailable (AMQPConnectionError)"
	p.log.Warn("Live prices: RabbitMQ could not be reached: " + err.Error())
	p.tell(false, p.lastError)
}
