package capital

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// patience is how long Capital.com has to take a connection, to begin its answer, and to go on with one it began.
	patience = 10 * time.Second
	// keptFor is how long a connection is kept without a request.
	keptFor = 5 * time.Second

	// Capital.com takes one new session a second for a key.
	betweenLogins = 1100 * time.Millisecond
	// After a login refused, the next one waits this long, twice as long each time up to the most: a key or a password that
	// is wrong is not made right by asking again.
	firstRefusal   = time.Minute
	longestRefusal = 30 * time.Minute
)

// Client asks Capital.com what a feed needs, in one session at a time: opened when it is first needed, and again when
// Capital.com says that its tokens are no longer valid. Several goroutines may use one.
type Client struct {
	address string
	login   *Login
	wire    *ask.Client
	log     *slog.Logger

	turn     chan struct{} // held by the one that logs in, with loggedAt
	loggedAt time.Time     // when a login was last asked for

	mu      sync.Mutex
	session *Session
	refused refused
}

// refused is what is remembered of the logins refused in a row.
type refused struct {
	why   string // "" once one is accepted
	until time.Time
	wait  time.Duration // that of the next refusal
}

// Session is what Capital.com gives to who logs in: the two tokens that go with each request and each message of the
// stream, and where that stream is.
type Session struct {
	Stream     string
	cst, token string
}

// String says nothing of its tokens.
func (s *Session) String() string { return "Session(" + s.Stream + ")" }

// GoString is String, for %#v.
func (s *Session) GoString() string { return s.String() }

// NewClient makes the client of an account, whose kind says where it is (Address).
func NewClient(address string, login *Login, log *slog.Logger) *Client {
	return &Client{
		address: strings.TrimRight(address, "/"),
		login:   login,
		wire:    ask.New(patience, keptFor, ask.Cookies),
		log:     logging.Named(log, "src.capital_feed.client"),
		turn:    make(chan struct{}, 1),
		refused: refused{wait: firstRefusal},
	}
}

// Session gives the session that is open, or opens one.
func (c *Client) Session(ctx context.Context) (*Session, error) {
	c.mu.Lock()
	session := c.session
	c.mu.Unlock()
	if session != nil {
		return session, nil
	}
	return c.logIn(ctx)
}

// Refusal is Capital.com's word for a login it refused, until it accepts one; "" when it refuses none.
func (c *Client) Refusal() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refused.why
}

// retryIn is how long a login that was refused still waits before it is tried again.
func (c *Client) retryIn() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return max(0, time.Until(c.refused.until))
}

