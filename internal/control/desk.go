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
	console.Get("/services", d.all)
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

func (d *desk) all(r *http.Request, _ *struct{}) (any, error) {
	return d.states(r.Context())
}

// states is what the console is told of each container.
func (d *desk) states(ctx context.Context) (*pyjson.Object, error) {
	found := make([]*pyjson.Object, len(services))
	for i, s := range services {
		container, err := d.docker.look(ctx, s)
		found[i] = s.said(container)
		if refused, is := errors.AsType[refusal](err); is {
			found[i] = pyjson.Obj("service", s.id, "container", s.container, "state", "unknown", "detail", refused.Error())
		} else if err != nil {
			return nil, err
		}
		d.mu.Lock()
		found[i].Set("restarting", slices.Contains(d.underWay, s.id))
		found[i].Set("last_restart", d.last[s.id])
		d.mu.Unlock()
	}
	return pyjson.Obj("services", found), nil
}

// restart begins a restart, and answers before it is done: that takes the time that the container has to stop in.
func (d *desk) restart(whole context.Context, id string) (any, error) {
	s, known := named(id)
	if !known {
		return nil, web.Refuse(http.StatusNotFound, id+" is not one of WATA's services")
	}
	now := d.now()
	if err := d.mayRestart(s, now); err != nil {
		return nil, err
	}
	container, err := d.docker.look(whole, s)
	if refused, is := errors.AsType[refusal](err); is {
		return nil, web.Refuse(http.StatusServiceUnavailable, "Docker could not be asked: "+refused.Error())
	}
	switch {
	case err != nil:
		return nil, err
	case container == nil:
		return nil, web.Refuse(http.StatusNotFound, s.container+" is not created: its compose profile is off")
	case !s.isWatas(container):
		return nil, web.Refuse(http.StatusConflict, s.container+" is not the container of WATA's compose file")
	}
	requested := moment()
	d.mu.Lock()
	// Two restarts asked at one moment may both have come here: Docker is not asked under the lock.
	d.past[s.id] = append(d.past[s.id], now)
	d.past[s.id] = d.past[s.id][max(len(d.past[s.id])-othersAnHour, 0):]
	if !slices.Contains(d.underWay, s.id) {
		d.underWay = append(d.underWay, s.id)
	}
	d.mu.Unlock()
	d.log.Info(fmt.Sprintf("Restart of %s asked", s.container))
	go d.carryOut(whole, s, requested)
	return pyjson.Obj("service", s.id, "container", s.container, "requested_at", requested), nil
}

// mayRestart refuses a restart while another is under way, and one that comes too soon after the last.
func (d *desk) mayRestart(s service, now time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.underWay) > 0 {
		return web.Refuse(http.StatusConflict, strings.Join(d.underWay, ", ")+" is being restarted: one at a time")
	}
	if wait := s.wait(d.past[s.id], now); wait > 0 {
		return web.Refuse(http.StatusTooManyRequests, fmt.Sprintf("%s was restarted lately: again in %d s", s.id, wait)).Saying("Retry-After", strconv.Itoa(wait))
	}
	return nil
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
	defer d.mu.Unlock()
	d.last[s.id] = outcome
	d.underWay = slices.DeleteFunc(d.underWay, func(id string) bool { return id == s.id })
}

// wordsOf is what an error says, which is nothing at all for a Docker that never answers.
func wordsOf(err error) string {
	if silent, is := errors.AsType[*ask.Unanswered](err); is {
		return silent.Words
	}
	return err.Error()
}

func moment() string { return pytime.ISO(pytime.Now()) }
