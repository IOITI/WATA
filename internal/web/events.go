package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

const (
	// A stream looks this often whether it may go on.
	lookEvery = time.Second
	// keepAlive is how long a stream says nothing before it says that it is still there.
	keepAlive = 15 * time.Second
)

// Event is one of a stream: what it is, and what it says, sent as JSON.
type Event struct {
	Kind string
	Data any
}

// Events is an answer that goes on: what happens is sent as it does (server-sent events), until the browser leaves, the
// sender is done, or the browser may no longer be told.
type Events[T any] struct {
	Retry time.Duration // what the browser waits before it asks again
	First Event         // sent at once, so that the browser knows the stream is open
	Next  <-chan T      // ends the stream when it is closed
	Said  func(T) Event
	May   func() bool // whether the browser may still be told, asked each second; nil for always
	Done  func()      // once the stream has ended
}

func (e *Events[T]) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if e.Done != nil {
		defer e.Done()
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no") // not to be held back by a proxy on the way
	send := http.NewResponseController(w)
	_, _ = fmt.Fprintf(w, "retry: %d\n\n", e.Retry.Milliseconds())
	if e.First.Kind != "" {
		e.First.write(w)
	}
	if send.Flush() != nil {
		return
	}
	e.follow(r.Context(), w, send)
}

func (e *Events[T]) follow(ctx context.Context, w http.ResponseWriter, send *http.ResponseController) {
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	quiet := time.Now()
	for e.May == nil || e.May() {
		select {
		case <-ctx.Done():
			return
		case happened, more := <-e.Next:
			if !more {
				return
			}
			e.Said(happened).write(w)
		case <-look.C:
			if time.Since(quiet) < keepAlive {
				continue
			}
			_, _ = w.Write([]byte(": keep-alive\n\n"))
		}
		quiet = time.Now()
		if send.Flush() != nil {
			return
		}
	}
}

// write leaves out one that cannot be said: the browser reads what it shows again on a timer anyway.
func (e Event) write(w http.ResponseWriter) {
	if data, err := pyjson.Marshal(e.Data, answered); err == nil {
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Kind, data)
	}
}
