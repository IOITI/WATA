package web

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// served is a server under way, stopped by stop.
type served struct {
	address string
	seen    *lines
	stop    context.CancelFunc
	ended   chan error
}

type lines struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *lines) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func serving(t *testing.T, grace time.Duration, handler http.HandlerFunc) *served {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	s := &served{address: "http://" + listener.Addr().String(), seen: &lines{}, stop: stop, ended: make(chan error, 1)}
	go func() {
		s.ended <- serve(ctx, listener, handler, Serving{
			Grace: grace, Seen: s.seen, Clean: func(line string) string { return strings.ReplaceAll(line, "hush", "***") }, Log: slog.New(slog.DiscardHandler),
		})
	}()
	t.Cleanup(stop)
	return s
}

func (s *served) get(t *testing.T, path string) (*http.Response, error) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.address+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	return http.DefaultClient.Do(request)
}

func TestTheRequestsInHandAreAnsweredAsTheServiceStops(t *testing.T) {
	asked, go_ := make(chan struct{}), make(chan struct{})
	s := serving(t, 0, func(w http.ResponseWriter, _ *http.Request) {
		close(asked)
		<-go_
		_, _ = w.Write([]byte("done"))
	})
	said := make(chan string, 1)
	go func() {
		answer, err := s.get(t, "/slow place?token=hush&q=a%20b")
		if err != nil {
			said <- err.Error()
			return
		}
		defer func() { _ = answer.Body.Close() }()
		body, _ := io.ReadAll(answer.Body)
		said <- string(body)
	}()
	<-asked
	s.stop()
	select {
	case err := <-s.ended:
		t.Fatalf("ended with a request in hand: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(go_)
	if got := <-said; got != "done" {
		t.Errorf("answered %q", got)
	}
	if err := <-s.ended; err != nil {
		t.Error(err)
	}
	if line := s.seen.String(); !strings.HasPrefix(line, "INFO:     127.0.0.1:") || !strings.HasSuffix(line, " - \"GET /slow%20place?token=***&q=a%20b HTTP/1.1\" 200 OK\n") {
		t.Errorf("said %q", line)
	}
	if answer, err := s.get(t, "/"); err == nil {
		_ = answer.Body.Close()
		t.Error("it still answers")
	}
}

func TestAStreamIsCutOffOnceItsTimeIsOver(t *testing.T) {
	left := make(chan struct{})
	s := serving(t, 50*time.Millisecond, func(w http.ResponseWriter, r *http.Request) {
		defer close(left)
		_, _ = w.Write([]byte("open\n"))
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	answer, err := s.get(t, "/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	if line, err := bufio.NewReader(answer.Body).ReadString('\n'); line != "open\n" || err != nil {
		t.Fatalf("%q %v", line, err)
	}
	s.stop()
	if err := <-s.ended; err != nil {
		t.Error(err)
	}
	select {
	case <-left:
	default:
		t.Error("the stream was still under way as the service ended")
	}
}

// Python answers a request whole though its browser has gone: what a page asked for is done, and written down.
func TestAnAnswerGoesOnThoughWhoAskedHasLeft(t *testing.T) {
	begun, over := make(chan struct{}), make(chan error, 1)
	pages := NewServer(slog.New(slog.DiscardHandler), nil)
	Group{server: pages}.Get("/slow", func(r *http.Request, _ *struct{}) (any, error) {
		close(begun)
		select {
		case <-r.Context().Done():
			over <- r.Context().Err()
		case <-time.After(300 * time.Millisecond):
			over <- nil
		}
		return "done", nil
	})
	server := serving(t, 0, pages.ServeHTTP)
	asking, leave := context.WithCancel(t.Context())
	go func() {
		request, _ := http.NewRequestWithContext(asking, http.MethodGet, server.address+"/slow", nil)
		if answer, err := http.DefaultClient.Do(request); err == nil {
			_ = answer.Body.Close()
		}
	}()
	<-begun
	leave()
	if err := <-over; err != nil {
		t.Errorf("the work under way was cut: %v", err)
	}
}

// Those in hand when the service stops have its grace, and no more.
func TestAnAnswerIsCutOffOnceTheServiceMayWaitNoLonger(t *testing.T) {
	begun, over := make(chan struct{}), make(chan error, 1)
	pages := NewServer(slog.New(slog.DiscardHandler), nil)
	Group{server: pages}.Get("/slow", func(r *http.Request, _ *struct{}) (any, error) {
		close(begun)
		<-r.Context().Done()
		over <- r.Context().Err()
		return "cut", nil
	})
	server := serving(t, 50*time.Millisecond, pages.ServeHTTP)
	go func() {
		if answer, err := http.Get(server.address + "/slow"); err == nil { //nolint:noctx // it ends with the server
			_ = answer.Body.Close()
		}
	}()
	<-begun
	server.stop()
	select {
	case err := <-over:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("it was cut by %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it was still answered long after its time")
	}
}
