package web

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestABigAnswerIsCompressedForWhoeverTakesIt(t *testing.T) {
	big, small := strings.Repeat("a day of prices, ", 1000), strings.Repeat("x", compressFrom-1)
	answers := Compressed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/whole":
			(&Content{Status: http.StatusAccepted, Type: "text/plain", Body: []byte(big)}).ServeHTTP(w, r)
		case "/small":
			(&Content{Type: "text/plain", Body: []byte(small)}).ServeHTTP(w, r)
		case "/pieces": // as a file is written
			w.Header().Set("Content-Length", strconv.Itoa(len(big)))
			for piece := range strings.SplitSeq(big, ",") {
				_, _ = fmt.Fprint(w, piece, ",")
			}
		case "/nothing":
			w.WriteHeader(http.StatusNoContent)
		case "/zipped":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = io.WriteString(w, big)
		}
	}), func(*http.Request) bool { return false })
	for _, c := range []struct {
		path, takes, want string
	}{
		{"/whole", "gzip, br", "202 gzip Accept-Encoding known"},
		{"/whole", "br", "202  Accept-Encoding known"},
		{"/small", "gzip", "200   known"},
		{"/pieces", "gzip", "200 gzip Accept-Encoding "},
		{"/nothing", "gzip", "204   "},
		{"/zipped", "gzip", "200 gzip  "},
	} {
		r := httptest.NewRequest(http.MethodGet, c.path, nil)
		r.Header.Set("Accept-Encoding", c.takes)
		w := httptest.NewRecorder()
		answers.ServeHTTP(w, r)
		known := ""
		if length := w.Header().Get("Content-Length"); length == strconv.Itoa(w.Body.Len()) {
			known = "known"
		} else if length != "" {
			known = "said wrong"
		}
		if got := fmt.Sprint(w.Code, " ", w.Header().Get("Content-Encoding"), " ", w.Header().Get("Vary"), " ", known); got != c.want {
			t.Errorf("%s for %s: %q, wanted %q", c.path, c.takes, got, c.want)
		}
		if c.path == "/nothing" || c.path == "/zipped" {
			continue
		}
		var read io.Reader = w.Body
		if w.Header().Get("Content-Encoding") != "" {
			read, _ = gzip.NewReader(w.Body)
		}
		if text, err := io.ReadAll(read); err != nil || !strings.HasPrefix(big, strings.TrimSuffix(string(text), ",")) && string(text) != small {
			t.Errorf("%s for %s: %d bytes read back, %v", c.path, c.takes, len(text), err)
		}
	}
}

func TestAStreamIsSentAsItComesUntilItMayNotGoOn(t *testing.T) {
	next, ended, allowed := make(chan Event, 1), make(chan struct{}), make(chan bool, 1)
	allowed <- true
	may := true
	server := httptest.NewServer(Compressed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		(&Events[Event]{Retry: 5 * time.Second, First: Event{"connected", &pyjson.Object{}}, Next: next, Said: func(e Event) Event { return e }, Done: func() { close(ended) }, May: func() bool {
			select {
			case may = <-allowed:
			default:
			}
			return may
		}}).ServeHTTP(w, r)
	}), func(*http.Request) bool { return false }))
	defer server.Close()
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	r.Header.Set("Accept-Encoding", "gzip")
	answer, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	read := func(want string) {
		t.Helper()
		got := make([]byte, len(want))
		if _, err := io.ReadFull(answer.Body, got); err != nil || string(got) != want {
			t.Fatalf("read %q (%v), wanted %q", got, err, want)
		}
	}
	read("retry: 5000\n\nevent: connected\ndata: {}\n\n")
	next <- Event{"position_opened", pyjson.Obj("id", 1)}
	read("event: position_opened\ndata: {\"id\":1}\n\n")
	allowed <- false
	next <- Event{"seen", &pyjson.Object{}}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream goes on for a session that has ended")
	}
	if got := answer.Header.Get("Content-Type") + " " + answer.Header.Get("X-Accel-Buffering") + answer.Header.Get("Content-Encoding"); got != "text/event-stream; charset=utf-8 no" {
		t.Errorf("the stream is said %q", got)
	}
}
