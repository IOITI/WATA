package saxo

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/reference"
)

// scriptedConnection is what a server does with a connection: what it sends for each request, a byte a character, then what
// it does to the connection.
type scriptedConnection struct {
	Sent []string `json:"sent"`
	Then string   `json:"then"` // closes, resets, waits
}

// scriptedServer does one of them after the other.
type scriptedServer struct {
	net.Listener
	secure bool
	script []scriptedConnection
	opened atomic.Int64
	over   chan struct{}
}

func (s *scriptedServer) serve() {
	for {
		connection, err := s.Accept()
		if err != nil {
			return
		}
		n := s.opened.Add(1)
		if n > int64(len(s.script)) {
			connection.Close()
			continue
		}
		go s.do(connection, s.script[n-1])
	}
}

func (s *scriptedServer) do(connection net.Conn, script scriptedConnection) {
	defer connection.Close()
	from := bufio.NewReader(connection)
	if s.secure {
		if _, err := io.CopyN(io.Discard, from, 24); err != nil {
			return
		}
	}
	for _, answer := range script.Sent {
		if hear(from, s.secure) != nil {
			return
		}
		sent := make([]byte, 0, len(answer))
		for _, r := range answer {
			sent = append(sent, byte(r))
		}
		if _, err := connection.Write(sent); err != nil {
			return
		}
	}
	switch script.Then {
	case "waits":
		<-s.over
	case "resets":
		time.Sleep(50 * time.Millisecond) // what was sent is read first
		if secure, is := connection.(*tls.Conn); is {
			connection = secure.NetConn()
		}
		_ = connection.(*net.TCPConn).SetLinger(0)
		connection.Close()
	}
}

// hear reads a request without a body, to the end of its headers.
func hear(from *bufio.Reader, secure bool) error {
	if !secure {
		request, err := http.ReadRequest(from)
		if err == nil {
			request.Body.Close()
		}
		return err
	}
	for {
		head := make([]byte, 9) // of a frame of HTTP/2: its length, its kind, 1 for headers
		if _, err := io.ReadFull(from, head); err != nil {
			return err
		}
		if _, err := io.CopyN(io.Discard, from, int64(head[0])<<16|int64(head[1])<<8|int64(head[2])); err != nil {
			return err
		}
		if head[3] == 1 {
			return nil
		}
	}
}

// ofLibrary is what the client WATA's Python had said of a request that failed, with its kind.
func ofLibrary(err error) string {
	refusal, silence := (*Refusal)(nil), (*ask.Unanswered)(nil)
	switch {
	case err == nil:
		return ""
	case errors.As(err, &silence):
		return silence.Kind + ": " + silence.Words
	case errors.As(err, &refusal):
		text := fmt.Sprintf("OpenAPIError: HTTP error: %d, reason: %s", refusal.Status, refusal.Reason)
		if refusal.Body != "" {
			text += ", errorcontent: " + refusal.Body
		}
		return text
	}
	return err.Error()
}

// otherwise are the two things httpx failed a request for and this package does not, an order maybe. Both are of HTTP/2.
var otherwise = map[string][][2]string{
	// It found out that the server had closed a connection left without a request by the next one, which failed: this one goes
	// on another connection.
	"gone, then another": {{"", "{}"}, {"", `{"a": 1}`}},
	// It gave up a request under way once the server said it would take no more, though the server went on to answer it.
	"goodbye, and the answer": {{"", `{"a": 1}`}, {"", `{"a": 1}`}},
}

// done are the answers that say a request was done otherwise than Python wanted it said, which it took for a failure.
var done = map[string][2]string{"201": {"", "{}"}, "202": {"", "null"}, "204": {"", "null"}}

func TestARequestOnAConnectionThatEndsInEveryWay(t *testing.T) {
	trusted := httptest.NewTLSServer(nil)
	t.Cleanup(trusted.Close)
	authorities := x509.NewCertPool()
	authorities.AddCert(trusted.Certificate())

	type question struct {
		Name        string               `json:"name"`
		Secure      bool                 `json:"secure"`
		Connections []scriptedConnection `json:"connections"`
		Results     [][2]string          `json:"results"`
		Opened      int64                `json:"opened"`
	}
	ask := func(t *testing.T, q question) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		place := "http://" + listener.Addr().String()
		if q.Secure {
			listener = tls.NewListener(listener, &tls.Config{Certificates: trusted.TLS.Certificates, NextProtos: []string{"h2"}})
			place = strings.Replace(place, "http:", "https:", 1)
		}
		server := &scriptedServer{Listener: listener, secure: q.Secure, script: q.Connections, over: make(chan struct{})}
		go server.serve()
		defer listener.Close()
		defer close(server.over)

		log, _ := newLines()
		c := NewClient(Options{Environment: Environment{Name: "live", API: place + "/"}, Tokens: always("t"), Log: log})
		c.wire.patience, c.wire.trusted = time.Second, &tls.Config{RootCAs: authorities}
		defer c.Close()
		if results := otherwise[q.Name]; q.Secure && results != nil {
			q.Results, q.Opened = results, 2
		}
		if result, is := done[q.Name]; is {
			for i := range q.Results {
				q.Results[i] = result
			}
		}
		results := make([][2]string, len(q.Results))
		for i := range results {
			if i > 0 {
				time.Sleep(50 * time.Millisecond) // the end of its connection is heard
			}
			answer, err := c.exchange(t.Context(), request{method: http.MethodGet, path: "openapi/port/v1/accounts/me"})
			if results[i][0] = ofLibrary(err); err == nil {
				results[i][1] = written(answer)
			}
			for _, kind := range []string{"JSONDecodeError: ", "UnicodeDecodeError: ", "ValueError: "} {
				q.Results[i][0] = strings.TrimPrefix(q.Results[i][0], kind) // which nobody reads
			}
		}
		if !slices.Equal(results, q.Results) {
			t.Error(reference.Different("", results, q.Results))
		}
		if opened := server.opened.Load(); opened != q.Opened {
			t.Error(reference.Different("connections", opened, q.Opened))
		}
	}
	reference.Each(t, "cuts", func(q question) error {
		t.Run(q.Name, func(t *testing.T) {
			t.Parallel()
			ask(t, q)
		})
		return nil
	})
}

