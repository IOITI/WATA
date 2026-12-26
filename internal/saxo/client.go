package saxo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// tokenCheckedEvery is how long the login's token is used without asking for it again.
const tokenCheckedEvery = 5 * time.Second

// Tokens gives the access token of WATA's login to Saxo, renewed when it has lapsed (package login).
type Tokens interface {
	Token(ctx context.Context) (string, error)
}

// distrusting is a login that may be told that Saxo refused a token of its own before its hour: it then gives another, when it
// can.
type distrusting interface{ Distrust(token string) }

// Options are what a Client is made of.
type Options struct {
	Environment Environment
	Tokens      Tokens
	Log         *slog.Logger
	// Allowed refuses a request before it leaves, by its method and its path, for a program that must never order: its error
	// is given back as it is. nil lets every request go.
	Allowed func(method, path string) error
	// Leads says why an order may not leave now, where WATA has several servers: another one may be trading (lease.Lead). It is
	// asked at the last moment, once all that an order waits for is over, each time it is sent. nil lets every order go.
	Leads func() error
}

// NotSent is an order that never left, for the reason under it: Saxo knows nothing of it.
type NotSent struct{ cause error }

// Unsent is the error of an order that is not sent for a reason.
func Unsent(cause error) *NotSent { return &NotSent{cause} }

// Kind is KindNotSent.
func (n *NotSent) Kind() string  { return KindNotSent }
func (n *NotSent) Unwrap() error { return n.cause }
func (n *NotSent) made() string  { return n.Error() }
func (n *NotSent) Error() string { return "The order was not sent. " + n.cause.Error() }

// Client asks Saxo's OpenAPI for a service. It may be used by several goroutines.
//
// A request that Saxo refuses for a limit (429) waits for its reset and is sent once more, the same one: an order keeps its
// id. So is one refused for the login's token (401), once the login gave another. Nothing else is ever sent again.
type Client struct {
	environment Environment
	tokens      Tokens
	allowed     func(method, path string) error
	leads       func() error
	wire        *wire
	limiter     limiter
	pacer       pacer
	// The two loggers WATA's Python had: one says what leaves and what comes back, the other what the services made of it.
	sent, log *slog.Logger

	checking  turn // held by the one that asks for the token
	mu        sync.Mutex
	started   bool
	current   string // the token last asked for
	used      string // the token of the requests: the stream may have put a newer one there
	checkedAt time.Time
}

// NewClient makes one. It asks for a token at its first request.
func NewClient(o Options) *Client {
	c := &Client{
		environment: o.Environment, tokens: o.Tokens, allowed: o.Allowed, leads: o.Leads, wire: newWire(),
		checking: make(turn, 1),
		sent:     logging.Named(o.Log, "src.saxo_openapi.async_client"), log: logging.Named(o.Log, "src.trade.async_services"),
	}
	c.limiter = limiter{turn: make(turn, 1), log: c.sent, left: requestsAMinute}
	c.wire.drops = o.Leads != nil
	return c
}

// Close closes the connections that carry no request.
func (c *Client) Close() { c.wire.close() }

// Ready makes sure the client has a token Saxo takes, as far as the login knows. Each request does it; a service does it
// at its start to know at once. Its error is the login's.
func (c *Client) Ready(ctx context.Context) error {
	if c.checkedLately() {
		return nil
	}
	if err := c.checking.take(ctx); err != nil {
		return err
	}
	defer c.checking.give()
	if c.checkedLately() {
		return nil
	}
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !c.started:
		c.log.InfoContext(ctx, fmt.Sprintf("AsyncSaxoApiClient: initializing AsyncAPI for env '%s'", c.environment.Name))
		c.started, c.used = true, token
	case token != c.current:
		c.log.InfoContext(ctx, "AsyncSaxoApiClient: access token refreshed")
		c.used = token
	}
	c.current, c.checkedAt = token, time.Now()
	return nil
}

func (c *Client) checkedLately() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.started && time.Since(c.checkedAt) < tokenCheckedEvery
}

