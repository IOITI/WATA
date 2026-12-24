package front

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// console is a Go console whose first answer faults.
type console struct {
	asked  int
	closed bool
}

func (c *console) Caller(r *http.Request) string { return remoteOf(r) }
func (c *console) Follow(context.Context)        { panic("the proxies") }
func (c *console) Close()                        { c.closed = true; panic("closing") }

func (c *console) Answer(w http.ResponseWriter, _ *http.Request) {
	if c.asked++; c.asked == 1 {
		panic("a nil followed")
	}
	_, _ = io.WriteString(w, `{"signals": 2}`)
}

// Whatever faults in the comparing, the Python's answers go on, and the next is compared.
func TestAFaultInTheComparingCostsOneComparison(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		look := &console{}
		made := &comparing{look: look, queue: make(chan asked, waiting), log: slog.New(slog.DiscardHandler)}
		made.found = openFindings(t.TempDir(), time.Now, made.log)
		ctx, stop := context.WithCancel(t.Context())
		done := made.work(ctx, "127.0.0.1:9")
		for range 2 {
			request := httptest.NewRequest(http.MethodGet, "/api/journal", nil)
			made.line(read{path: "/api/journal"}, request, answered(`{"signals": 2}`))
			synctest.Wait()
		}
		stop()
		<-done
		if of := made.found.reads["/api/journal"]; look.asked != 2 || of == nil || of.asked != 1 || of.same != 1 || !look.closed {
			t.Errorf("asked %d times, closed %t: %+v", look.asked, look.closed, made.found.reads["/api/journal"])
		}
	})
}

// steady is a Go console that answers one thing.
type steady struct{ says string }

func (s steady) Caller(r *http.Request) string                 { return remoteOf(r) }
func (s steady) Follow(context.Context)                        {}
func (s steady) Close()                                        {}
func (s steady) Answer(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, s.says) }

// A difference is said once the Python says its answer again: not when it moves, nor when it answers no more.
func TestADifferenceIsConfirmedByThePython(t *testing.T) {
	for name, c := range map[string]struct {
		then                     []string // what the Python answers next, "" for a refusal
		same, different, dropped int64
	}{
		"said again":           {[]string{`{"signals": 1}`, `{"signals": 1}`}, 0, 1, 0},
		"the Go was only late": {[]string{`{"signals": 2}`}, 1, 0, 0},
		"it moves":             {[]string{`{"signals": 3}`, `{"signals": 4}`}, 0, 0, 1},
		"refused since":        {[]string{""}, 0, 0, 1},
		"refused at the end":   {[]string{`{"signals": 1}`, ""}, 0, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			asks := 0
			python := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				says := c.then[asks]
				if asks++; says == "" {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
				_, _ = io.WriteString(w, says)
			}))
			defer python.Close()
			made := &comparing{look: steady{`{"signals": 2}`}, queue: make(chan asked, waiting), log: slog.New(slog.DiscardHandler)}
			made.found = openFindings(t.TempDir(), time.Now, made.log)
			made.line(read{path: "/api/journal"}, httptest.NewRequest(http.MethodGet, "/api/journal", nil), answered(`{"signals": 1}`))
			made.compare(t.Context(), python.Listener.Addr().String(), <-made.queue)
			if of := made.found.reads["/api/journal"]; of == nil || of.same != c.same || of.different != c.different || of.dropped != c.dropped {
				t.Errorf("%+v", of)
			}
			if int64(len(made.found.parted)) != c.different || asks != len(c.then) {
				t.Errorf("%d differences written, the Python asked %d times more", len(made.found.parted), asks)
			}
		})
	}
}

func answered(body string) *answer {
	given := &answer{started: time.Now()}
	given.body.WriteString(body)
	return given
}
