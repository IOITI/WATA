package saxo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pytext"
)

// Saxo's limits (developer.saxo, Rate limiting): 120 requests a minute per session and service group ("Session"), one order
// a second per session ("SessionOrders"), and the app's requests of the day ("AppDay"). A refusal (429) says which ran out
// in its headers: an order refused for the order limit carries X-RateLimit-SessionOrders-*, and no Session-Reset.
const (
	ofOrders  = "SessionOrders"
	ofSession = "Session"
	ofTheDay  = "AppDay"
)

const (
	// orderSpacing is a little over Saxo's second, so that two orders in a row are never refused.
	orderSpacing = 1050 * time.Millisecond
	// What a refusal is waited when no header says when its limit resets.
	orderRefusalWait   = time.Second
	sessionRefusalWait = time.Minute
	// requestsAMinute are left when an answer does not say.
	requestsAMinute = 120
	// At so many requests left or fewer, each waits a second.
	fewLeft = 10
)

var orderPath = regexp.MustCompile(`^openapi/trade/v[12]/orders(?:/([^/]+))?$`)

// isOrder says whether Saxo counts a request against its order a second: one that places, changes or cancels an order.
func isOrder(method, path string) bool {
	found := orderPath.FindStringSubmatch(path)
	return found != nil && found[1] != "precheck" &&
		(method == http.MethodPost || method == http.MethodPatch || method == http.MethodDelete)
}

// errUnsaid is that of a limit an answer says nothing of.
var errUnsaid = errors.New("the answer does not say")

// limitHeader is a number an answer gives of a limit: its Remaining requests, or the seconds to its Reset.
func limitHeader(headers http.Header, limit, what string) (int64, error) {
	values := headers.Values("X-RateLimit-" + limit + "-" + what)
	if len(values) == 0 {
		return 0, errUnsaid
	}
	text := strings.Join(values, ", ")
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, errors.New("invalid literal for int() with base 10: " + pytext.Repr(text))
	}
	return n, nil
}

// seconds is a wait of n seconds, one at least.
func seconds(n int64) time.Duration {
	return time.Duration(min(max(n, 1), int64(math.MaxInt64/time.Second))) * time.Second
}

// waitAfter says how long to wait after Saxo's 429 before asking once more: the reset of the limit that ran out, about a
// second for the order limit. It is not worth asking again when that is the app's limit of the day.
//
// Until v0.48.0 an order refused for the order limit waited 60 s, the default for a missing Session-Reset: a sale a minute
// late.
func waitAfter(headers http.Header, ordering bool) (wait time.Duration, again bool) {
	for _, limit := range [...]string{ofOrders, ofSession, ofTheDay} {
		if left, err := limitHeader(headers, limit, "Remaining"); err != nil || left > 0 {
			continue
		}
		if limit == ofTheDay {
			return 0, false
		}
		return resetOf(headers, limit), true
	}
	if ordering {
		return resetOf(headers, ofOrders), true
	}
	return resetOf(headers, ofSession), true
}

func resetOf(headers http.Header, limit string) time.Duration {
	reset, err := limitHeader(headers, limit, "Reset")
	switch {
	case err == nil:
		return seconds(reset)
	case limit == ofOrders:
		return orderRefusalWait
	}
	return sessionRefusalWait
}

// turn is held by one goroutine at a time, whose wait ends with its context.
type turn chan struct{}

func (t turn) take(ctx context.Context) error {
	select {
	case t <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t turn) give() { <-t }

// pacer spaces the orders, since Saxo refuses a second one within a second of the session's last. A position sold while
// another is (the monitor sells three at a time), or the other side sold right after a purchase, waits under a second
// instead of being refused. They leave in the order they were asked in.
//
// The services share one session at Saxo: two of them ordering in the same second can still be refused, and wait as
// waitAfter says.
type pacer struct {
	mu   sync.Mutex
	line chan struct{} // closed once the last one in line has left, or waits no longer
	last time.Time     // when one last left: for the first in line alone
}

// wait returns when the next order may leave, and marks it as leaving.
func (p *pacer) wait(ctx context.Context) error {
	p.mu.Lock()
	ahead, gone := p.line, make(chan struct{})
	p.line = gone
	p.mu.Unlock()
	InLine(ctx)
	if ahead != nil {
		select {
		case <-ahead:
		case <-ctx.Done():
			go func() { // those behind it wait for the one ahead all the same
				<-ahead
				close(gone)
			}()
			return ctx.Err()
		}
	}
	defer close(gone)
	if !p.last.IsZero() {
		if left := orderSpacing - time.Since(p.last); left > 0 {
			if err := pause.For(ctx, left); err != nil {
				return err
			}
		}
	}
	p.last = time.Now()
	return nil
}

type inLine struct{}

// WhenInLine gives a context under which an order calls then once it has its place in the line of orders (as httptrace
// does of a request's moments): one asked from there on leaves after it.
func WhenInLine(ctx context.Context, then func()) context.Context {
	return context.WithValue(ctx, inLine{}, then)
}

// InLine says that an order has its place in line, to whoever asked to know: for what stands in for Saxo.
func InLine(ctx context.Context) {
	if then, is := ctx.Value(inLine{}).(func()); is {
		then()
	}
}

// limiter slows the requests down as the minute's run out, as the last answer says.
type limiter struct {
	turn turn
	log  *slog.Logger

	mu          sync.Mutex
	left, reset int64
}

// note keeps what an answer says of the minute's requests. What cannot be read of it is said, and nothing more: the answer
// is there all the same, an order's maybe.
func (l *limiter) note(ctx context.Context, headers http.Header) {
	left, wrong := limitHeader(headers, ofSession, "Remaining")
	if errors.Is(wrong, errUnsaid) {
		left, wrong = requestsAMinute, nil
	}
	reset, unread := limitHeader(headers, ofSession, "Reset")
	if errors.Is(unread, errUnsaid) {
		unread = nil // that of an answer before is not it: 0 stands for the least there is to wait
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if wrong == nil {
		l.left = left
	}
	if unread == nil {
		l.reset = reset
	}
	if err := cmp.Or(wrong, unread); err != nil {
		l.log.WarnContext(ctx, fmt.Sprintf("Saxo's limit of the minute cannot be read: %v", err))
	}
}

// wait returns when a request may leave. Each that waits looks again when its turn comes: what is left changes with
// Saxo's next answer alone.
func (l *limiter) wait(ctx context.Context) error {
	if err := l.turn.take(ctx); err != nil {
		return err
	}
	defer l.turn.give()
	l.mu.Lock()
	left, reset := l.left, l.reset
	l.mu.Unlock()
	switch {
	case left <= 1:
		wait := seconds(reset)
		l.log.InfoContext(ctx, fmt.Sprintf("Rate limit near threshold. Waiting %d seconds", wait/time.Second))
		return pause.For(ctx, wait)
	case left <= fewLeft:
		l.log.InfoContext(ctx, fmt.Sprintf("Rate limit below %d (%d remaining). Adding 1s delay", fewLeft, left))
		return pause.For(ctx, time.Second)
	}
	return nil
}
