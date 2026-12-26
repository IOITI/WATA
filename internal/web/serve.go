package web

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	usualIdle = 5 * time.Second
	// A caller has this long to say what it asks, once connected.
	headerWithin = 30 * time.Second
	// What was cut off at the end has this long to leave what it was using.
	leaveWithin = 2 * time.Second
)

// Serving is how the requests are answered.
type Serving struct {
	Address string // where they come: "0.0.0.0:8082"
	// Idle is how long a connection is kept without a request: 5 s unless said.
	Idle time.Duration
	// Grace is how long those in hand have once the service is told to stop, before they are cut off. Without it they have
	// all the time they take.
	Grace time.Duration
	// Seen gets a line for each one answered, as Docker shows them; nil for none. Clean takes the secrets out of it.
	Seen  io.Writer
	Clean func(string) string
	Log   *slog.Logger
}

// Serve answers requests until ctx ends, and then those in hand. It returns once none is left.
func Serve(ctx context.Context, handler http.Handler, how Serving) error {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", how.Address)
	if err != nil {
		return err
	}
	return serve(ctx, listener, handler, how)
}

// ServeOn is Serve where something listens already.
func ServeOn(ctx context.Context, listener net.Listener, handler http.Handler, how Serving) error {
	return serve(ctx, listener, handler, how)
}

func serve(ctx context.Context, listener net.Listener, handler http.Handler, how Serving) error {
	asked, cutOff := context.WithCancel(context.WithoutCancel(ctx))
	defer cutOff()
	served := context.WithValue(asked, servedKey{}, asked)
	var inHand sync.WaitGroup
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			inHand.Add(1)
			defer inHand.Done()
			if how.Seen != nil {
				w = &noted{ResponseWriter: w, r: r, how: &how}
			}
			handler.ServeHTTP(w, r)
		}),
		BaseContext:       func(net.Listener) context.Context { return served },
		IdleTimeout:       cmp.Or(how.Idle, usualIdle),
		ReadHeaderTimeout: headerWithin,
		ErrorLog:          slog.NewLogLogger(how.Log.Handler(), slog.LevelDebug), // a caller's faults
	}
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(listener) }()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
	}
	finishing, done := asked, func() {}
	if how.Grace > 0 {
		finishing, done = context.WithTimeout(asked, how.Grace)
	}
	defer done()
	if server.Shutdown(finishing) == nil {
		return nil
	}
	cutOff()
	_ = server.Close()
	left := make(chan struct{})
	go func() { inHand.Wait(); close(left) }()
	select {
	case <-left:
	case <-time.After(leaveWithin):
		how.Log.Warn("Requests were still being answered as the service stopped")
	}
	return nil
}

type servedKey struct{} // of the context that ends when the requests in hand are cut off

// whole is the context that a request is answered with. It goes on though who asked has left, as Python's answers do: a phone
// that loses its connection leaves nothing half done (a close asked for, a setting saved and not yet written down). It ends
// once the answer is given, or when the requests in hand are cut off.
func whole(ctx context.Context) (context.Context, context.CancelFunc) {
	answering, end := context.WithCancel(context.WithoutCancel(ctx))
	served, is := ctx.Value(servedKey{}).(context.Context)
	if !is {
		return answering, end
	}
	stop := context.AfterFunc(served, end)
	return answering, func() { stop(); end() }
}

// noted says a request on a line as its answer begins.
type noted struct {
	http.ResponseWriter

	r    *http.Request
	how  *Serving
	said bool
}

func (n *noted) Unwrap() http.ResponseWriter { return n.ResponseWriter }

func (n *noted) WriteHeader(status int) {
	if !n.said {
		n.said = true
		address := (&url.URL{Path: n.r.URL.Path, RawQuery: n.r.URL.RawQuery}).String()
		if n.how.Clean != nil {
			address = n.how.Clean(address)
		}
		_, _ = fmt.Fprintf(n.how.Seen, "INFO:     %s - \"%s %s %s\" %d %s\n", n.r.RemoteAddr, n.r.Method, address, n.r.Proto, status, http.StatusText(status))
	}
	n.ResponseWriter.WriteHeader(status)
}

func (n *noted) Write(content []byte) (int, error) {
	if !n.said {
		n.WriteHeader(http.StatusOK)
	}
	return n.ResponseWriter.Write(content)
}