func TestWhatGoesWithEachRequest(t *testing.T) {
	type question struct {
		Call    string      `json:"call"`
		Secure  bool        `json:"secure"`
		Cookie  string      `json:"cookie"` // that of the answer to the request before
		Headers [][2]string `json:"headers"`
	}
	reference.Each(t, "headers", func(q question) error {
		heard := make(chan [][2]string, 2)
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			all := [][2]string{}
			if r.ProtoMajor == 1 {
				all = append(all, [2]string{"host", "SAXO"})
			}
			if q.Call == "authorise" {
				all = append(all, [2]string{":request", r.Method + " " + r.RequestURI + " " + r.Proto})
			}
			for name, values := range r.Header {
				for _, value := range values {
					if name == "X-Request-Id" {
						value = "an id"
					}
					all = append(all, [2]string{strings.ToLower(name), value})
				}
			}
			slices.SortFunc(all, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
			if q.Cookie != "" {
				w.Header().Set("Set-Cookie", q.Cookie)
			}
			heard <- all
		}))
		if q.Secure {
			server.EnableHTTP2 = true
			server.StartTLS()
		} else {
			server.Start()
		}
		defer server.Close()
		log, _ := newLines()
		c := NewClient(Options{Environment: Environment{API: server.URL + "/", Stream: server.URL + "/"}, Tokens: always("a.token"), Log: log})
		defer c.Close()
		if q.Secure {
			c.wire.trusted = &tls.Config{RootCAs: x509.NewCertPool()}
			c.wire.trusted.RootCAs.AddCert(server.Certificate())
		}
		switch {
		case q.Call == "authorise":
			_ = c.Authorise(t.Context(), "ctx-1", "a.token")
		case q.Cookie != "":
			_, _ = calls[q.Call](t.Context(), c, "3f1c")
			<-heard
			fallthrough
		default:
			_, _ = calls[q.Call](t.Context(), c, "3f1c")
		}
		if got := <-heard; !slices.Equal(got, q.Headers) {
			return reference.Different(q.Call+" "+q.Cookie, got, q.Headers)
		}
		return nil
	})
}

// overHTTP2 serves a handler over HTTP/2, and gives a client of it with the number of connections made to it.
func overHTTP2(t *testing.T, handler http.HandlerFunc) (*Client, *atomic.Int64) {
	opened := &atomic.Int64{}
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	log, _ := newLines()
	c := NewClient(Options{Environment: Environment{API: server.URL + "/"}, Tokens: always("t"), Log: log})
	t.Cleanup(c.Close)
	c.wire.trusted = &tls.Config{RootCAs: x509.NewCertPool()}
	c.wire.trusted.RootCAs.AddCert(server.Certificate())
	return c, opened
}

