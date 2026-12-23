package web

import (
	"bufio"
	"bytes"
	"context"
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
	if _, err := s.get(t, "/"); err == nil {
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
