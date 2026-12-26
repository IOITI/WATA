package saxo

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// patience is how long Saxo has to take a connection, and how long nothing may come on one that owes an answer.
	patience = 30 * time.Second
	// keptFor is how long a connection is kept without a request.
	keptFor = time.Minute
)

// wire carries requests to Saxo: on one connection for them all where Saxo speaks HTTP/2, as its gateway does.
//
// A request is the one httpx made, the client WATA's Python had, to its headers; and what goes wrong has the name and the
// words httpx gave it (lost.go), which the journal of the orders and the messages have always said.
//
// It keeps its connections itself, where the package ask has the library do it. The library's own pool sends a request again
// when it thinks this does no harm, after a connection was lost: here each leaves once, and whoever asked hears what became
// of it. And ask speaks HTTP/1.1 alone, one request at a time on a connection.
type wire struct {
	cookies  http.CookieJar // a gateway may give some, and wants them back
	patience time.Duration
	older    bool // it speaks HTTP/1.1 alone
	drops    bool // what a program leaves behind on it is not sent once it has ended: said of the one that orders go by
	dial     func(ctx context.Context, network, address string) (net.Conn, error)
	trusted  *tls.Config // a test's; nil for the system's authorities

	making turn // held by the request that makes a connection, which the others that wait may then share
	mu     sync.Mutex
	open   []*line
}

func newWire() *wire {
	cookies, _ := cookiejar.New(nil) // it never fails
	return &wire{cookies: cookies, patience: patience, dial: (&net.Dialer{}).DialContext, making: make(turn, 1)}
}

// another is a wire to the same place, without a connection yet.
func (w *wire) another() *wire {
	other := newWire()
	other.dial, other.trusted = w.dial, w.trusted
	return other
}

// answer is what Saxo answered, whole.
type answer struct {
	version string // of HTTP
	status  int
	reason  string
	headers http.Header
	body    []byte
	token   string // the login's, which the request carried
}

// send sends a request once and gives its answer, or says what became of it (an ask.Unanswered). A request without a body
// is given a nil one. last is asked right before it leaves, once a connection takes it, and says why it may not: it is then a
// NotSent. nil lets it go.
func (w *wire) send(ctx context.Context, method, address string, headers http.Header, body []byte, last func() error) (*answer, error) {
	for {
		content := io.Reader(nil)
		if body != nil {
			content = bytes.NewReader(body)
		}
		request, err := http.NewRequestWithContext(ctx, method, address, content)
		if err != nil {
			return nil, err
		}
		request.Header = headers.Clone()
		for _, cookie := range w.cookies.Cookies(request.URL) {
			request.AddCookie(cookie)
		}
		l, err := w.line(ctx, request.URL)
		if err != nil {
			if stopped := ctx.Err(); stopped != nil {
				return nil, stopped // whoever asked no longer waits
			}
			return nil, unreached(err)
		}
		got, err := l.carry(request, last)
		if errors.Is(err, errNotTaken) {
			continue
		}
		if err != nil {
			return nil, err
		}
		w.cookies.SetCookies(request.URL, (&http.Response{Header: got.headers}).Cookies())
		if got.body, err = Decoded(got.headers, got.body); err != nil {
			return nil, err
		}
		return got, nil
	}
}

// line gives a connection with a place for one more request, kept for it.
func (w *wire) line(ctx context.Context, to *url.URL) (*line, error) {
	if l := w.free(); l != nil {
		return l, nil
	}
	if err := w.making.take(ctx); err != nil {
		return nil, err
	}
	defer w.making.give()
	if l := w.free(); l != nil {
		return l, nil
	}
	l, err := w.connect(ctx, to)
	if err != nil {
		return nil, err
	}
	_ = l.http.Reserve() // when it is lost already, the request will say so
	l.expect()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open = append(w.open, l)
	return l, nil
}

// free is a connection open already that takes one more request, nil when there is none.
func (w *wire) free() *line {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open = slices.DeleteFunc(w.open, func(l *line) bool { return l.http.Err() != nil || l.old() })
	for _, l := range w.open {
		if l.http.Reserve() == nil {
			l.expect()
			return l
		}
	}
	return nil
}

