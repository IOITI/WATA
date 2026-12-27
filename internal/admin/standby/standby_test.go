package standby

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAServerThatWaitsShowsTheConsoleOfTheLeader(t *testing.T) {
	t.Parallel()
	folder, err := os.MkdirTemp("", "ws")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	at := filepath.Join(folder, "leader.sock")
	own := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "own") })
	console := New(at, own, func(*http.Request) string { return "203.0.113.9" }, slog.New(slog.DiscardHandler))
	console.every = 100 * time.Millisecond
	go console.Keep(t.Context())
	browser := httptest.NewServer(console)
	defer browser.Close()
	asks := func(path string) *http.Response {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, browser.URL+path, strings.NewReader("sent"))
		if err != nil {
			t.Fatal(err)
		}
		r.Host = "srv2.example.com"
		r.Header.Set("Origin", "https://srv2.example.com")
		r.Header.Set("X-Forwarded-For", "198.51.100.1") // what a browser makes up
		answer, err := browser.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return answer
	}
	get := func(path string) (status int, cookie, body string) {
		answer := asks(path)
		defer answer.Body.Close()
		text, _ := io.ReadAll(answer.Body)
		return answer.StatusCode, answer.Header.Get("Set-Cookie"), string(text)
	}
	if _, _, body := get("/"); body != "own" {
		t.Errorf("%q", body)
	}

	socket, err := new(net.ListenConfig).Listen(t.Context(), "unix", at)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	var looks atomic.Int64
	mux.HandleFunc("GET /api/healthz", func(http.ResponseWriter, *http.Request) { looks.Add(1) })
	mux.HandleFunc("POST /cut", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	mux.HandleFunc("POST /{$}", func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "s", Path: "/"}) //nolint:gosec // a test's
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, strings.Join([]string{"leader's", r.Host, r.RemoteAddr, r.Header.Get("X-Forwarded-For"), r.Header.Get("Origin"), string(sent)}, "|"))
	})
	mux.HandleFunc("POST /events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: 1\n")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	leader := &http.Server{Handler: Led(mux), ReadHeaderTimeout: time.Second}
	go func() { _ = leader.Serve(socket) }()

	var status int
	var cookie, body string
	for end := time.Now().Add(15 * time.Second); body == "" || body == "own"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the leader's console is not found")
		}
		status, cookie, body = get("/")
	}
	if body != "leader's|srv2.example.com|203.0.113.9:0||https://srv2.example.com|sent" || status != http.StatusTeapot || cookie == "" {
		t.Errorf("%d %q", status, body)
	}
	stream := asks("/events")
	defer stream.Body.Close()
	if line, _ := bufio.NewReader(stream.Body).ReadString('\n'); line != "data: 1\n" {
		t.Errorf("a stream does not come as it goes: %q", line)
	}
	_ = stream.Body.Close() // the leader ends without it

	// A request that is cut is one that has no answer. The pages stay the leader's, where the operator is signed in.
	if status, _, _ := get("/cut"); status != http.StatusBadGateway {
		t.Errorf("%d", status)
	}
	for last := looks.Load(); looks.Load() < last+2; time.Sleep(10 * time.Millisecond) {
		if _, _, body := get("/"); !strings.HasPrefix(body, "leader's") {
			t.Fatalf("%q after one request that was cut", body)
		}
	}

	_ = leader.Close()
	if status, _, _ := get("/"); status != http.StatusBadGateway {
		t.Errorf("%d", status)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, _, body := get("/"); body == "own" {
			break
		} else if time.Now().After(end) {
			t.Fatalf("%q once the leader is gone", body)
		}
	}
}
