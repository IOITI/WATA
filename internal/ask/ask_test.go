package ask

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// play answers one request as a faulty server does.
func play(t *testing.T, sent, then string, over <-chan struct{}) (port string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer func() { _ = listener.Close() }()
		line, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = line.Close() }()
		asked := make([]byte, 0, 4096)
		for !strings.Contains(string(asked), "\r\n\r\n") {
			part := make([]byte, 4096)
			n, err := line.Read(part)
			if err != nil {
				return
			}
			asked = append(asked, part[:n]...)
		}
		_, _ = line.Write([]byte(sent))
		switch then {
		case "silence":
			<-over
		case "reset":
			_ = line.(*net.TCPConn).SetLinger(0)
		}
	}()
	_, port, _ = net.SplitHostPort(listener.Addr().String())
	return port
}

func TestAServerThatFailsIsSaidAsPythonSaysIt(t *testing.T) {
	reference.Each(t, "faults", func(c struct {
		Name, Sent, Then, Body, Kind, Words string
		Status                              int
	}) error {
		over := make(chan struct{})
		defer close(over)
		port := play(t, c.Sent, c.Then, over)
		client := New(200*time.Millisecond, time.Second)
		defer client.Close()
		answer, err := client.Do(t.Context(), Request{Method: http.MethodGet, URL: "http://127.0.0.1:" + port + "/asked", Query: url.Values{"a": {"b c"}, "d": {"1"}}})
		status, body, kind := 0, "", ""
		if err == nil {
			status, body, err = answer.Status, string(answer.Body), answer.Refused()
		}
		if err != nil {
			kind = "HTTPStatusError"
			if lost := (*Unanswered)(nil); errors.As(err, &lost) {
				kind = lost.Kind
				if lost.Words == "" {
					err = errors.New("")
				}
			}
		}
		words := ""
		if err != nil {
			words = strings.ReplaceAll(err.Error(), port, "PORT")
		}
		c.Words, _, _ = strings.Cut(c.Words, ": bytearray") // the line that is none is not quoted
		got, want := fmt.Sprintf("%d %q %s: %s", status, body, kind, words), fmt.Sprintf("%d %q %s: %s", c.Status, c.Body, c.Kind, c.Words)
		if got != want {
			return reference.Different(c.Name, got, want)
		}
		return nil
	})
}

func TestAServerThatIsNotThere(t *testing.T) {
	nowhere := func(err error) *Client {
		client := New(20*time.Millisecond, time.Second)
		client.http.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			if err == nil {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return nil, err
		}
		return client
	}
	for want, client := range map[string]*Client{
		"ConnectError: All connection attempts failed":                  New(time.Second, time.Second),
		"ConnectError: [Errno -2] Name or service not known":            nowhere(&net.OpError{Op: "dial", Err: &net.DNSError{IsNotFound: true}}),
		"ConnectError: [Errno -3] Temporary failure in name resolution": nowhere(&net.OpError{Op: "dial", Err: &net.DNSError{IsTemporary: true}}),
		"ConnectTimeout: ": nowhere(nil),
		"ConnectError: [Errno 2] No such file or directory": Through("/nowhere/docker.sock", time.Second),
	} {
		_, err := client.Do(t.Context(), Request{Method: http.MethodGet, URL: "http://127.0.0.1:1/"})
		lost := (*Unanswered)(nil)
		if !errors.As(err, &lost) || lost.Kind+": "+lost.Words != want {
			t.Errorf("said %v, wanted %s", err, want)
		}
	}
	ended, end := context.WithCancel(t.Context())
	end()
	if _, err := New(time.Second, time.Second).Do(ended, Request{Method: http.MethodGet, URL: "http://127.0.0.1:1/"}); !errors.Is(err, context.Canceled) {
		t.Errorf("a request nobody waits for: %v", err)
	}
}

// otherwise is a way to servers that is not the network's.
type otherwise func(*http.Request) (*http.Response, error)

func (f otherwise) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEachRequestIsHeardAsPythonsWere(t *testing.T) {
	type step struct {
		Method, URL, JSON, Line, Sent string
		Query, Headers, Heard         map[string]string
		Gives                         []string
	}
	reference.Each(t, "requests", func(c struct {
		Cookies bool
		Steps   []step
	}) error {
		var wanted step
		var wrong error
		options := []Option{Over(otherwise(func(r *http.Request) (*http.Response, error) {
			heard := map[string]string{}
			for name, values := range r.Header {
				heard[name] = strings.Join(values, ", ")
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			got := fmt.Sprintln(r.Method, r.URL.RequestURI(), heard, string(body))
			if want := fmt.Sprintln(wanted.Line, wanted.Heard, wanted.Sent); wrong == nil && got != want {
				wrong = reference.Different(wanted.URL, got, want)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Set-Cookie": wanted.Gives}, Body: http.NoBody, Request: r}, nil
		}))}
		if c.Cookies {
			options = append(options, Cookies)
		}
		client := New(time.Second, time.Second, options...)
		for _, wanted = range c.Steps {
			query, body := url.Values{}, any(nil)
			for name, value := range wanted.Query {
				query.Set(name, value)
			}
			if wanted.JSON != "null" {
				var err error
				if body, err = pyjson.UnmarshalString(wanted.JSON); err != nil {
					return err
				}
			}
			if _, err := client.Do(t.Context(), Request{Method: wanted.Method, URL: wanted.URL, Query: query, Headers: wanted.Headers, JSON: body}); err != nil {
				return err
			}
		}
		return wrong
	})
}

func TestEachPartOfAnAnswerIsWaitedForOnItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const within, almost = 10 * time.Second, 9 * time.Second
		client := New(within, time.Second, Over(&http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			time.Sleep(almost)
			near, far := net.Pipe()
			go func() {
				defer func() { _ = far.Close() }()
				if _, err := far.Read(make([]byte, 1<<16)); err != nil {
					return
				}
				for _, part := range []string{"HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\n", "1", "2", "3"} {
					time.Sleep(almost)
					_, _ = io.WriteString(far, part)
				}
			}()
			return near, nil
		}}))
		defer client.Close()
		began := time.Now()
		answer, err := client.Do(t.Context(), Request{Method: http.MethodGet, URL: "http://demo.example/"})
		if err != nil || string(answer.Body) != "123" || time.Since(began) != 5*almost {
			t.Errorf("%+v, %v after %v", answer, err, time.Since(began))
		}
	})
}