func TestRequestsShareAConnectionOfHTTP2(t *testing.T) {
	meeting := make(chan struct{})
	waiting := atomic.Int64{}
	c, opened := overHTTP2(t, func(w http.ResponseWriter, r *http.Request) {
		if waiting.Add(1) == 20 {
			close(meeting)
		}
		<-meeting // each waits for all of them
		_, _ = io.WriteString(w, oneAccount)
	})
	var asking sync.WaitGroup
	for range 20 {
		asking.Go(func() {
			if _, err := c.Accounts(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	asking.Wait()
	if opened.Load() != 1 {
		t.Errorf("%d connections were opened", opened.Load())
	}
}

// A connection on which nothing comes may be dead: all that is under way on it is lost at once, whenever it left.
func TestASilentConnectionIsGivenUpWhole(t *testing.T) {
	silent := atomic.Bool{}
	silent.Store(true)
	c, opened := overHTTP2(t, func(w http.ResponseWriter, r *http.Request) {
		if silent.Load() {
			<-r.Context().Done()
			return
		}
		_, _ = io.WriteString(w, oneAccount)
	})
	c.wire.patience = 600 * time.Millisecond
	var asking sync.WaitGroup
	for _, after := range []time.Duration{0, c.wire.patience / 2} {
		asking.Go(func() {
			time.Sleep(after)
			began := time.Now()
			_, err := c.Accounts(t.Context())
			if silence := (*ask.Unanswered)(nil); !errors.As(err, &silence) || silence.Kind != "ReadTimeout" {
				t.Errorf("gave %v", err)
			}
			if after > 0 && time.Since(began) >= c.wire.patience {
				t.Errorf("one that left later was lost after %v", time.Since(began))
			}
		})
	}
	asking.Wait()
	silent.Store(false)
	if _, err := c.Accounts(t.Context()); err != nil || opened.Load() != 2 {
		t.Errorf("the next one gave %v, on connection %d", err, opened.Load())
	}
}

// What comes on a connection for one request says that it is alive, to the others too.
func TestAConnectionThatIsHeardIsKept(t *testing.T) {
	c, opened := overHTTP2(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			time.Sleep(900 * time.Millisecond)
			w.WriteHeader(http.StatusAccepted)
			return
		}
		_, _ = io.WriteString(w, oneAccount)
	})
	c.wire.patience = 600 * time.Millisecond
	slow := make(chan error)
	go func() { slow <- c.TakeFullTrading(t.Context()) }()
	time.Sleep(400 * time.Millisecond)
	if _, err := c.Accounts(t.Context()); err != nil {
		t.Error(err)
	}
	if err := <-slow; err != nil || opened.Load() != 1 {
		t.Errorf("the slow one gave %v, on connection %d", err, opened.Load())
	}
}

// The answer to one request does not end the watch over the others under way: a connection that then falls silent is given up,
// its patience after the last thing that came.
func TestAConnectionThatFallsSilentIsGivenUp(t *testing.T) {
	c, _ := overHTTP2(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			<-r.Context().Done()
			return
		}
		_, _ = io.WriteString(w, oneAccount)
	})
	c.wire.patience = 600 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	began, lost := time.Now(), make(chan error)
	go func() { lost <- c.TakeFullTrading(ctx) }()
	time.Sleep(300 * time.Millisecond)
	if _, err := c.Accounts(ctx); err != nil {
		t.Error(err)
	}
	err, silence := <-lost, (*ask.Unanswered)(nil)
	if !errors.As(err, &silence) || silence.Kind != "ReadTimeout" || time.Since(began) < 900*time.Millisecond {
		t.Errorf("gave %v after %v", err, time.Since(began))
	}
}

// Whoever asks may stop waiting before the request leaves. The place kept for it on a connection is free again: an answer
// due for ever would have the connection given up as silent later, with the order it carries then.
func TestARequestThatNeverLeavesTakesNoPlace(t *testing.T) {
	asked := atomic.Int64{}
	c, opened := overHTTP2(t, func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = io.WriteString(w, oneAccount)
	})
	c.wire.patience = 200 * time.Millisecond
	if _, err := c.Accounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	gone, leave := context.WithCancel(t.Context())
	leave()
	for range 5 {
		if _, err := c.wire.send(gone, http.MethodPost, c.environment.API, http.Header{}, nil, nil); !errors.Is(err, context.Canceled) {
			t.Errorf("gave %v", err)
		}
	}
	time.Sleep(2 * c.wire.patience)
	if _, err := c.Accounts(t.Context()); err != nil || opened.Load() != 1 || asked.Load() != 2 {
		t.Errorf("the next one gave %v, on connection %d; %d requests came", err, opened.Load(), asked.Load())
	}
}

func TestWhatCannotBeReached(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	go func() {
		for {
			connection, err := taken.Accept()
			if err != nil {
				return
			}
			connection.Close()
		}
	}()
	log, _ := newLines()
	for address, want := range map[string]string{
		"http://127.0.0.1:1/":                    "All connection attempts failed",
		"https://" + taken.Addr().String() + "/": "",
	} {
		c := NewClient(Options{Environment: Environment{API: address}, Tokens: always("t"), Log: log})
		_, err := c.Accounts(t.Context())
		if silence := (*ask.Unanswered)(nil); !errors.As(err, &silence) || silence.Kind != "ConnectError" || silence.Words != want {
			t.Errorf("%s gave %v", address, err)
		}
	}
	// What a resolver, or a machine that does not answer, makes of it.
	for want, err := range map[string]error{
		"ConnectError: [Errno -2] Name or service not known":            &net.DNSError{Err: "no such host", IsNotFound: true},
		"ConnectError: [Errno -3] Temporary failure in name resolution": &net.DNSError{Err: "server misbehaving", IsTemporary: true},
		"ConnectTimeout: ": &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded},
	} {
		if got := unreached(fmt.Errorf("dialling: %w", err)); got.Kind+": "+got.Words != want {
			t.Errorf("%v is %s: %s", err, got.Kind, got.Words)
		}
	}
}
