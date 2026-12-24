package capital

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// line is one of a log.
type line struct {
	At          time.Duration // since the book was begun
	Level, Text string        // as Python names it, and by whom it was written before it
}

// book is a log that a test reads.
type book struct {
	begun time.Time
	mu    sync.Mutex
	lines []line
}

func newBook() (*book, *slog.Logger) {
	b := &book{begun: time.Now()}
	return b, slog.New(writer{b, ""})
}

func (b *book) said() []line {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.lines)
}

// writer writes in a book under a logger's name.
type writer struct {
	*book
	name string
}

func (w writer) Enabled(context.Context, slog.Level) bool { return true }
func (w writer) WithAttrs(attributes []slog.Attr) slog.Handler {
	return writer{w.book, attributes[0].Value.String()}
}
func (w writer) WithGroup(string) slog.Handler { return w }
func (w writer) Handle(_ context.Context, record slog.Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	level := strings.Replace(record.Level.String(), "WARN", "WARNING", 1)
	w.lines = append(w.lines, line{record.Time.Sub(w.begun), level, w.name + ": " + record.Message})
	return nil
}

// exchange is a request as Capital.com heard it, and what it answered.
type exchange struct {
	At         int64 // in microseconds from the start
	Asks, Body string
	With       map[string]string

	Takes   int64 // in microseconds too
	Fails   string
	Status  int
	Headers map[string]string
	Answer  string
}

// conversation stands for Capital.com, and answers as it did when Python asked: a request that differs is wrong.
type conversation struct {
	begun time.Time
	mu    sync.Mutex
	next  []exchange
	wrong error
}

func (c *conversation) RoundTrip(r *http.Request) (*http.Response, error) {
	next, err := c.heard(r)
	if err != nil {
		return nil, err
	}
	if next.Fails == "ReadTimeout" { // it has its connection, and nothing comes on it
		httptrace.ContextClientTrace(r.Context()).GotConn(httptrace.GotConnInfo{})
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	if err := pause.For(r.Context(), time.Duration(next.Takes)*time.Microsecond); err != nil {
		return nil, err
	}
	if next.Fails != "" {
		return nil, &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}
	}
	headers := http.Header{}
	for name, value := range next.Headers {
		headers.Set(name, value)
	}
	return &http.Response{StatusCode: next.Status, Header: headers, Body: io.NopCloser(strings.NewReader(next.Answer)), Request: r}, nil
}

// heard takes the next request, which must be this one.
func (c *conversation) heard(r *http.Request) (exchange, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return exchange{}, err
	}
	with := map[string]string{}
	for name, values := range r.Header {
		with[strings.ToLower(name)] = strings.Join(values, ", ")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	asked := fmt.Sprintln(time.Since(c.begun).Microseconds(), r.Method, r.URL.RequestURI(), string(body), with)
	if len(c.next) == 0 {
		c.wrong = cmp.Or(c.wrong, errors.New("one request more: "+asked))
		return exchange{}, c.wrong
	}
	next := c.next[0]
	c.next = c.next[1:]
	if wanted := fmt.Sprintln(next.At, next.Asks, next.Body, next.With); asked != wanted {
		c.wrong = cmp.Or(c.wrong, reference.Different("a request", asked, wanted))
	}
	return next, nil
}

// outcome is what a call gave.
type outcome struct {
	Gives               json.RawMessage
	Kind, Refuses, Code string
}