func TestAServerGoneSinceItAnsweredIsNotThere(t *testing.T) {
	near, far := net.Pipe()
	go func() {
		asked := make([]byte, 1<<16)
		_, _ = far.Read(asked)
		_, _ = io.WriteString(far, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
		_, _ = far.Read(asked) // the next request, which is sent as the connection closes
		_ = far.Close()
	}()
	dialled := 0
	client := New(time.Second, time.Minute, Over(&http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		if dialled++; dialled > 1 {
			return nil, &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}
		}
		return near, nil
	}}))
	for _, want := range []string{"<nil>", "All connection attempts failed"} {
		if _, err := client.Do(t.Context(), Request{Method: http.MethodGet, URL: "http://demo.example/"}); fmt.Sprint(err) != want {
			t.Errorf("said %v, wanted %s", err, want)
		}
	}
	if dialled != 2 {
		t.Errorf("%d connections", dialled)
	}
}

func TestAHandshakeHasItsOwnTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		near, far := net.Pipe()
		defer func() { _ = far.Close() }() // the transport goes on with a handshake nobody waits for
		client := New(10*time.Second, time.Second, Over(&http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			time.Sleep(9 * time.Second)
			go func() { _, _ = io.Copy(io.Discard, far) }() // and never a word
			return near, nil
		}}))
		began := time.Now()
		_, err := client.Do(t.Context(), Request{Method: http.MethodGet, URL: "https://demo.example/"})
		lost := (*Unanswered)(nil)
		if !errors.As(err, &lost) || lost.Kind != "ConnectTimeout" || time.Since(began) != 19*time.Second {
			t.Errorf("%v after %v", err, time.Since(began))
		}
	})
}

func TestAServerThatLeftWhileAConnectionToItWasKept(t *testing.T) {
	client := New(time.Second, 8*time.Second)
	for range 40 { // the client sees the kept connection closed as it asks, or before: both are met
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		if _, err := client.Do(t.Context(), Request{Method: http.MethodGet, URL: server.URL}); err != nil {
			t.Fatal(err)
		}
		server.Close()
		if _, err := client.Do(t.Context(), Request{Method: http.MethodGet, URL: server.URL}); fmt.Sprint(err) != "All connection attempts failed" {
			t.Fatalf("a server gone is said %v", err)
		}
	}
}

func TestAServerAtASocketIsAskedOnce(t *testing.T) {
	folder, err := os.MkdirTemp("", "wata") // of its own: a socket's path has some hundred characters at most
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	listener, err := net.Listen("unix", filepath.Join(folder, "s"))
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) > 1 {
			panic(http.ErrAbortHandler) // the connection closed without a word
		}
		_, _ = fmt.Fprintf(w, "%s %s of %s", r.Method, r.URL, r.Host)
	})}
	defer server.Close()
	go func() { _ = server.Serve(listener) }()
	client := Through(filepath.Join(folder, "s"), time.Second)
	defer client.Close()
	ask := Request{Method: http.MethodGet, URL: "http://docker/_ping"}
	if answer, err := client.Do(t.Context(), ask); err != nil || string(answer.Body) != "GET /_ping of docker" {
		t.Errorf("asked at a socket: %v %v", answer, err)
	}
	if _, err := client.Do(t.Context(), ask); fmt.Sprint(err) != "Server disconnected without sending a response." || asked.Load() != 2 {
		t.Errorf("a server that closes without a word is said %v, asked %d times", err, asked.Load())
	}
}

func TestWhatIsSent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(body)
		user, password, _ := r.BasicAuth()
		_, _ = fmt.Fprintf(w, `{"said": "%s %s %s %s:%s %s"}`, r.Method, r.URL, r.Header.Get("Content-Type"), user, password, strings.ReplaceAll(string(body), `"`, `'`))
	}))
	defer server.Close()
	client := New(time.Second, time.Second)
	defer client.Close()
	answer, err := client.Do(t.Context(), Request{
		Method: http.MethodPost, URL: server.URL + "/a", Query: url.Values{"b": {"c+d"}}, JSON: pyjson.Obj("é", 1.0), User: "wata", Password: "p:q",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"said": "POST /a?b=c%2Bd application/json wata:p:q {'\u00e9': 1.0}"}`; string(answer.Body) != want {
		t.Errorf("sent %s, wanted %s", answer.Body, want)
	}
}

func TestAnAddressIsSaidAsPythonSaysIt(t *testing.T) {
	reference.Each(t, "addresses", func(c struct {
		Address, Shown string
		Query          map[string]string
	}) error {
		asked := Request{Method: http.MethodGet, URL: c.Address, Query: url.Values{}}
		for key, value := range c.Query {
			asked.Query.Set(key, value)
		}
		made, err := asked.made(t.Context())
		if err != nil {
			return err
		}
		if got := shown(*made.URL); got != c.Shown {
			return reference.Different(c.Address, got, c.Shown)
		}
		return nil
	})
}
