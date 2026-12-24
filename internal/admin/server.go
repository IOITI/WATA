package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// routed is a part of the console that answers requests.
type routed interface{ Routes(doors operator.Doors) }

// newServer puts the console's parts behind its doors, and the console's own pages after them.
func newServer(desk *operator.Desk, parts []routed, interfaceIn string, log *slog.Logger) http.Handler {
	_, handler := serving(desk, parts, interfaceIn, log)
	return handler
}

// serving is the console's server, and what answers in front of it.
func serving(desk *operator.Desk, parts []routed, interfaceIn string, log *slog.Logger) (*web.Server, http.Handler) {
	server := web.NewServer(log, func(err error) *web.Refusal { return refusalOf(err, log) })
	server.Get("/api/healthz", func(*http.Request, *struct{}) (any, error) {
		// The sign-in page asks for a one-time code when there is a second factor. Nothing else is said to a visitor.
		return pyjson.Obj("service", "admin", "totp", desk.Credentials.SecondFactor()), nil
	})
	doors := desk.Doors(server)
	for _, part := range parts {
		part.Routes(doors)
	}
	if pages := openPages(interfaceIn); pages != nil {
		server.Get("/assets/{path:path}", pages.asset)
		server.Get("/{path:path}", pages.page)
	} else {
		log.Warn("Admin interface not built (" + interfaceIn + "/index.html is missing): serving the API only")
	}
	return server, web.Compressed(guarded(named(server)), streamed)
}

// streamed are the requests answered by a stream: of events, asked for as such, or the MCP endpoint's.
func streamed(r *http.Request) bool {
	return r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") || strings.Contains(r.Header.Get("Accept"), "text/event-stream")
}

// named refuses the paths that no file can have.
func named(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.ContainsRune(r.URL.Path, 0) {
			web.Refuse(http.StatusNotFound, "Not found").ServeHTTP(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})
}

// refusalOf is how an error of the console's parts is answered, nil for one that is a fault of ours.
func refusalOf(err error, log *slog.Logger) *web.Refusal {
	if errors.Is(err, store.ErrUnknown) {
		// The agent's store says which in its error; a request is answered without it.
		return web.Refuse(http.StatusNotFound, "No such conversation")
	}
	if refused, is := errors.AsType[*refuse.Error](err); is {
		switch refused.Kind {
		case refuse.Invalid:
			return web.Refuse(http.StatusUnprocessableEntity, refused.Said)
		case refuse.NotPossible:
			return web.Refuse(http.StatusConflict, refused.Said)
		case refuse.NotFound:
			return web.Refuse(http.StatusNotFound, refused.Said)
		case refuse.Unavailable:
			log.Warn("Upstream service unavailable: " + refused.Said)
			return web.Refuse(http.StatusBadGateway, fmt.Sprintf("Service unavailable (%s)", refused.Said))
		}
	}
	if postgres.Failed(err) || errors.Is(err, context.Canceled) { // the second is a reader who left
		return web.Refuse(http.StatusServiceUnavailable, "The database is unavailable")
	}
	return nil
}