// text writes an outcome so that two can be compared, whichever language gave it.
func (o outcome) text(call string) (string, error) {
	if o.Refuses != "" {
		return fmt.Sprint(o.Kind, " | ", o.Refuses, " | ", o.Code), nil
	}
	type entry struct{ Epic, Status, Said *string }
	written := func(m entry) string { return fmt.Sprintln(*m.Epic, or(m.Status), *m.Said) }
	switch call {
	case "markets":
		var markets map[string]entry
		err := json.Unmarshal(o.Gives, &markets)
		text := ""
		for _, epic := range slices.Sorted(maps.Keys(markets)) {
			text += epic + ": " + written(markets[epic])
		}
		return text, err
	case "search":
		var found []entry
		err := json.Unmarshal(o.Gives, &found)
		text := ""
		for _, one := range found {
			text += written(one)
		}
		return text, err
	case "prices":
		var candles []struct {
			At       string
			Bid, Ask [4]*reference.Float
			Volume   *reference.Float
		}
		err := json.Unmarshal(o.Gives, &candles)
		text := ""
		for _, one := range candles {
			numbers := [9]float64{}
			for i, x := range append(append(one.Bid[:], one.Ask[:]...), one.Volume) {
				if numbers[i] = bars.Missing(); x != nil {
					numbers[i] = float64(*x)
				}
			}
			text += fmt.Sprintln(one.At, numbers)
		}
		return text, err
	}
	var text *string
	err := json.Unmarshal(o.Gives, &text)
	return or(text), err
}

func or(text *string) string {
	if text == nil {
		return "none"
	}
	return *text
}

// called makes a call as Python's was made, and writes what it gave as outcome.text does.
func called(ctx context.Context, c *Client, call []any) (string, error) {
	texts := make([]string, len(call))
	for i, one := range call {
		texts[i], _ = one.(string)
	}
	shortened := func(said *pyjson.Object) string {
		if said == nil {
			said = &pyjson.Object{}
		}
		return fmt.Sprintf("%x", sha256.Sum256(pyjson.MustMarshal(said, pyjson.Style{})))[:12]
	}
	written := func(m Market) string { return fmt.Sprintln(m.Epic, or(m.Status), shortened(m.Said)) }
	switch text := ""; texts[0] {
	case "session":
		session, err := c.Session(ctx)
		if err != nil {
			return "", err
		}
		return session.Stream, nil
	case "ping":
		return "none", c.Ping(ctx)
	case "close":
		return "none", c.Close(ctx)
	case "market":
		market, err := c.Market(ctx, texts[1])
		if err != nil {
			return "", err
		}
		return shortened(market.Said), nil
	case "markets":
		markets, err := c.Markets(ctx, texts[1:])
		for _, epic := range slices.Sorted(maps.Keys(markets)) {
			text += epic + ": " + written(markets[epic])
		}
		return text, err
	case "search":
		found, err := c.Search(ctx, texts[1])
		for _, one := range found {
			text += written(one)
		}
		return text, err
	case "prices":
		from, _, err := pytime.Parse(texts[2])
		if err != nil {
			return "", err
		}
		to, _, err := pytime.Parse(texts[3])
		if err != nil {
			return "", err
		}
		candles, err := c.Minutes(ctx, texts[1], from, to, int(call[4].(float64)))
		for _, one := range candles {
			text += fmt.Sprintln(pytime.ISO(one.At), [9]float64{
				one.Bid.Open, one.Bid.High, one.Bid.Low, one.Bid.Close, one.Ask.Open, one.Ask.High, one.Ask.Low, one.Ask.Close, one.Volume,
			})
		}
		return text, err
	}
	return "", errors.New("an unknown call: " + texts[0])
}

// kindNamed is the class of an error in Python, when it is one of the client's.
func kindNamed(err error) (kind, code string) {
	failed := (*Error)(nil)
	if !errors.As(err, &failed) {
		return "", ""
	}
	switch {
	case errors.Is(err, ErrNotAllowed):
		return "NotAllowed", "None"
	case errors.Is(err, ErrLoginRefused):
		return "LoginRefused", failed.Code
	case errors.Is(err, ErrSlowDown):
		return "RateLimited", failed.Code
	}
	return "CapitalError", failed.Code
}