// logIn opens a session, one login at a time.
func (c *Client) logIn(ctx context.Context) (*Session, error) {
	select {
	case c.turn <- struct{}{}:
		defer func() { <-c.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if wait := c.retryIn(); wait > 0 {
		why := c.Refusal()
		return nil, refusal(why, fmt.Sprintf("; next try in %d s", int(wait.Seconds())))
	}
	if !c.loggedAt.IsZero() {
		if err := sleep(ctx, betweenLogins-time.Since(c.loggedAt)); err != nil {
			return nil, err
		}
	}
	c.loggedAt = time.Now()
	answer, err := c.send(ctx, http.MethodPost, sessionPath, "", map[string]string{"X-CAP-API-KEY": c.login.key}, c.login.asked())
	if err != nil {
		return nil, err
	}
	code := codeOf(answer)
	if answer.Status == http.StatusTooManyRequests {
		return nil, slowDown(code, "while logging in")
	}
	session := &Session{cst: answer.Headers.Get("CST"), token: answer.Headers.Get("X-SECURITY-TOKEN")}
	if answer.Status >= http.StatusBadRequest || session.cst == "" || session.token == "" {
		why, _ := code.(string)
		if why == "" {
			why = fmt.Sprintf("HTTP %d", answer.Status)
		}
		c.mu.Lock()
		c.refused = refused{why, time.Now().Add(c.refused.wait), min(2*c.refused.wait, longestRefusal)}
		c.mu.Unlock()
		return nil, refusal(why, "")
	}
	account, _ := answer.Object() // without which the stream is where the documentation says
	session.Stream = streamOf(account.Get("streamingHost"))
	c.mu.Lock()
	c.session, c.refused = session, refused{wait: firstRefusal}
	c.mu.Unlock()
	return session, nil
}

func refusal(why, next string) error {
	return &Error{Code: why, kind: ErrLoginRefused, text: "Capital.com refused the login (" + why + ")" + next}
}

func slowDown(code any, what string) error {
	return &Error{Code: pytext.Str(code), kind: ErrSlowDown, text: "Capital.com asked to slow down (429) " + what}
}

// streamOf is where the stream of a session is: the host it names, when that is one of Capital.com's (wss), or of this
// machine in the tests. Any other would be given the tokens: it is the address of the documentation then.
func streamOf(host any) string {
	const documented = "wss://api-streaming-capital.backend-capital.com/connect"
	text, _ := host.(string)
	at, err := url.Parse(text)
	if err != nil {
		return documented
	}
	if at.Scheme == "wss" || at.Scheme == "ws" && isHere(at) {
		return strings.TrimRight(text, "/") + "/connect"
	}
	return documented
}

// forget lets go of a session whose tokens Capital.com no longer takes: the next request opens another.
func (c *Client) forget(session *Session) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == session {
		c.session = nil
	}
}

func (s *Session) headers() map[string]string {
	return map[string]string{"CST": s.cst, "X-SECURITY-TOKEN": s.token}
}

// send sends a request, once it is known to be allowed: every one goes through here. A body that is nil is none.
func (c *Client) send(ctx context.Context, method, path, query string, headers map[string]string, body any) (*ask.Answer, error) {
	if err := check(method, path); err != nil {
		return nil, err
	}
	address := c.address + path
	if query != "" {
		address += "?" + query
	}
	headers["Accept"] = "*/*"
	headers["User-Agent"] = "python-httpx/0.27.0"
	answer, err := c.wire.Do(ctx, ask.Request{Method: method, URL: address, Headers: headers, JSON: body})
	if lost := (*ask.Unanswered)(nil); errors.As(err, &lost) {
		// Its kind alone is said: its words can quote the request.
		return nil, &Error{Code: "None", text: "Capital.com did not answer (" + lost.Kind + ")"}
	}
	return answer, err
}

// get asks for something in the session, opened again once if Capital.com no longer takes its tokens. The query is names
// and values in turn.
func (c *Client) get(ctx context.Context, path string, query ...string) (any, error) {
	if err := check(http.MethodGet, path); err != nil {
		return nil, err
	}
	for again := false; ; again = true {
		session, err := c.Session(ctx)
		if err != nil {
			return nil, err
		}
		answer, err := c.send(ctx, http.MethodGet, path, queryOf(query), session.headers(), nil)
		if err != nil {
			return nil, err
		}
		if answer.Status == http.StatusUnauthorized && !again {
			c.forget(session)
			continue
		}
		return valueOf(answer, "GET "+path)
	}
}

// queryOf writes a query in the order it is given in.
func queryOf(namesAndValues []string) string {
	var query strings.Builder
	for i, text := range namesAndValues {
		switch {
		case i == 0:
		case i%2 == 0:
			query.WriteByte('&')
		default:
			query.WriteByte('=')
		}
		query.WriteString(strings.ReplaceAll(url.QueryEscape(text), "+", "%20"))
	}
	return query.String()
}

// codeOf is Capital.com's word for a refusal, nil when it gives none.
func codeOf(answer *ask.Answer) any {
	said, _ := answer.Object()
	if code, is := said.Get("errorCode").(string); is {
		return code
	}
	return nil
}

// valueOf is what an answer holds, once it is no refusal.
func valueOf(answer *ask.Answer, what string) (any, error) {
	if answer.Status == http.StatusTooManyRequests {
		return nil, slowDown(codeOf(answer), "for "+what)
	}
	if answer.Status >= http.StatusBadRequest {
		code := codeOf(answer)
		text := fmt.Sprintf("Capital.com answered %d for %s", answer.Status, what)
		if pyjson.Truthy(code) {
			text += " (" + pytext.Str(code) + ")"
		}
		return nil, &Error{Code: pytext.Str(code), text: text}
	}
	if len(answer.Body) == 0 {
		return &pyjson.Object{}, nil
	}
	value, err := answer.Read()
	if err != nil {
		return nil, &Error{Code: "None", text: "Capital.com's answer for " + what + " is not JSON"}
	}
	return value, nil
}

// Ping keeps the session alive.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.get(ctx, pingPath)
	return err
}

// Close ends the session at Capital.com, and closes the connections. It fails when ctx ends before that is done.
func (c *Client) Close(ctx context.Context) error {
	defer c.wire.Close()
	c.mu.Lock()
	session := c.session
	c.session = nil
	c.mu.Unlock()
	if session == nil {
		return nil
	}
	answer, err := c.send(ctx, http.MethodDelete, sessionPath, "", session.headers(), nil)
	if failed := (*Error)(nil); errors.As(err, &failed) {
		c.log.Info("The session could not be ended: " + failed.Error())
		return nil
	}
	if err != nil {
		return err
	}
	if answer.Status >= http.StatusBadRequest {
		c.log.Info(fmt.Sprintf("Capital.com answered %d to the end of the session", answer.Status))
	}
	return nil
}

// sleep waits, unless ctx ends first.
func sleep(ctx context.Context, long time.Duration) error {
	if long <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(long)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
