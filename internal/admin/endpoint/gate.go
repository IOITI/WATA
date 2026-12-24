package endpoint

// The gate in front of the endpoint: what a request to /mcp has to get past before the protocol sees it.
//
//   - POST only: the endpoint answers in JSON, so nothing is ever held open.
//   - No Origin header at all: Claude Code sends none, and a browser always does on such a request, so a page (DNS
//     rebinding, a page of the VPN) is refused here.
//   - A throttle per client address, of its own: a misconfigured Claude locks itself out, never the operator's sign-in
//     from the same address.
//   - A bearer token of the operator's. Its 401 names no authorisation server: Claude Code then never starts an OAuth
//     flow.
//   - A few calls at once per token, the rest waiting their turn.

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/mcptokens"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const callsAtOnce = 4 // of one token

// Caller is who a request is answered for: a token's name, or agent:<conversation> for the AI agent. ID is the token's.
type Caller struct{ Name, ID, EndsAt string }

type calling struct{}

// WithCaller is a context that says who the tools are called for.
func WithCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, calling{}, caller)
}

// CallerOf is who the tools are called for; false when nobody was said.
func CallerOf(ctx context.Context) (Caller, bool) {
	caller, said := ctx.Value(calling{}).(Caller)
	return caller, said
}

// Tokens say who a presented token stands for.
type Tokens interface {
	Verify(ctx context.Context, presented string) (mcptokens.Caller, bool)
}

// Gate is what stands in front of the endpoint.
type Gate struct {
	Tokens  Tokens
	Address func(*http.Request) string // where a request comes from
	Paused  func() bool                // the operator's switch; nil for none
	Log     *slog.Logger
}

// Guard gives the handler of /mcp: what passes the gate reaches next.
func (g Gate) Guard(next http.Handler) http.Handler {
	throttle := &operator.Throttle{Most: 10, Lockout: 15 * time.Minute}
	var mu sync.Mutex
	turns := map[string]chan struct{}{}
	turnOf := func(token string) chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		if turns[token] == nil {
			turns[token] = make(chan struct{}, callsAtOnce)
		}
		return turns[token]
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			turnedAway(w, http.StatusMethodNotAllowed, "The MCP endpoint takes POST requests only")
			return
		}
		from := g.Address(r)
		if len(r.Header.Values("Origin")) > 0 {
			g.Log.Warn("MCP request with an Origin header refused, from " + from)
			turnedAway(w, http.StatusForbidden, "Requests from a web page are refused")
			return
		}
		if wait := throttle.Wait(from); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(wait))
			turnedAway(w, http.StatusTooManyRequests, "Too many refused tokens from this address")
			return
		}
		scheme, presented, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		var token mcptokens.Caller
		opened := false
		if pytext.Lower(scheme) == "bearer" {
			token, opened = g.Tokens.Verify(r.Context(), pytext.Strip(presented))
		}
		if !opened {
			throttle.Failed(from)
			g.Log.Warn("MCP request with no valid token refused, from " + from)
			w.Header().Set("WWW-Authenticate", `Bearer realm="wata"`)
			turnedAway(w, http.StatusUnauthorized, "A valid token is needed (watamcptoken on the server)")
			return
		}
		throttle.Succeeded(from)
		if g.Paused != nil && g.Paused() {
			turnedAway(w, http.StatusServiceUnavailable, "The operator has switched the MCP endpoint off")
			return
		}
		turn := turnOf(token.ID)
		select {
		case turn <- struct{}{}:
			defer func() { <-turn }()
		case <-r.Context().Done():
			return
		}
		next.ServeHTTP(w, r.WithContext(WithCaller(r.Context(), Caller{Name: token.Name, ID: token.ID, EndsAt: token.EndsAt})))
	})
}

func turnedAway(w http.ResponseWriter, status int, said string) {
	body := pyjson.MustMarshal(pyjson.Obj("error", said), pyjson.Style{})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