func (w *wire) connect(ctx context.Context, to *url.URL) (*line, error) {
	l := &line{patience: w.patience}
	maker := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, w.patience)
			defer cancel()
			connection, err := w.dial(ctx, network, address)
			if err != nil {
				return nil, err
			}
			if tcp, is := connection.(*net.TCPConn); is && w.drops {
				// The system would go on sending what a program that has ended left with it, for minutes, over a line that was cut:
				// an order could reach Saxo while another server trades.
				_ = tcp.SetLinger(0)
			}
			return ear{connection, l.heard}, nil
		},
		TLSClientConfig:     w.trusted.Clone(),
		TLSHandshakeTimeout: w.patience,
		ForceAttemptHTTP2:   !w.older,
		DisableCompression:  true, // Decoded does it, as httpx did
	}
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeDone: func(agreed tls.ConnectionState, _ error) { l.shared = agreed.NegotiatedProtocol == "h2" },
	})
	made, err := maker.NewClientConn(ctx, to.Scheme, net.JoinHostPort(to.Hostname(), to.Port()))
	l.http = made
	return l, err
}

// close closes the connections: a request under way on one fails.
func (w *wire) close() {
	w.mu.Lock()
	open := w.open
	w.open = nil
	w.mu.Unlock()
	for _, l := range open {
		_ = l.http.Close()
	}
}

// line is a connection to Saxo.
//
// It is given up when nothing came on it for the wire's patience while an answer was due, with every request under way on
// it: it may be dead, and the next one, an order maybe, would wait on it as long.
type line struct {
	http     *http.ClientConn
	shared   bool // it speaks HTTP/2, and carries several requests at once
	patience time.Duration
	sent     atomic.Int64 // requests

	mu     sync.Mutex
	due    int       // answers due
	since  time.Time // something last came, the first of them became due, or the last of them was had
	watch  *time.Timer
	silent bool // given up
}

// ear is a line's connection, which tells it when something comes.
type ear struct {
	net.Conn
	heard func()
}

func (e ear) Read(into []byte) (int, error) {
	n, err := e.Conn.Read(into)
	if n > 0 {
		e.heard()
	}
	return n, err
}

func (l *line) heard() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.since = time.Now()
}

// expect says that one more answer is due.
func (l *line) expect() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.due++; l.due == 1 {
		l.since = time.Now()
		l.watch = time.AfterFunc(l.patience, l.listen)
	}
}

// had says that one less is.
func (l *line) had() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.due--; l.due == 0 {
		l.watch.Stop()
		l.since = time.Now()
	}
}

// listen gives the line up when nothing came on it for its patience, and looks again later otherwise.
func (l *line) listen() {
	l.mu.Lock()
	left := l.patience - time.Since(l.since)
	if l.due > 0 && left > 0 {
		l.watch.Reset(left)
	}
	l.silent = l.due > 0 && left <= 0
	over := l.silent
	l.mu.Unlock()
	if over {
		_ = l.http.Close()
	}
}

func (l *line) givenUp() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.silent
}

// old closes the line when it has been without a request for long, and says so.
func (l *line) old() bool {
	l.mu.Lock()
	old := l.due == 0 && time.Since(l.since) > keptFor
	l.mu.Unlock()
	if old {
		_ = l.http.Close()
	}
	return old
}

// carry sends a request the line expects the answer of, and gives this answer as it came. It does not leave once whoever
// asked no longer waits, nor when last says why it may not.
func (l *line) carry(request *http.Request, last func() error) (*answer, error) {
	defer l.had()
	if stopped := request.Context().Err(); stopped != nil {
		l.http.Release()
		return nil, stopped
	}
	if last != nil {
		if why := last(); why != nil {
			l.http.Release()
			return nil, Unsent(why)
		}
	}
	first := l.sent.Add(1) == 1
	response, err := l.http.RoundTrip(request)
	if err != nil {
		return nil, l.lost(request.Context(), err, first)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, l.cut(request.Context(), err, response, len(body))
	}
	return &answer{version: versionOf(response), status: response.StatusCode, reason: reasonOf(response), headers: response.Header, body: body}, nil
}
