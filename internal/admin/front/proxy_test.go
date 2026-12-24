package front

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// front is the proxy before a server of the test's, its caller the address of the connection unless a test says.
func front(t *testing.T, python http.HandlerFunc, caller func(*http.Request) string) *httptest.Server {
	t.Helper()
	behind := httptest.NewServer(python)
	t.Cleanup(behind.Close)
	if caller == nil {
		caller = remoteOf
	}
	made := &comparing{queue: make(chan asked, 1), log: slog.New(slog.DiscardHandler)}
	proxy := passing(behind.Listener.Addr().String(), caller, made.log)
	served := httptest.NewServer(proxy)
	t.Cleanup(served.Close)
	return served
}

// said sends a request written by hand and reads the answer.
func said(t *testing.T, server *httptest.Server, request string) *http.Response {
	t.Helper()
	to, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = to.Close() })
	_ = to.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.WriteString(to, request); err != nil {
		t.Fatal(err)
	}
	got, err := http.ReadResponse(bufio.NewReader(to), nil)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestARequestGoesAsItCame(t *testing.T) {
	var got *http.Request
	var body []byte
	server := front(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}, func(*http.Request) string { return "203.0.113.7" })

	_ = said(t, server, "PUT /api/a%2Fb/%7e|[x]?q=a%20b&bad=%zz&;x HTTP/1.1\r\nHost: admin.example:8443\r\nContent-Length: 3\r\n"+
		"X-Forwarded-For: 198.51.100.1\r\nX-Forwarded-For: 198.51.100.2\r\nX-Forwarded-Proto: https\r\nX-Forwarded-Host: h\r\n"+
		"Forwarded: for=1\r\nCookie: a=1; b=2\r\nConnection: X-Forwarded-For\r\nX-Other: 1\r\nX-Other: 2\r\n\r\nabc").Body.Close()

	if got.RequestURI != "/api/a%2Fb/%7e|[x]?q=a%20b&bad=%zz&;x" || got.Method != "PUT" || got.Host != "admin.example:8443" || string(body) != "abc" {
		t.Errorf("%s %s %s %q", got.Method, got.RequestURI, got.Host, body)
	}
	if said := got.Header["X-Forwarded-For"]; len(said) != 1 || said[0] != "203.0.113.7" {
		t.Errorf("who calls: %v", said)
	}
	if _, is := got.Header["X-Forwarded-Proto"]; is {
		t.Error("the scheme was handed on")
	}
	for name, want := range map[string]string{"X-Forwarded-Host": "h", "Forwarded": "for=1", "Cookie": "a=1; b=2", "X-Other": "1,2"} {
		if have := strings.Join(got.Header[name], ","); have != want {
			t.Errorf("%s: %q", name, have)
		}
	}
	if _, is := got.Header["User-Agent"]; is {
		t.Errorf("an agent was added: %v", got.Header)
	}
	if _, is := got.Header["Accept-Encoding"]; is {
		t.Errorf("an encoding was asked: %v", got.Header)
	}
}

func TestAnAnswerComesAsItWasGiven(t *testing.T) {
	var zipped bytes.Buffer
	writer := gzip.NewWriter(&zipped)
	_, _ = writer.Write([]byte(strings.Repeat("a", 5000)))
	_ = writer.Close()
	server := front(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Set-Cookie", "a=1; Path=/")
		w.Header().Set("Date", "Mon, 02 Jan 2006 15:04:05 GMT")
		w.Header()["Content-Type"] = nil
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write(zipped.Bytes())
	}, nil)
	got := said(t, server, "GET / HTTP/1.1\r\nHost: a\r\n\r\n")
	defer func() { _ = got.Body.Close() }()
	body, _ := io.ReadAll(got.Body)
	if got.StatusCode != http.StatusTeapot || !bytes.Equal(body, zipped.Bytes()) {
		t.Errorf("%d, %d bytes", got.StatusCode, len(body))
	}
	if got.Header.Get("Date") != "Mon, 02 Jan 2006 15:04:05 GMT" || got.Header.Get("Set-Cookie") != "a=1; Path=/" || got.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("%v", got.Header)
	}
}

func TestAStreamGoesAsItComesAndBothWays(t *testing.T) {
	left := make(chan struct{})
	server := front(t, func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).EnableFullDuplex()
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		lines := bufio.NewReader(r.Body)
		for {
			line, err := lines.ReadString('\n')
			if err != nil {
				break
			}
			_, _ = io.WriteString(w, "data: "+line)
			_ = http.NewResponseController(w).Flush()
		}
		<-r.Context().Done()
		close(left)
	}, nil)
	to, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = to.SetDeadline(time.Now().Add(20 * time.Second))
	_, _ = io.WriteString(to, "POST /mcp HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n")
	got, err := http.ReadResponse(bufio.NewReader(to), nil) // the head comes before a byte of the body
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = got.Body.Close() }()
	events := bufio.NewReader(got.Body)
	for _, word := range []string{"one\n", "two\n"} {
		_, _ = io.WriteString(to, "4\r\n"+word+"\r\n")
		if line, err := events.ReadString('\n'); err != nil || line != "data: "+word {
			t.Fatalf("%q %v", line, err)
		}
	}
	_ = to.Close()
	select {
	case <-left:
	case <-time.After(20 * time.Second):
		t.Error("the Python did not hear that the browser left")
	}
}

func TestThePythonNotThere(t *testing.T) {
	made := httptest.NewServer(passing("127.0.0.1:9", remoteOf, slog.New(slog.DiscardHandler)))
	defer made.Close()
	got, err := http.Get(made.URL + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	_ = got.Body.Close()
	if got.StatusCode != http.StatusBadGateway {
		t.Error(got.StatusCode)
	}
}
