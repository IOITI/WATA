package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	lookEvery   = 3 * time.Second
	healthEvery = 5 // looks: it asks every service
	lookWithin  = 20 * time.Second
	// tellEvery is how often a sale that Saxo goes on refusing is told: it is tried again each second.
	tellEvery = time.Minute
	decisions = 20 // read at each look, at most
)

// Sources are where the watcher looks: the same places as the pages.
type Sources struct {
	// OpenPositions are those held now, each with what Saxo refused of its sales (sell_refusals).
	OpenPositions func(ctx context.Context) ([]*pyjson.Object, error)
	// Position is one by its id, open or closed, nil when there is none.
	Position func(ctx context.Context, id string) (*pyjson.Object, error)
	// Decisions are the last signals the trader decided on, the newest first.
	Decisions func(ctx context.Context, most int) ([]*pyjson.Object, error)
	// Paused says whether new entries are.
	Paused func(ctx context.Context) (bool, error)
	Health func(ctx context.Context) []health.Entry
	Login  func(ctx context.Context) (health.Login, error)
}

// Watcher publishes what changed between two looks at WATA. Nothing pushes that to the admin. It only looks while someone
// listens, and is one goroutine's.
type Watcher struct {
	Hub     *Hub
	Sources Sources
	Log     *slog.Logger

	seen seen
}

// seen is what the last look found, each thing nil before the first one that could be made.
type seen struct {
	looks     int
	positions map[string]*pyjson.Object
	refused   map[string]told // by position still open
	decided   *string         // the newest signal decided on, "" when there was none
	paused    *bool
	services  map[string]health.Status
	doubted   map[string]bool // the services found in trouble, which the next look decides on
	login     *bool           // whether it needs an authorisation
}

// told is what was already said of the refused sales of a position.
type told struct {
	count int64
	at    time.Time
}

// Run looks until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		if w.Hub.Listened() {
			select {
			case <-time.After(lookEvery):
			case <-ctx.Done():
				return
			}
		} else {
			// Whoever listens next starts from what is true then, looked at at once.
			w.seen = seen{}
			if w.Hub.AwaitListener(ctx) != nil {
				return
			}
		}
		looking, cancel := context.WithTimeout(ctx, lookWithin)
		w.look(looking)
		if errors.Is(looking.Err(), context.DeadlineExceeded) {
			w.Log.Warn("Event watcher: a look at the system timed out")
		}
		cancel()
	}
}

// look looks everywhere once. A place that cannot be read does not hide the others.
func (w *Watcher) look(ctx context.Context) {
	places := []struct {
		name string
		look func(context.Context) error
	}{{"positions", w.lookAtPositions}, {"journal", w.lookAtDecisions}, {"pause", w.lookAtPause}}
	if w.seen.looks%healthEvery == 0 || len(w.seen.doubted) > 0 {
		places = append(places, []struct {
			name string
			look func(context.Context) error
		}{{"health", w.lookAtServices}, {"saxo", w.lookAtLogin}}...)
	}
	w.seen.looks++
	for _, place := range places {
		if ctx.Err() != nil {
			return
		}
		if err := place.look(ctx); err != nil {
			w.Log.Debug(fmt.Sprintf("Event watcher: %s failed: %v", place.name, err))
		}
	}
}

func idOf(position *pyjson.Object) string {
	id, _ := position.Get("position_id").(string)
	return id
}

func labelOf(position *pyjson.Object) *pyjson.Object {
	return pyjson.Obj("position_id", idOf(position), "action", position.Get("action"), "instrument_name", position.Get("instrument_name"))
}

// refusedOf is what Saxo did not take of a position's sales, and how many times.
func refusedOf(position *pyjson.Object) (refusals *pyjson.Object, count int64) {
	refusals, _ = position.Get("sell_refusals").(*pyjson.Object)
	count, _ = pyjson.Whole(refusals.Get("count"))
	return refusals, count
}

