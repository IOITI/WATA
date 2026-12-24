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

func answered(body string) *answer {
	given := &answer{started: time.Now()}
	given.body.WriteString(body)
	return given
}
