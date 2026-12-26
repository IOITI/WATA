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
	go console.Keep(t.Context())
	browser := httptest.NewServer(console)
	defer browser.Close()
	get := func(path string) (*http.Response, string) {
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
		if path == "/events" {
			return answer, ""
		}
		defer answer.Body.Close()
		text, _ := io.ReadAll(answer.Body)
		return answer, string(text)
	}
	if _, body := get("/"); body != "own" {
		t.Errorf("%q", body)
	}

	socket, err := new(net.ListenConfig).Listen(t.Context(), "unix", at)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/healthz", func(http.ResponseWriter, *http.Request) {})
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

	var answer *http.Response
	var body string
	for end := time.Now().Add(15 * time.Second); body == "" || body == "own"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the leader's console is not found")
		}
		answer, body = get("/")
	}
	if body != "leader's|srv2.example.com|203.0.113.9:0||https://srv2.example.com|sent" || answer.StatusCode != http.StatusTeapot || answer.Header.Get("Set-Cookie") == "" {
		t.Errorf("%d %q", answer.StatusCode, body)
	}
	stream, _ := get("/events")
	if line, _ := bufio.NewReader(stream.Body).ReadString('\n'); line != "data: 1\n" {
		t.Errorf("a stream does not come as it goes: %q", line)
	}
	_ = stream.Body.Close()

	_ = leader.Close()
	if answer, _ := get("/"); answer.StatusCode != http.StatusBadGateway {
		t.Errorf("%d", answer.StatusCode)
	}
	if _, body := get("/"); body != "own" {
		t.Errorf("%q once the leader is gone", body)
	}
}