func TestCapitalIsAskedAndReadAsPythonAsksAndReadsIt(t *testing.T) {
	type step struct {
		After, Times int
		Call         []any
		Results      []outcome
		Done         int64
		Refusal      *string
		RetryIn      int64 `json:"retry_in"`
	}
	reference.Each(t, "conversations", func(c struct {
		Steps []step
		Heard []exchange
		Said  []string
	}) (wrong error) {
		synctest.Test(t, func(t *testing.T) {
			said, logger := newBook()
			capitalCom := &conversation{begun: time.Now(), next: c.Heard}
			client := reaching(capitalCom, logger)
			for i, step := range c.Steps {
				time.Sleep(time.Duration(step.After) * time.Millisecond)
				got, want := make([]string, step.Times), make([]string, step.Times)
				var under sync.WaitGroup
				for n := range step.Times {
					under.Go(func() {
						text, err := called(t.Context(), client, step.Call)
						if err != nil {
							kind, code := kindNamed(err)
							text = fmt.Sprint(kind, " | ", err, " | ", code)
							tellsNothing(t, fmt.Sprintf("%v %+v %#v", err, err, err))
						}
						got[n] = text
					})
					var err error
					if want[n], err = step.Results[n].text(step.Call[0].(string)); err != nil {
						t.Error(err)
					}
				}
				under.Wait()
				slices.Sort(got)
				slices.Sort(want)
				wait := client.retryIn()
				state := fmt.Sprintln(got, time.Since(capitalCom.begun).Microseconds(), client.Refusal(), wait.Microseconds())
				refusal := ""
				if step.Refusal != nil {
					refusal = *step.Refusal
				}
				wanted := fmt.Sprintln(want, step.Done, refusal, step.RetryIn)
				if wait > 0 && wait%time.Second == 0 {
					// Two at the very moment of a refusal, which no real clock gives: Python's floats may count a second less.
					less := strings.NewReplacer(fmt.Sprintf("next try in %.0f s", wait.Seconds()), fmt.Sprintf("next try in %.0f s", wait.Seconds()-1))
					state, wanted = less.Replace(state), less.Replace(wanted)
				}
				if wrong = capitalCom.wrong; wrong == nil && state != wanted {
					wrong = reference.Different(fmt.Sprint("step ", i, ": ", step.Call), state, wanted)
				}
				if wrong != nil {
					return
				}
			}
			var lines []string
			for _, line := range said.said() {
				tellsNothing(t, line.Text)
				lines = append(lines, strings.Replace(line.Level+": "+line.Text, "src.capital_feed.client: ", "", 1))
			}
			if !slices.Equal(lines, c.Said) {
				wrong = reference.Different("the log", lines, c.Said)
			}
			if len(capitalCom.next) > 0 {
				wrong = cmp.Or(wrong, fmt.Errorf("%d requests fewer", len(capitalCom.next)))
			}
		})
		return wrong
	})
}

// tellsNothing sees that a text holds neither the login nor the tokens of a session.
func tellsNothing(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{key, password, "pass-word", "cst-", "token-"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q is said: %s", secret, text)
		}
	}
}

// reaching is a client that asks this instead of Capital.com.
func reaching(transport http.RoundTripper, logger *slog.Logger) *Client {
	client := NewClient("https://demo.example/", NewLogin(key, email, password), logger)
	client.wire = ask.New(patience, keptFor, ask.Cookies, ask.Over(transport))
	return client
}

// ends are the two ends of a connection in memory: what is written waits until it is read, as a machine's would.
func ends() (near, far *end) {
	to, from := newWay(), newWay()
	return &end{in: from, out: to}, &end{in: to, out: from}
}

type end struct{ in, out *way }

// way is one of the two directions of a connection.
type way struct {
	mu   sync.Mutex
	more *sync.Cond
	held []byte
	over error // given once what is held was read
}

func newWay() *way {
	w := &way{}
	w.more = sync.NewCond(&w.mu)
	return w
}

func (w *way) end(over error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.over = cmp.Or(w.over, over)
	w.more.Broadcast()
}

func (e *end) Read(p []byte) (int, error) {
	e.in.mu.Lock()
	defer e.in.mu.Unlock()
	for len(e.in.held) == 0 && e.in.over == nil {
		e.in.more.Wait()
	}
	if len(e.in.held) == 0 {
		return 0, e.in.over
	}
	n := copy(p, e.in.held)
	e.in.held = e.in.held[n:]
	return n, nil
}

