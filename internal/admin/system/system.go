// Package system is what the console shows of WATA as it runs: its health, the signals and the turbos it holds now, what
// happens as it does, the services' logs and what the operator did.
package system

import (
	"cmp"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/events"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/services"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the system's.
type Pages struct {
	Desk     *operator.Desk
	Health   *health.Health
	Services *services.Services
	Hub      *events.Hub
	Logs     logs.Folder
	Secrets  *logging.Secrets
	Failures *logs.Failures
	Indices  []string // those the trader takes, in the configuration's order
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/signals", p.signals)
	doors.SignedIn.Get("/api/system/health", p.health)
	doors.SignedIn.Post("/api/client-errors", p.failed, http.StatusNoContent)
	doors.SignedIn.Get("/api/watchlist", p.watchlist)
	doors.SignedIn.Get("/api/execution-timing", p.timings)
	doors.SignedIn.Get("/api/audit", p.audit)
	doors.SignedIn.Get("/api/events", p.events)
	doors.SignedIn.Get("/api/logs", p.logs)
	doors.SignedIn.Get("/api/logs/{service}", p.log)
}

type nothing struct{}

// signals are those the web server holds, the last one stored first, with where it takes them from.
func (p *Pages) signals(r *http.Request, _ *nothing) (any, error) {
	signals, err := p.Services.LatestSignals(r.Context())
	if err != nil {
		return nil, err
	}
	webhook, _ := p.Services.WebhookState(r.Context())
	slices.SortStableFunc(signals, func(a, b *pyjson.Object) int {
		first, _ := pyjson.Number(a.Get("seq"))
		second, _ := pyjson.Number(b.Get("seq"))
		return cmp.Compare(second, first)
	})
	return pyjson.Obj("items", signals, "webhook", webhook), nil
}

func (p *Pages) health(r *http.Request, _ *nothing) (any, error) {
	return p.Health.Object(p.Health.Look(r.Context()))
}

func (p *Pages) failed(_ *http.Request, in *struct {
	Body logs.Failure `body:"json"`
},
) (any, error) {
	p.Failures.Record(&in.Body)
	return nil, nil
}

// watchlist is the turbo the trader would buy now, for each index it takes and each direction.
func (p *Pages) watchlist(r *http.Request, _ *nothing) (any, error) {
	if !p.Services.WatchlistOn {
		return pyjson.Obj("enabled", false, "items", []any{}), nil
	}
	var asking sync.WaitGroup
	items, errs := make([]*pyjson.Object, len(p.Indices)*len(p.Services.Directions)), make([]error, len(p.Indices)*len(p.Services.Directions))
	for i, index := range p.Indices {
		for j, direction := range p.Services.Directions {
			asking.Go(func() {
				at := i*len(p.Services.Directions) + j
				errs[at] = fault.Try(func() error {
					best, err := p.Services.WatchlistBest(r.Context(), index, direction)
					items[at] = bought(index, direction, best)
					return err
				})
			})
		}
	}
	asking.Wait()
	if failed := slices.IndexFunc(errs, func(err error) bool { return err != nil }); failed >= 0 {
		return pyjson.Obj("enabled", true, "items", []any{}, "error", errs[failed].Error()), nil
	}
	return pyjson.Obj("enabled", true, "items", items), nil
}

func bought(index, direction string, best *pyjson.Object) *pyjson.Object {
	item := pyjson.Obj("indice", index, "direction", direction, "available", best != nil)
	if best == nil {
		return item
	}
	turbo, _ := best.Get("selected_instrument").(*pyjson.Object)
	held, _ := best.Get("watchlist").(*pyjson.Object)
	for _, key := range []string{"description", "symbol", "currency", "latest_bid", "latest_ask"} {
		item.Set(key, turbo.Get(key))
	}
	return item.Set("price_updated_at", held.Get("price_last_updated_at")).
		Set("search_refreshed_at", held.Get("search_refreshed_at")).Set("stale", held.Get("stale"))
}

// timings are how long the trader took over each step of its last trades.
func (p *Pages) timings(_ *http.Request, in *struct {
	Days int64 `query:"days" default:"30" ge:"1" le:"365"`
},
) (any, error) {
	return p.Logs.Timings(pytime.DateOf(time.Now()), int(in.Days))
}

func (p *Pages) audit(_ *http.Request, in *struct {
	Limit int64 `query:"limit" default:"200" ge:"1" le:"1000"`
},
) (any, error) {
	entries, err := p.Desk.Trail.Read(int(in.Limit))
	return pyjson.Obj("items", entries), err
}

// events tells an open page what happens as it does, for as long as its session lasts.
func (p *Pages) events(r *http.Request, _ *nothing) (any, error) {
	happening, leave := p.Hub.Listen()
	return &web.Events[events.Event]{
		Retry: 5 * time.Second,
		First: web.Event{Kind: "connected", Data: &pyjson.Object{}},
		Next:  happening,
		Said:  func(e events.Event) web.Event { return web.Event{Kind: e.Kind, Data: e.Object()} },
		May:   func() bool { return p.Desk.StillSignedIn(r) },
		Done:  leave,
	}, nil
}

func (p *Pages) logs(*http.Request, *nothing) (any, error) {
	services := make([]*pyjson.Object, len(logs.Services))
	for i, service := range logs.Services {
		services[i] = pyjson.Obj("id", service.File, "name", service.Name)
	}
	return pyjson.Obj("services", services, "levels", logs.Levels), nil
}

func (p *Pages) log(_ *http.Request, in *struct {
	Service string  `path:"service"`
	Lines   int64   `query:"lines" default:"200" ge:"1" le:"2000"`
	Level   *string `query:"level" pattern:"^(DEBUG|INFO|WARNING|ERROR|CRITICAL)$"`
	Words   *string `query:"q" max_length:"200"`
},
) (any, error) {
	if !logs.Known(in.Service) {
		return nil, web.Refuse(http.StatusNotFound, "Unknown service")
	}
	asked := logs.Asked{Lines: int(in.Lines)}
	if in.Level != nil {
		asked.Level = *in.Level
	}
	if in.Words != nil {
		asked.Words = *in.Words
	}
	return p.Logs.Read(in.Service, asked, p.Secrets)
}
