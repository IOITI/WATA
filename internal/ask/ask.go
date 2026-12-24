// Package ask is how WATA asks another server over HTTP, and the words for an answer that does not come: those of the
// Python's client, httpx, which log lines, journals and the console have always shown.
package ask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// Client asks servers, over connections it keeps for a while.
type Client struct {
	within time.Duration
	http   *http.Client
}

// Option is something a client does besides.
type Option func(*Client)

// Cookies gives each server back the cookies it gave, for as long as the client lives.
func Cookies(c *Client) {
	c.http.Jar, _ = cookiejar.New(nil) // it never fails
}

// Over asks over something else than the network.
func Over(transport http.RoundTripper) Option {
	return func(c *Client) { c.http.Transport = transport }
}

// New is a client that waits within for a connection, for its handshake, for the beginning of an answer, and for each part
// of it after. It keeps a connection for as long as said without a request, and never follows a redirection.
func New(within, keep time.Duration, options ...Option) *Client {
	c := by(&http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{}).DialContext,
		IdleConnTimeout:     keep,
		MaxIdleConnsPerHost: 20,
	}, within)
	for _, option := range options {
		option(c)
	}
	return c
}

// Through is a client of the one server that listens at a socket of this machine, whatever host its requests name. It makes
// a connection for each: Go asks a GET again by itself when the server closes a connection that was kept instead of
// answering, and nobody is told.
func Through(socket string, within time.Duration) *Client {
	return by(&http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true,
	}, within)
}

func by(way *http.Transport, within time.Duration) *Client {
	way.Protocols = new(http.Protocols)
	way.Protocols.SetHTTP1(true)
	return &Client{within: within, http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: way,
	}}
}

// Close closes the connections that are kept.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// Request is what is asked.
type Request struct {
	Method   string
	URL      string
	Query    url.Values
	Headers  map[string]string // sent under the names they have here, their capitals kept
	JSON     any               // the body, written as JSON; nil for none
	Body     []byte            // or as it is
	User     string            // for a server that asks who, with their password
	Password string
	Within   time.Duration // instead of the client's own
}

// Answer is what a server answered, whole.
type Answer struct {
	Status  int
	Headers http.Header
	Body    []byte

	reason, address string
}

func (r *Request) made(ctx context.Context) (*http.Request, error) {
	body, kind := r.Body, ""
	if r.JSON != nil {
		written, err := pyjson.Marshal(r.JSON, pyjson.Style{})
		if err != nil {
			return nil, err
		}
		body, kind = written, "application/json"
	}
	request, err := http.NewRequestWithContext(ctx, r.Method, r.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if len(r.Query) > 0 {
		request.URL.RawQuery = strings.ReplaceAll(r.Query.Encode(), "+", "%20")
	}
	if kind != "" {
		request.Header.Set("Content-Type", kind)
	}
	for name, value := range r.Headers {
		request.Header[name] = []string{value}
	}
	if r.User != "" {
		request.SetBasicAuth(r.User, r.Password)
	}
	return request, nil
}

// Do asks. Its error is an *Unanswered, or ctx's own once ctx has ended.
func (c *Client) Do(ctx context.Context, r Request) (*Answer, error) {
	within := c.within
	if r.Within > 0 {
		within = r.Within
	}
	var connected atomic.Bool
	asking, end := context.WithCancelCause(ctx)
	defer end(nil)
	silent := time.AfterFunc(within, func() { end(errSilent) })
	defer silent.Stop()
	request, err := r.made(httptrace.WithClientTrace(asking, &httptrace.ClientTrace{
		// Asked again when the server had closed the connection that was kept.
		GetConn:           func(string) { connected.Store(false) },
		TLSHandshakeStart: func() { silent.Reset(within) },
		GotConn: func(httptrace.GotConnInfo) {
			connected.Store(true)
			silent.Reset(within)
		},
	}))
	if err != nil {
		return nil, err
	}
	failed := func(err error, cut *cutShort) error {
		if ended := ctx.Err(); ended != nil {
			return ended
		}
		if context.Cause(asking) == errSilent { //nolint:errorlint // the very one
			err = errSilent
		}
		return unanswered(err, connected.Load(), cut)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, failed(err, nil)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(watched{response.Body, silent, within})
	if err != nil {
		return nil, failed(err, &cutShort{received: len(body), expected: response.ContentLength})
	}
	_, reason, _ := strings.Cut(response.Status, " ")
	return &Answer{Status: response.StatusCode, Headers: response.Header, Body: body, reason: reason, address: shown(*request.URL)}, nil
}

// shown is an address as httpx writes it: its port left out where it is the usual one, http://web_server1:80 being
// http://web_server1.
func shown(address url.URL) string {
	switch address.Scheme + ":" + address.Port() {
	case "http:80", "https:443":
		address.Host = strings.TrimSuffix(address.Host, ":"+address.Port())
	}
	return address.String()
}

// watched is the body of an answer, whose silence is counted from its last bytes.
type watched struct {
	body   io.Reader
	silent *time.Timer
	within time.Duration
}

func (w watched) Read(p []byte) (int, error) {
	w.silent.Reset(w.within)
	return w.body.Read(p)
}

// Read gives the value of an answer's JSON.
func (a *Answer) Read() (any, error) { return pyjson.Unmarshal(a.Body) }

// Object gives the object of an answer's JSON.
func (a *Answer) Object() (*pyjson.Object, error) {
	value, err := a.Read()
	if err != nil {
		return nil, err
	}
	object, is := value.(*pyjson.Object)
	if !is {
		return nil, fmt.Errorf("the answer of %s is no object", a.address)
	}
	return object, nil
}

// Refused is an answer that is no success, as an error.
type Refused struct {
	Status int
	words  string
}

func (e *Refused) Error() string { return e.words }

// Kind is its name in Python, which WATA's messages say before its words.
func (e *Refused) Kind() string { return "HTTPStatusError" }

// Refused gives an error for an answer whose status says anything but a success.
func (a *Answer) Refused() error {
	what := ""
	switch a.Status / 100 {
	case 1:
		what = "Informational response"
	case 2:
		return nil
	case 3:
		what = "Redirect response"
	case 4:
		what = "Client error"
	case 5:
		what = "Server error"
	default:
		what = "Invalid status code"
	}
	words := fmt.Sprintf("%s '%d %s' for url '%s'\n", what, a.Status, a.reason, a.address)
	if to := a.Headers.Get("Location"); a.Status/100 == 3 && to != "" {
		words += fmt.Sprintf("Redirect location: '%s'\n", to)
	}
	return &Refused{a.Status, words + fmt.Sprintf("For more information check: https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/%d", a.Status)}
}

// StatusOf is the status of an answer that Refused gave an error for, 0 for any other error.
func StatusOf(err error) int {
	if refused := (*Refused)(nil); errors.As(err, &refused) {
		return refused.Status
	}
	return 0
}
