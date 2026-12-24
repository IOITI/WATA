package capital

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// pingEvery is how often Capital.com is sent a ping of its own: it closes a stream that sends nothing for ten minutes.
	pingEvery = 240 * time.Second
	// longestSilence is how long nothing may come while a market is open, counted from its opening at the earliest. A
	// connection may be dead and not say so: it is then replaced.
	longestSilence = 90 * time.Second
	// askedAfter is how often, and how long, the other end is asked whether it is still there, by the WebSocket's own pings.
	askedAfter = 20 * time.Second

	// A break is followed by another connection after a wait, twice as long at each one up to the longest, unless the
	// connection had held so long that it was not one of a row of failures.
	firstWait   = time.Second
	longestWait = 30 * time.Second
	held        = time.Minute

	longestMessage = 1 << 20 // in bytes
)

// Quote is one of an instrument, as Capital.com sends it.
type Quote struct {
	Epic     string
	Bid, Ask float64
	Quoted   time.Time // on Capital.com's clock, to the millisecond; zero when it does not say
}

// Stream is the quotes of some instruments, over one connection that is kept open: they are asked for each time it is
// made, and it is made again whenever it breaks.
type Stream struct {
	client   *Client
	epics    []string
	quoted   func(Quote)
	expected func() bool
	http     *http.Client
	log      *slog.Logger

	sent int // messages, each of which has its number

	mu     sync.Mutex
	heard  time.Time // when something last came
	status Status
}

// Status is how a stream stands.
type Status struct {
	Since       time.Time // when the connection was made; zero without one
	Connections int       // made so far, this one in
	// LastBreak is why the last connection that broke did, or could not be made; "" when none has.
	LastBreak string
	// Answers are Capital.com's, for each instrument asked for on this connection: PROCESSED when it streams it.
	Answers map[string]string
}

// NewStream makes the stream of some instruments, which Run opens. Each quote is given to quoted as it is read, before
// the next one is: nothing slow may be done there. expected says whether some market is open, or may be.
func NewStream(client *Client, epics []string, quoted func(Quote), expected func() bool) *Stream {
	only := new(http.Protocols)
	only.SetHTTP1(true)
	return &Stream{
		client: client, epics: epics, quoted: quoted, expected: expected, log: client.log,
		http: &http.Client{
			CheckRedirect: securely,
			// Without a proxy, one found in the environment not being for the stream; and each opening has its own connection.
			Transport: &http.Transport{DialContext: (&net.Dialer{}).DialContext, Protocols: only, DisableKeepAlives: true},
		},
	}
}

// Status is how it stands now.
func (s *Stream) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Run streams until ctx ends. Whatever fails is followed by a wait and another connection.
func (s *Stream) Run(ctx context.Context) {
	for delay := firstWait; ; {
		err := fault.Try(func() error { return s.connect(ctx) })
		lasted := s.broken(ctx, err)
		if ctx.Err() != nil {
			return
		}
		if lasted >= held {
			delay = firstWait
		}
		wait := delay
		if errors.Is(err, ErrLoginRefused) {
			s.log.Warn(err.Error())
			wait = max(s.client.retryIn(), firstWait)
		} else {
			s.log.Warn("Capital.com stream interrupted: " + err.Error())
			delay = min(2*delay, longestWait)
		}
		if pause.For(ctx, wait) != nil {
			return
		}
	}
}

// broken notes the end of a connection, and says how long it lasted. One closed to stop did not break.
func (s *Stream) broken(ctx context.Context, err error) (lasted time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() == nil {
		s.status.LastBreak = err.Error()
	}
	if !s.status.Since.IsZero() {
		lasted = time.Since(s.status.Since)
		s.status.Since = time.Time{}
	}
	return lasted
}

