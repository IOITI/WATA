// Package standby is what leads the console of a server that waits to the one of the server that leads: whatever a browser asks
// here is asked there, and the operator signs in once, wherever they come in. While no server that leads can be reached, the
// console of this server answers by itself, with little: what is wrong, and how to have this one lead.
package standby

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/web"
)

const (
	askedEvery = 3 * time.Second
	askWithin  = 6 * time.Second
	kept       = 4 * time.Second // less than the console keeps a connection that says nothing
	// lostAfter is how many looks in a row fail before this server's own pages take the place of the leader's. Those know nobody
	// who signed in there: for one request that was cut, everybody would be signed out.
	lostAfter = 3
)

// Console is what answers here.
type Console struct {
	Socket  string                       // whatever is said to it is said to the console of the server that leads
	Own     http.Handler                 // what answers while there is none
	Address func(r *http.Request) string // where a request comes from
	Log     *slog.Logger

	there  atomic.Bool
	silent atomic.Bool // a request had no answer since the last look that had one
	every  time.Duration
	leads  *httputil.ReverseProxy
	client *http.Client
}

// New makes one.
func New(socket string, own http.Handler, address func(r *http.Request) string, log *slog.Logger) *Console {
	c := &Console{Socket: socket, Own: own, Address: address, Log: log, every: askedEvery}
	way := &http.Transport{IdleConnTimeout: kept, DisableCompression: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}}
	c.client = &http.Client{Transport: way, Timeout: askWithin}
	c.leads = &httputil.ReverseProxy{
		Transport: way, FlushInterval: -1, ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelDebug),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "leader"
			r.Out.Host = r.In.Host // which the leader's console holds the page's origin to
			// The one address that the leader's console believes, whatever the browser said of others.
			r.Out.Header.Set("X-Forwarded-For", c.Address(r.In))
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil && c.silent.CompareAndSwap(false, true) {
				log.Warn("The console of the server that leads did not answer: " + err.Error())
			}
			web.Refuse(http.StatusBadGateway, "The server that leads did not answer. Try again in a moment.").ServeHTTP(w, r)
		},
	}
	return c
}

func (c *Console) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if c.there.Load() {
		c.leads.ServeHTTP(w, r)
		return
	}
	c.Own.ServeHTTP(w, r)
}

// Keep looks for the console of the server that leads, until ctx ends. It alone says whose pages are shown.
func (c *Console) Keep(ctx context.Context) {
	failed := lostAfter // none was found yet
	for {
		is := c.asks(ctx)
		if failed++; is {
			failed = 0
			c.silent.Store(false)
		}
		if (is || failed >= lostAfter) && c.there.Swap(is) != is && ctx.Err() == nil {
			c.Log.Info(map[bool]string{true: "The pages are those of the server that leads.", false: "No server that leads answers: this one shows the cluster alone."}[is])
		}
		if pause.For(ctx, c.every) != nil {
			return
		}
	}
}

func (c *Console) asks(ctx context.Context) bool {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://leader/api/healthz", nil)
	if err != nil {
		return false
	}
	answer, err := c.client.Do(r)
	if err != nil {
		return false
	}
	defer answer.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(answer.Body, 1<<16))
	return answer.StatusCode == http.StatusOK
}

// Led is the leader's side: what came from another server is known by the address that this one saw, and by nothing else that
// the browser may have said. Only the agent reaches the socket that this answers at.
func Led(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from := r.Header.Get("X-Forwarded-For")
		if from = strings.TrimSpace(from[strings.LastIndex(from, ",")+1:]); from == "" {
			from = "unknown"
		}
		r.RemoteAddr = net.JoinHostPort(from, "0")
		r.Header.Del("X-Forwarded-For")
		handler.ServeHTTP(w, r)
	})
}