func (w *Watcher) lookAtPositions(ctx context.Context) error {
	open, err := w.Sources.OpenPositions(ctx)
	if err != nil {
		return err
	}
	before, now := w.seen.positions, make(map[string]*pyjson.Object, len(open))
	for _, position := range open {
		now[idOf(position)] = position
	}
	w.seen.positions = now
	if before == nil {
		// What Saxo refused before is no news to whoever just came.
		w.seen.refused = map[string]told{}
		for id, position := range now {
			_, count := refusedOf(position)
			w.seen.refused[id] = told{count: count}
		}
		return nil
	}
	w.tellRefusals(open)
	for _, position := range open {
		if _, was := before[idOf(position)]; !was {
			w.Hub.Publish("position_opened", labelOf(position))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(before)) {
		if _, is := now[id]; is {
			continue
		}
		closed, err := w.Sources.Position(ctx, id)
		if err != nil {
			return err
		}
		if closed == nil {
			closed = before[id]
		}
		w.Hub.Publish("position_closed", labelOf(closed).
			Set("profit_loss", closed.Get("position_profit_loss")).
			Set("performance_percent", closed.Get("position_total_performance_percent")).
			Set("close_reason", closed.Get("position_close_reason")))
	}
	return nil
}

// tellRefusals says what Saxo has refused to sell since it was last said.
func (w *Watcher) tellRefusals(open []*pyjson.Object) {
	maps.DeleteFunc(w.seen.refused, func(id string, _ told) bool { return w.seen.positions[id] == nil })
	for _, position := range open {
		refusals, count := refusedOf(position)
		last := w.seen.refused[idOf(position)]
		if count <= last.count || !last.at.IsZero() && time.Since(last.at) < tellEvery {
			continue
		}
		event := labelOf(position).Set("purpose", "close").Set("count", count-last.count).Set("total", count)
		for _, key := range []string{"outcome", "http_status", "error_code", "error_message", "last_at"} {
			event.Set(key, refusals.Get(key))
		}
		w.Hub.Publish("order_refused", event)
		w.seen.refused[idOf(position)] = told{count, time.Now()}
	}
}

func (w *Watcher) lookAtDecisions(ctx context.Context) error {
	entries, err := w.Sources.Decisions(ctx, decisions)
	if err != nil {
		return err
	}
	signal := func(entry *pyjson.Object) string {
		id, _ := entry.Get("signal_uuid").(string)
		return id
	}
	newest := ""
	if len(entries) > 0 {
		newest = signal(entries[0])
	}
	if last := w.seen.decided; last != nil && *last != newest {
		fresh := entries
		if known := slices.IndexFunc(entries, func(entry *pyjson.Object) bool { return signal(entry) == *last }); known >= 0 {
			fresh = entries[:known]
		}
		for _, entry := range slices.Backward(fresh) {
			event := &pyjson.Object{}
			for _, key := range []string{"signal_uuid", "action", "indice", "outcome", "reason"} {
				event.Set(key, entry.Get(key))
			}
			w.Hub.Publish("signal_decided", event)
		}
	}
	w.seen.decided = &newest
	return nil
}

func (w *Watcher) lookAtPause(ctx context.Context) error {
	paused, err := w.Sources.Paused(ctx)
	if err != nil {
		return err
	}
	w.turned(&w.seen.paused, paused, "entries_paused", "entries_resumed")
	return nil
}

func (w *Watcher) lookAtLogin(ctx context.Context) error {
	login, err := w.Sources.Login(ctx)
	if err != nil {
		return err
	}
	w.turned(&w.seen.login, login.NeedsAuthorisation(), "saxo_authorisation_required", "saxo_authorised")
	return nil
}

// turned publishes one of two events when what is on or off is not as it was.
func (w *Watcher) turned(was **bool, is bool, on, off string) {
	if *was != nil && **was != is {
		kind := off
		if is {
			kind = on
		}
		w.Hub.Publish(kind, &pyjson.Object{})
	}
	*was = &is
}

// lookAtServices says how each service changed. Trouble that one look alone found is not said: the admin may have been
// held as it asked, and would take its own silence for the service's. The next look decides. That one is well again is
// said at once.
func (w *Watcher) lookAtServices(ctx context.Context) error {
	entries, before := w.Sources.Health(ctx), w.seen.services
	if err := ctx.Err(); err != nil {
		return err
	}
	now, doubted := make(map[string]health.Status, len(entries)), map[string]bool{}
	for _, entry := range entries {
		now[entry.ID] = entry.Status
		was, known := before[entry.ID]
		if !known || was == entry.Status || entry.ID == health.SaxoID { // the login has events of its own
			continue
		}
		if entry.Status != health.OK && !w.seen.doubted[entry.ID] {
			doubted[entry.ID] = true
			now[entry.ID] = was
			continue
		}
		w.Hub.Publish("service_status", pyjson.Obj("id", entry.ID, "name", entry.Name, "status", string(entry.Status), "previous", string(was), "detail", entry.Detail))
	}
	w.seen.services, w.seen.doubted = now, doubted
	return nil
}
