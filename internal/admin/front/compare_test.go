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

// A difference is said once the Python says its answer again, then and a minute later: not when it moves, nor when it
// answers no more.
func TestADifferenceIsConfirmedByThePython(t *testing.T) {
	one, two := `{"signals": 1}`, `{"signals": 2}`
	for name, c := range map[string]struct {
		then                     []string // what the Python answers next, "" for a refusal
		same, different, dropped int64
	}{
		"said again":                {[]string{one, one, one, one}, 0, 1, 0},
		"the Go was only late":      {[]string{two}, 1, 0, 0},
		"it moves":                  {[]string{`{"signals": 3}`, `{"signals": 4}`}, 0, 0, 1},
		"refused since":             {[]string{""}, 0, 0, 1},
		"refused at the end":        {[]string{one, ""}, 0, 0, 1},
		"the same a minute later":   {[]string{one, one, two}, 1, 0, 0},
		"refused a minute later":    {[]string{one, one, ""}, 0, 0, 1},
		"it moves a minute later":   {[]string{one, one, one, `{"signals": 3}`}, 0, 0, 1},
		"another answer that parts": {[]string{one, one, `{"signals": 3}`, `{"signals": 3}`}, 0, 1, 0},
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
			for _, one := range made.late {
				if of := made.found.reads["/api/journal"]; of.waiting != 1 || of.asked != 0 {
					t.Errorf("said before it is confirmed: %+v", of)
				}
				made.atLast(t.Context(), python.Listener.Addr().String(), one)
			}
			if of := made.found.reads["/api/journal"]; of == nil || of.same != c.same || of.different != c.different || of.dropped != c.dropped {
				t.Errorf("%+v", of)
			}
			if int64(len(made.found.parted)) != c.different || asks != len(c.then) {
				t.Errorf("%d differences written, the Python asked %d times more", len(made.found.parted), asks)
			}
		})
	}
}

// What parted is compared again once a minute is over, or let go when the console stops before.
func TestWhatPartedIsComparedAgainAMinuteLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		made := &comparing{look: steady{`{"signals": 2}`}, queue: make(chan asked, waiting), log: slog.New(slog.DiscardHandler)}
		made.found = openFindings(t.TempDir(), time.Now, made.log)
		for _, path := range []string{"/api/journal", "/api/exits"} {
			made.late = append(made.late, asked{read: read{path: path}, target: path, header: http.Header{}, due: time.Now().Add(oneRead)})
			made.found.wait(path, 1)
			time.Sleep(time.Minute)
		}
		made.late[1].due = time.Now().Add(oneRead)
		ctx, stop := context.WithCancel(t.Context())
		done := made.work(ctx, "127.0.0.1:9") // which answers no more
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if len(made.late) != 1 || made.found.reads["/api/journal"].dropped != 1 || made.found.reads["/api/exits"].dropped != 0 {
			t.Errorf("%d wait: %+v, %+v", len(made.late), made.found.reads["/api/journal"], made.found.reads["/api/exits"])
		}
		stop()
		<-done
		for path, of := range made.found.reads {
			if of.waiting != 0 || of.dropped != 1 {
				t.Errorf("%s: %+v", path, of)
			}
		}
	})
}

func answered(body string) *answer {
	given := &answer{started: time.Now()}
	given.body.WriteString(body)
	return given
}