func (e *end) Write(p []byte) (int, error) {
	e.out.mu.Lock()
	defer e.out.mu.Unlock()
	if e.out.over != nil {
		return 0, syscall.EPIPE
	}
	e.out.held = append(e.out.held, p...)
	e.out.more.Broadcast()
	return len(p), nil
}

func (e *end) Close() error {
	e.out.end(io.EOF)
	e.in.end(net.ErrClosed)
	return nil
}

func (e *end) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (e *end) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (e *end) SetDeadline(time.Time) error      { return nil }
func (e *end) SetReadDeadline(time.Time) error  { return nil }
func (e *end) SetWriteDeadline(time.Time) error { return nil }

// wire answers each connection as say does, whatever is asked on it.
func wire(t *testing.T, say func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = connection.Read(make([]byte, 1<<16)) // the request
				say(connection)
				_ = connection.Close()
			}()
		}
	}()
	return "http://" + listener.Addr().String()
}

func saying(words string) func(net.Conn) {
	return func(connection net.Conn) { _, _ = io.WriteString(connection, words) }
}

// thenReset is what a server does that says something and is gone.
func thenReset(words string) func(net.Conn) {
	return func(connection net.Conn) {
		_, _ = io.WriteString(connection, words)
		time.Sleep(50 * time.Millisecond) // what was said before is read before
		_ = connection.(*net.TCPConn).SetLinger(0)
	}
}

func TestARequestWithoutAnAnswerIsSaidAsPythonSaysIt(t *testing.T) {
	untrusted := httptest.NewUnstartedServer(http.NotFoundHandler())
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0) // which would say that it is not trusted
	untrusted.StartTLS()
	defer untrusted.Close()
	secured := func(say func(net.Conn)) string { return strings.Replace(wire(t, say), "http:", "https:", 1) }
	const begun = "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n{\"ok\": true"
	at := map[string]string{
		"nobody listens":              "http://127.0.0.1:1",
		"hung up in the handshake":    secured(saying("")),
		"no TLS where it is expected": secured(saying("HTTP/1.1 400 Bad Request\r\n\r\n")),
		"nor anything known":          secured(saying("+OK POP3 ready\r\n")),
		"a certificate of nobody's":   untrusted.URL,
		"a handshake refused":         secured(saying("\x15\x03\x03\x00\x02\x02\x28")),
		"hung up before an answer":    wire(t, saying("")),
		"reset before an answer":      wire(t, thenReset("")),
		"what is no HTTP":             wire(t, saying("+OK POP3 ready\r\n")),
		"half an answer":              wire(t, saying(begun)),
		"half an answer, then reset":  wire(t, thenReset(begun)),
		"an answer that is not zipped as it says": wire(t, saying(
			"HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\nContent-Length: 15\r\n\r\nno gzip, at all")),
	}
	inMemory := map[string]string{"a handshake with no answer": "https", "no answer in time": "http", "an answer that stops": "http"}
	reference.Each(t, "failures", func(c struct{ Case, Said string }) (wrong error) {
		asked := func(client *Client, takes time.Duration) error {
			started := time.Now()
			_, err := client.Session(t.Context())
			kind, _ := kindNamed(err)
			if kind != "CapitalError" || err.Error() != c.Said || takes > 0 && time.Since(started) != takes {
				return reference.Different(c.Case, fmt.Sprint(err, " after ", time.Since(started)), c.Said)
			}
			tellsNothing(t, fmt.Sprintf("%v %+v %#v", err, err, err))
			return nil
		}
		_, logger := newBook()
		scheme, silent := inMemory[c.Case]
		if !silent {
			return asked(NewClient(at[c.Case], NewLogin(key, email, password), logger), 0)
		}
		synctest.Test(t, func(t *testing.T) { // its patience takes no time there
			near, far := ends()
			defer func() { _ = far.Close() }()
			go func() {
				_, _ = far.Read(make([]byte, 1<<16)) // the request
				if c.Case == "an answer that stops" {
					saying(begun)(far)
				}
			}()
			client := NewClient(scheme+"://demo.example", NewLogin(key, email, password), logger)
			client.wire = ask.New(patience, keptFor, ask.Over(&http.Transport{
				DialContext: func(context.Context, string, string) (net.Conn, error) { return near, nil },
			}))
			wrong = asked(client, patience)
		})
		return wrong
	})
}

