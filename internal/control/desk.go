package control

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// desk says to the console what each container is doing, and restarts the one it asks.
type desk struct {
	docker *docker
	token  string
	log    *slog.Logger
	now    func() time.Time

	mu       sync.Mutex
	past     map[string][]time.Time    // the restarts of each service that were asked lately
	last     map[string]*pyjson.Object // how its last one went
	underWay []string
}

func newDesk(docker *docker, token string, log *slog.Logger) *desk {
	return &desk{docker: docker, token: token, log: log, now: time.Now, past: map[string][]time.Time{}, last: map[string]*pyjson.Object{}}
}

// handler answers each request, and says in faults what it could not answer. A restart goes on once it is answered, and
// when whoever asked it is gone: it lasts as long as whole does, which is the program.
func (d *desk) handler(whole context.Context, faults *slog.Logger) http.Handler {
	server := web.NewServer(faults, nil)
	server.Get("/health", func(*http.Request, *struct{}) (any, error) { return pyjson.Obj("ok", true), nil })
	console := server.Behind(d.fromTheConsole)
	console.Get("/services", func(r *http.Request, _ *struct{}) (any, error) { return d.states(r.Context()), nil })
	console.Post("/services/{service}/restart", func(_ *http.Request, in *struct {
		Service string `path:"service"`
	}) (any, error) {
		return d.restart(whole, in.Service)
	}, http.StatusAccepted)
	return server
}

func (d *desk) fromTheConsole(r *http.Request) error {
	given, _ := web.Header(r, "Authorization")
	if subtle.ConstantTimeCompare([]byte(given), []byte("Bearer "+d.token)) != 1 {
		return web.Refuse(http.StatusUnauthorized, "Not authorised")
	}
	return nil
}

// states is what the console is told of each container. Those of a Docker that does not answer are unknown, with why: once
// one was asked of it in vain, the others are not, each of which would be waited for as long.
func (d *desk) states(ctx context.Context) *pyjson.Object {
	found := make([]*pyjson.Object, len(services))
	var silent error
	for i, s := range services {
		var container *pyjson.Object
		err := silent
		if silent == nil {
			container, err = d.docker.look(ctx, s)
		}
		found[i] = s.said(container)
		if err != nil {
			found[i] = pyjson.Obj("service", s.id, "container", s.container, "state", "unknown", "detail", wordsOf(err))
			if _, is := errors.AsType[*ask.Unanswered](err); is {
				silent = err
			}
		}
		d.mu.Lock()
		found[i].Set("restarting", slices.Contains(d.underWay, s.id))
		found[i].Set("last_restart", d.last[s.id])
		d.mu.Unlock()
	}
	return pyjson.Obj("services", found)
}

// restart begins a restart, and answers before it is done: that takes the time that the container has to stop in.
func (d *desk) restart(whole context.Context, id string) (any, error) {
	s, known := named(id)
	if !known {
		return nil, web.Refuse(http.StatusNotFound, id+" is not one of WATA's services")
	}
	now := d.now()
	if err := d.begin(s, now); err != nil {
		return nil, err
	}
	if err := d.mayBeAsked(whole, s); err != nil {
		d.end(s)
		return nil, err
	}
	requested := moment()
	d.mu.Lock()
	d.past[s.id] = append(d.past[s.id], now)
	d.past[s.id] = d.past[s.id][max(len(d.past[s.id])-othersAnHour, 0):]
	d.mu.Unlock()
	d.log.Info(fmt.Sprintf("Restart of %s asked", s.container))
	go d.carryOut(whole, s, requested)
	return pyjson.Obj("service", s.id, "container", s.container, "requested_at", requested), nil
}

// mayBeAsked refuses the restart of what is not a container of WATA's, or that Docker says nothing of.
func (d *desk) mayBeAsked(ctx context.Context, s service) error {
	container, err := d.docker.look(ctx, s)
	switch {
	case err != nil:
		return web.Refuse(http.StatusServiceUnavailable, "Docker could not be asked: "+wordsOf(err))
	case container == nil:
		return web.Refuse(http.StatusNotFound, s.container+" is not created: its compose profile is off")
	case !s.isWatas(container):
		return web.Refuse(http.StatusConflict, s.container+" is not the container of WATA's compose file")
	}
	return nil
}

// begin takes the turn of a restart, before Docker is asked anything: of two asked at one moment, the second is refused. One
// that comes too soon after the last is too.
func (d *desk) begin(s service, now time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.underWay) > 0 {
		return web.Refuse(http.StatusConflict, strings.Join(d.underWay, ", ")+" is being restarted: one at a time")
	}
	if wait := s.wait(d.past[s.id], now); wait > 0 {
		return web.Refuse(http.StatusTooManyRequests, fmt.Sprintf("%s was restarted lately: again in %d s", s.id, wait)).Saying("Retry-After", strconv.Itoa(wait))
	}
	d.underWay = append(d.underWay, s.id)
	return nil
}

// end gives its turn back.
func (d *desk) end(s service) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.underWay = slices.DeleteFunc(d.underWay, func(id string) bool { return id == s.id })
}

// carryOut restarts a container, and keeps how it went. Nothing is said of a restart that this service leaves in the
// middle as it stops: Docker goes on with it.
func (d *desk) carryOut(whole context.Context, s service, requested string) {
	err := fault.Try(func() error { return d.docker.restart(whole, s) })
	if whole.Err() != nil {
		return
	}
	outcome := pyjson.Obj("requested_at", requested, "done_at", moment(), "ok", err == nil, "detail", nil)
	if err != nil {
		outcome.Set("detail", wordsOf(err))
		d.log.Error(fmt.Sprintf("Could not restart %s: %s", s.container, wordsOf(err)))
	} else {
		d.log.Info("Restarted " + s.container)
	}
	d.mu.Lock()
	d.last[s.id] = outcome
	d.mu.Unlock()
	d.end(s)
}

// wordsOf is what an error says, to the console and in the log.
func wordsOf(err error) string {
	silent, is := errors.AsType[*ask.Unanswered](err)
	switch {
	case !is:
		return err.Error()
	case silent.Words == "":
		return "Docker did not answer (" + silent.Kind + ")"
	}
	return "Docker did not answer (" + silent.Kind + "): " + silent.Words
}

func moment() string { return pytime.ISO(pytime.Now()) }
