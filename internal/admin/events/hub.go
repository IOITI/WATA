// Package events is what happens on WATA as the open pages of the admin are told of it: a position opened or closed, a
// sale refused, a service that goes down, a backtest that ends.
package events

import (
	"context"
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
)

// waiting is how many events a page may be behind. One that has stopped reading loses those after: it asks again for what
// it shows on a timer anyway.
const waiting = 100

// Event is one thing that happened.
type Event struct {
	Kind string
	Data *pyjson.Object
}

// Object is the event as a page reads it.
func (e Event) Object() *pyjson.Object {
	whole := pyjson.Obj("type", e.Kind)
	for key, value := range e.Data.All() {
		whole.Set(key, value)
	}
	return whole
}

// Hub hands each event to whoever listens.
type Hub struct {
	mu        sync.Mutex
	listeners map[chan Event]struct{}
	someone   chan struct{} // closed while there is a listener
}

// NewHub is one nobody listens to yet.
func NewHub() *Hub {
	return &Hub{listeners: map[chan Event]struct{}{}, someone: make(chan struct{})}
}

// Listen gives what happens from now on, until leave is called.
func (h *Hub) Listen() (happening <-chan Event, leave func()) {
	listener := make(chan Event, waiting)
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.listeners) == 0 {
		close(h.someone)
	}
	h.listeners[listener] = struct{}{}
	return listener, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, is := h.listeners[listener]; !is {
			return
		}
		delete(h.listeners, listener)
		if len(h.listeners) == 0 {
			h.someone = make(chan struct{})
		}
	}
}

// Publish tells an event to whoever listens now. It waits for nobody.
func (h *Hub) Publish(kind string, data *pyjson.Object) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for listener := range h.listeners {
		select {
		case listener <- Event{kind, data}:
		default:
		}
	}
}

// Listened says whether anyone listens.
func (h *Hub) Listened() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.listeners) > 0
}

// AwaitListener returns once someone listens, or with ctx's error.
func (h *Hub) AwaitListener(ctx context.Context) error {
	h.mu.Lock()
	someone := h.someone
	h.mu.Unlock()
	select {
	case <-someone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