// watchful is a Capital.com that takes everything it is asked, and notes it.
type watchful struct {
	mu    sync.Mutex
	asked []string
}

func (w *watchful) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, r.Method+" "+r.URL.Path)
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Cst": {"c"}, "X-Security-Token": {"t"}}, Body: io.NopCloser(strings.NewReader("{}")), Request: r,
	}, nil
}

func TestWhateverIsAskedOfItTheClientSendsNothingThatTrades(t *testing.T) {
	_, logger := newBook()
	capitalCom := &watchful{}
	client := reaching(capitalCom, logger)
	for _, epic := range []string{"US100", "../positions", "US100/../../positions", "x", "", "US100?a=b", "US100#a"} {
		_, _ = client.Market(t.Context(), epic)
		_, _ = client.Minutes(t.Context(), epic, time.Now(), time.Now(), 10)
		_, _ = client.Markets(t.Context(), []string{epic})
		_, _ = client.Search(t.Context(), epic)
	}
	for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
		for _, path := range []string{"/api/v1/positions", "/api/v1/workingorders", "/api/v1/accounts", "/api/v1/accounts/preferences", "/api/v1/confirms/a"} {
			if _, err := client.send(t.Context(), method, path, "", map[string]string{}, nil); !errors.Is(err, ErrNotAllowed) {
				t.Errorf("%s %s: %v", method, path, err)
			}
			if _, err := client.get(t.Context(), path); !errors.Is(err, ErrNotAllowed) {
				t.Errorf("%s: %v", path, err)
			}
		}
	}
	_ = client.Ping(t.Context())
	_ = client.Close(t.Context())
	slices.Sort(capitalCom.asked)
	if asked := strings.Join(slices.Compact(capitalCom.asked), ", "); asked !=
		"DELETE /api/v1/session, GET /api/v1/markets, GET /api/v1/markets/US100, GET /api/v1/ping, GET /api/v1/prices/US100, POST /api/v1/session" {
		t.Errorf("it was asked %s", asked)
	}
}

func TestASessionPrintsNothingOfItsTokens(t *testing.T) {
	session := &Session{Stream: "wss://demo.example/connect", cst: "secret-cst", token: "secret-token"}
	for _, format := range []string{"%v", "%+v", "%s", "%#v"} {
		if said := fmt.Sprintf(format, session); said != "Session(wss://demo.example/connect)" {
			t.Errorf("%s: %s", format, said)
		}
	}
}

// Once a login is accepted, the waits after a refusal start again from the first.
func TestAnAcceptedLoginStartsTheWaitsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		refused := true
		_, logger := newBook()
		client := reaching(roundTrip(func(r *http.Request) (*http.Response, error) {
			answer := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: r}
			if refused {
				answer.StatusCode = 401
			} else {
				answer.Header.Set("CST", "cst-1")
				answer.Header.Set("X-SECURITY-TOKEN", "token-1")
			}
			return answer, nil
		}), logger)
		refusedThen := func(want time.Duration) {
			t.Helper()
			time.Sleep(client.retryIn() + time.Second)
			if _, err := client.Session(t.Context()); !errors.Is(err, ErrLoginRefused) || client.retryIn() != want {
				t.Errorf("%v: next try in %v, want %v", err, client.retryIn(), want)
			}
		}
		refusedThen(time.Minute)
		refusedThen(2 * time.Minute)
		refused = false
		time.Sleep(client.retryIn())
		session, err := client.Session(t.Context())
		if err != nil || client.retryIn() != 0 || client.Refusal() != "" {
			t.Fatalf("accepted: %v, %v, %q", err, client.retryIn(), client.Refusal())
		}
		client.forget(session)
		refused = true
		refusedThen(time.Minute)
	})
}
