package admin

import (
	"context"
	"errors"
	"net/http"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
)

// Looking is the console that only shows what is there, for the front to compare the Python's answers with: none of its
// work goes on, its database connections refuse to write, it keeps nothing in the folders and asks no other service.
type Looking struct {
	console *console
	handler http.Handler
	reads   []string
	token   string // the session it asks itself with
}

// Look makes it. Its log must be its own: the console's is the Python's while it stands behind the front.
func Look(c *config.Config, log *logging.Log) (*Looking, error) {
	settings, err := SettingsFrom(c)
	if err != nil {
		return nil, err
	}
	made, err := build(c, settings, log, true)
	if err != nil {
		return nil, err
	}
	server, handler := serving(made.desk, made.parts, "", log.Logger)
	return &Looking{console: made, handler: handler, reads: server.Reads()}, nil
}

// Reads are the paths its GETs are answered at.
func (l *Looking) Reads() []string { return l.reads }

// Listen is where the console listens, by the configuration.
func (l *Looking) Listen() string { return l.console.Listen }

// Caller is the address a request comes from, by what the Python console goes by.
func (l *Looking) Caller(r *http.Request) string { return l.console.desk.Proxies.Address(r) }

// Follow keeps the addresses of the proxies that are believed, until ctx is done.
func (l *Looking) Follow(ctx context.Context) { l.console.desk.Proxies.Follow(ctx) }

// Answer answers a request as the signed-in operator would be. One at a time.
func (l *Looking) Answer(w http.ResponseWriter, r *http.Request) {
	l.console.desk.Stand(r, &l.token)
	l.handler.ServeHTTP(w, r)
}

// Close closes what it opened.
func (l *Looking) Close() { l.console.close() }

// nothingAsked is the way out of a console that only looks: there is none.
type nothingAsked struct{}

func (nothingAsked) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("the console that only looks asks no service")
}

// asking is how the console's clients of other services reach them.
func (c *console) asking() []ask.Option {
	if c.looking {
		return []ask.Option{ask.Over(nothingAsked{})}
	}
	return nil
}