// Token is the login's token now, which the next requests carry too. renewed says that they carried another: how the stream,
// which is authorised with the token as well, finds out that it changed.
func (c *Client) Token(ctx context.Context) (token string, renewed bool, err error) {
	if token, err = c.tokens.Token(ctx); err != nil {
		return "", false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	renewed = c.started && token != c.used
	if renewed {
		c.used = token
	}
	return token, renewed, nil
}

// Environment is the one it asks.
func (c *Client) Environment() Environment { return c.environment }

// request is something asked of Saxo.
type request struct {
	name   string // the class of the Python library it was an object of, which the log says
	method string
	path   string
	query  *pyjson.Object // in the order it is written
	body   *pyjson.Object
	id     string // an order's own x-request-id
	silent bool   // nothing is read of its answer
}

// guard asks whether a request may leave.
func (c *Client) guard(r request) error {
	if c.allowed == nil {
		return nil
	}
	return c.allowed(r.method, r.path)
}

// one asks for one object, nil when Saxo's answer holds none.
func (c *Client) one(ctx context.Context, r request) (*pyjson.Object, error) {
	answered, err := c.ask(ctx, r)
	if err != nil {
		return nil, err
	}
	return object(answered)
}

// list asks for the objects under an answer's Data.
func (c *Client) list(ctx context.Context, r request) ([]*pyjson.Object, error) {
	answer, err := c.one(ctx, r)
	if err != nil {
		return nil, err
	}
	return rows(answer)
}

// ask sends a request and gives its answer read, nil when it is empty. Its error is the login's, or this package's.
func (c *Client) ask(ctx context.Context, r request) (any, error) {
	if err := c.guard(r); err != nil {
		return nil, err
	}
	if err := c.Ready(ctx); err != nil {
		return nil, err
	}
	answered, err := c.exchange(ctx, r)
	if refusal := (*Refusal)(nil); errors.As(err, &refusal) && refusal.kind == KindLoginRefused && c.hasAnother(ctx, refusal.token) {
		c.log.ErrorContext(ctx, refusal.logged(r.name))
		answered, err = c.exchange(ctx, r) // nothing was made of the first: Saxo did not know who asked
	}
	if err == nil {
		return answered, nil
	}
	refusal, unsent := (*Refusal)(nil), (*NotSent)(nil)
	switch {
	case errors.As(err, &refusal):
		c.log.ErrorContext(ctx, refusal.logged(r.name))
		return nil, err
	case errors.As(err, &unsent):
		c.log.ErrorContext(ctx, unsent.Error())
		return nil, unsent
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		return nil, err // whoever asked no longer waits
	}
	c.log.ErrorContext(ctx, "Unexpected error in async Saxo request: "+wordsOf(err))
	return nil, &Failure{Path: r.path, cause: err}
}

// hasAnother says whether the login gives another token than one that Saxo has just refused, which it is told. The token is
// asked for again before the next request in any case.
func (c *Client) hasAnother(ctx context.Context, refused string) bool {
	c.mu.Lock()
	c.checkedAt = time.Time{}
	renewed := c.used != refused
	c.mu.Unlock()
	if renewed {
		return true // while this request was on its way
	}
	if _, may := c.tokens.(distrusting); !may {
		return false
	}
	c.Distrust(refused)
	token, _, err := c.Token(ctx) // of the login itself: another request may just have been told that the one refused is good
	return err == nil && token != refused
}

// Distrust tells the login that Saxo refused a token before its hour: the next one asked for is another, when there is one.
func (c *Client) Distrust(token string) {
	if login, may := c.tokens.(distrusting); may {
		login.Distrust(token)
	}
}

// exchange sends a request, once more after a 429, and reads its answer.
func (c *Client) exchange(ctx context.Context, r request) (any, error) {
	address := c.environment.API + r.path
	order := isOrder(r.method, r.path)
	if err := c.limiter.wait(ctx); err != nil {
		return nil, err
	}
	if order {
		if err := c.pacer.wait(ctx); err != nil {
			return nil, err
		}
	}
	c.sent.DebugContext(ctx, fmt.Sprintf("AsyncAPI: %s %s", r.method, address))
	got, err := c.send(ctx, c.wire, r)
	if err != nil {
		if ctx.Err() == nil {
			c.sent.ErrorContext(ctx, fmt.Sprintf("AsyncAPI: request to %s failed: %s", address, wordsOf(err)))
		}
		return nil, err
	}
	c.limiter.note(ctx, got.headers)
	if got.status == http.StatusTooManyRequests {
		if got, err = c.again(ctx, r, address, got, order); err != nil {
			return nil, err
		}
	}
	if got.status >= http.StatusBadRequest {
		body := got.text()
		c.sent.ErrorContext(ctx, fmt.Sprintf("AsyncAPI: %s %s → %d %s", r.method, address, got.status, pytext.Head(body, 200)))
		refusal := refuse(got.status, got.reason, body)
		refusal.token = got.token
		return nil, refusal
	}
	read := any(nil)
	if !r.silent && len(got.body) > 0 {
		if read, err = readJSON(got.body); err != nil {
			return nil, err
		}
	}
	// Whatever Saxo calls it, it was done: an order said to have failed for it would have no row, and nobody would manage its
	// position.
	if got.status/100 != 2 {
		return nil, fmt.Errorf("%s %s %d", r.path, r.method, got.status)
	}
	return read, nil
}

// again sends a request once more after Saxo refused it for a limit, once that has been reset. It gives the refusal back
// when the limit is the app's of the day.
func (c *Client) again(ctx context.Context, r request, address string, refused *answer, order bool) (*answer, error) {
	wait, worth := waitAfter(refused.headers, order)
	if !worth {
		c.sent.WarnContext(ctx, "Rate limit of the app's day exceeded (429): not asked again")
		return refused, nil
	}
	c.sent.WarnContext(ctx, fmt.Sprintf("Rate limit exceeded (429). Waiting %d seconds…", wait/time.Second))
	if err := pause.For(ctx, wait); err != nil {
		return nil, err
	}
	if order {
		if err := c.pacer.wait(ctx); err != nil {
			return nil, err
		}
	}
	got, err := c.send(ctx, c.wire, r)
	if err != nil {
		return nil, err
	}
	c.limiter.note(ctx, got.headers)
	return got, nil
}

// send sends a request over a wire, once.
func (c *Client) send(ctx context.Context, over *wire, r request) (*answer, error) {
	c.mu.Lock()
	token := c.used
	c.mu.Unlock()
	headers := headersWith(token)
	if r.id != "" {
		headers["X-Request-Id"] = []string{r.id}
	}
	body := []byte(nil)
	if r.body.Len() > 0 {
		var err error
		if body, err = pyjson.Marshal(r.body, pyjson.Style{}); err != nil {
			return nil, err
		}
		headers["Content-Type"] = []string{"application/json"}
	}
	address := c.environment.API + r.path
	if r.query.Len() > 0 {
		address += "?" + queryText(r.query)
	}
	last := (func() error)(nil)
	if c.leads != nil && isOrder(r.method, r.path) {
		last = c.leads
	}
	got, err := over.send(ctx, r.method, address, headers, body, last)
	if err != nil {
		return nil, err
	}
	got.token = token
	return got, nil
}

// headersWith are those of every request: httpx's own, and the login's token.
func headersWith(token string) http.Header {
	return http.Header{
		"Accept":          {"*/*"},
		"Accept-Encoding": {"gzip, deflate"},
		"Connection":      {"keep-alive"},
		"User-Agent":      {"python-httpx/0.27.0"},
		"Authorization":   {"Bearer " + token},
	}
}

// readJSON reads the body of an answer.
func readJSON(body []byte) (any, error) {
	text, err := pytext.DecodeStrict(body)
	if err != nil {
		return nil, err
	}
	return pyjson.Unmarshal([]byte(text)) // which takes the mark some servers begin a text with
}

// queryText writes a query as httpx does: in the order given, everything but letters, digits and -._~ escaped.
func queryText(query *pyjson.Object) string {
	var text strings.Builder
	for name, value := range query.All() {
		if text.Len() > 0 {
			text.WriteByte('&')
		}
		escape(&text, name)
		text.WriteByte('=')
		switch v := value.(type) {
		case nil:
		case bool:
			text.WriteString(strconv.FormatBool(v))
		default:
			escape(&text, pytext.Str(value))
		}
	}
	return text.String()
}

func escape(to *strings.Builder, text string) {
	const hexadecimals = "0123456789ABCDEF"
	for i := range len(text) {
		c := text[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			to.WriteByte(c)
			continue
		}
		to.WriteByte('%')
		to.WriteByte(hexadecimals[c>>4])
		to.WriteByte(hexadecimals[c&0xf])
	}
}