// open opens a connection to the stream.
func (s *Stream) open(ctx context.Context, address string) (*websocket.Conn, error) {
	opening, done := context.WithTimeout(ctx, patience)
	defer done()
	var connected atomic.Bool
	opening = httptrace.WithClientTrace(opening, &httptrace.ClientTrace{
		GetConn: func(string) { connected.Store(false) }, // that of an address it is sent to
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	conn, answer, err := websocket.Dial(opening, address, &websocket.DialOptions{ //nolint:bodyclose // the library closes it
		HTTPClient: s.http, HTTPHeader: http.Header{"User-Agent": {"Python/3.14 websockets/16.1.1"}},
	})
	if err != nil {
		return nil, cmp.Or(ctx.Err(), unopened(err, connected.Load(), answer))
	}
	conn.SetReadLimit(longestMessage)
	return conn, nil
}

// redirect is why the opening does not follow the address it is sent to.
type redirect string

func (r redirect) Error() string { return string(r) }

// securely lets the opening be sent to another address, unless what follows, the tokens of the session, would then be sent
// in the clear, or to somebody else.
func securely(to *http.Request, before []*http.Request) error {
	const most = 10
	if len(before) >= most {
		return redirect(fmt.Sprintf("more than %d redirects", most))
	}
	if before[0].URL.Scheme == "https" && to.URL.Scheme != "https" {
		return redirect("cannot follow redirect to non-secure URI " + strings.Replace(to.URL.String(), "http", "ws", 1))
	}
	if !isCapitals(to.URL) && !isHere(to.URL) {
		return redirect("cannot follow redirect to " + to.URL.Hostname() + ", which is not Capital.com's")
	}
	return nil
}

// connect streams over one connection, from its opening to its end, and says why it ended.
func (s *Stream) connect(ctx context.Context) error {
	session, err := s.client.Session(ctx)
	if err != nil {
		return err
	}
	conn, err := s.open(ctx, session.Stream)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.heard = time.Now()
	s.status.Since, s.status.Connections, s.status.Answers = s.heard, s.status.Connections+1, nil
	s.mu.Unlock()

	// Whatever ends the connection says why to end, which the first to do so decides; it is closed then, and that ends the
	// reading.
	over, end := context.WithCancelCause(ctx)
	closed := make(chan struct{})
	context.AfterFunc(over, func() {
		defer close(closed)
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
	s.say(conn, session, "marketData.subscribe", pyjson.Obj("epics", listed(s.epics)))
	s.log.Info("Capital.com stream open, asking for " + strings.Join(s.epics, ", ") + ".")
	var gone atomic.Bool
	var others sync.WaitGroup
	others.Go(func() { s.watch(over, conn, session, end) })
	others.Go(func() { askIfThere(over, conn, &gone) })

	end(s.read(ctx, over, conn, session, &gone))
	others.Wait()
	<-closed
	return context.Cause(over)
}

// read takes in what comes until the connection is over, and says what was wrong with it.
func (s *Stream) read(ctx, over context.Context, conn *websocket.Conn, session *Session, gone *atomic.Bool) error {
	// A reading that is given up takes the connection with it: this one ends when the connection is closed.
	ctx = context.WithoutCancel(ctx)
	for {
		_, message, err := conn.Read(ctx)
		if err != nil {
			_ = conn.CloseNow() // there is nobody to take leave of
			return closing(err, gone.Load())
		}
		if over.Err() != nil {
			return nil //nolint:nilerr // it was asked to end
		}
		s.mu.Lock()
		s.heard = time.Now()
		s.mu.Unlock()
		if err := s.take(message, session); err != nil {
			return err
		}
	}
}

// watch keeps Capital.com from closing the connection, and gives up one that is silent while quotes are expected.
func (s *Stream) watch(over context.Context, conn *websocket.Conn, session *Session, end context.CancelCauseFunc) {
	var open time.Time // since when a market is; zero while none is
	silent := func() time.Duration {
		if !s.expected() {
			open = time.Time{}
			return 0
		}
		open = cmp.Or(open, time.Now())
		s.mu.Lock()
		defer s.mu.Unlock()
		return min(time.Since(open), time.Since(s.heard))
	}
	for ping := time.Now().Add(pingEvery); ; {
		if pause.For(over, max(50*time.Millisecond, min(time.Until(ping), longestSilence-silent(), time.Second))) != nil {
			return
		}
		if time.Until(ping) <= 0 {
			s.say(conn, session, "ping", nil)
			ping = time.Now().Add(pingEvery)
		}
		if long := silent(); long >= longestSilence {
			end(fmt.Errorf("nothing received for %d s while the market is open", int(long.Seconds())))
			return
		}
	}
}

// askIfThere closes the connection once its other end no longer answers, which is then gone.
func askIfThere(over context.Context, conn *websocket.Conn, gone *atomic.Bool) {
	for answered := time.Duration(0); pause.For(over, askedAfter-answered) == nil; {
		asked := time.Now()
		waiting, done := context.WithTimeout(over, askedAfter)
		err := conn.Ping(waiting)
		late := errors.Is(waiting.Err(), context.DeadlineExceeded)
		done()
		if late {
			gone.Store(true)
			_ = conn.Close(websocket.StatusInternalError, notThere)
		}
		if err != nil {
			return // the reading finds how it ended
		}
		answered = time.Since(asked)
	}
}

// say sends a message, with the tokens of the session. Of one that cannot be sent the connection is over: the reading
// finds how it ended.
func (s *Stream) say(conn *websocket.Conn, session *Session, destination string, payload *pyjson.Object) {
	s.sent++
	message := pyjson.Obj(
		"destination", destination, "correlationId", strconv.Itoa(s.sent), "cst", session.cst, "securityToken", session.token,
	)
	if payload != nil {
		message.Set("payload", payload)
	}
	_ = conn.Write(context.Background(), websocket.MessageText, pyjson.MustMarshal(message, pyjson.Style{}))
}

func listed(epics []string) []any {
	list := make([]any, len(epics))
	for i, epic := range epics {
		list[i] = epic
	}
	return list
}

// take takes a message in. Its error is one the connection does not go on after.
func (s *Stream) take(content []byte, session *Session) error {
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		s.log.Debug("Capital.com stream: a message that is not JSON")
		return nil //nolint:nilerr // it is passed over
	}
	message, is := value.(*pyjson.Object)
	if !is {
		return nil
	}
	destination, status := message.Get("destination"), message.Get("status")
	if destination == "quote" {
		if quote, whole := readQuote(message.Get("payload")); whole {
			fault.Guard(s.log, "Recording a quote failed", func() { s.quoted(quote) }) // which must not end the stream
		}
		return nil
	}
	if status != nil && status != "OK" {
		return s.refused(destination, status, message.Get("payload"), session)
	}
	if destination == "marketData.subscribe" {
		return s.subscribed(message)
	}
	return nil
}

// refused takes in a message that was not taken as it should have been: it is said, unless the tokens are to blame, which
// calls for others and another connection.
func (s *Stream) refused(destination, status, payload any, session *Session) error {
	said, _ := payload.(*pyjson.Object)
	code := said.Get("errorCode")
	if !pyjson.Truthy(code) {
		code = status
	}
	if text, _ := code.(string); strings.Contains(text, "session") || strings.Contains(text, "token") {
		s.client.forget(session)
		return errors.New("Capital.com no longer takes the session's tokens (" + text + ")")
	}
	s.log.Warn("Capital.com stream: " + pytext.Str(destination) + " answered " + pytext.Str(code))
	return nil
}

// subscribed takes in what Capital.com made of the instruments asked for.
func (s *Stream) subscribed(message *pyjson.Object) error {
	payload, err := partOf(message, "payload")
	if err != nil {
		return err
	}
	said, is := payload.Get("subscriptions").(*pyjson.Object)
	if !is && pyjson.Truthy(payload.Get("subscriptions")) {
		return nil
	}
	answers := map[string]string{}
	var refused []string
	for epic, state := range said.All() {
		answers[epic] = pytext.Str(state)
		if state != "PROCESSED" {
			refused = append(refused, epic+" ("+answers[epic]+")")
		}
	}
	s.mu.Lock()
	s.status.Answers = answers
	s.mu.Unlock()
	if len(refused) > 0 {
		s.log.Warn("Capital.com did not subscribe to: " + strings.Join(refused, ", "))
	}
	return nil
}

// readQuote reads a quote, which must have both its prices. One whose moment is no number has none: Python's stream ended
// there.
func readQuote(payload any) (quote Quote, whole bool) {
	said, _ := payload.(*pyjson.Object)
	epic, named := said.Get("epic").(string)
	quote = Quote{Epic: epic, Bid: numberOr(said.Get("bid"), math.NaN()), Ask: numberOr(said.Get("ofr"), math.NaN())}
	if !named || math.IsNaN(quote.Bid) || math.IsNaN(quote.Ask) {
		return Quote{}, false
	}
	const farthest = 1 << 53 // ms, some 285,000 years: past it a number counts them no longer
	switch at := said.Get("timestamp").(type) {
	case int64:
		quote.Quoted = time.UnixMilli(at)
	case float64:
		if math.Abs(at) < farthest { // which neither NaN nor an infinity is
			quote.Quoted = time.UnixMilli(int64(at))
		}
	}
	return quote, true
}
