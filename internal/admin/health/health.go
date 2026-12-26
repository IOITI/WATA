// Package health is how each thing WATA rests on is, as far as it can be seen from outside it: what each service answers
// or says of itself on a timer, RabbitMQ's count of who reads its queues, the marks in the logs of those that say
// nothing else.
package health

import (
	"context"
	"os"
	"time"

	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/services"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rabbit"
)

// Look looks at one thing now. It gives no entry where the configuration has that thing off.
type Look func(ctx context.Context) (Entry, bool)

// Health looks at everything.
type Health struct {
	Version    string
	ConfigPath string
	Zone       *time.Location // in which moments are said
	Logs       logs.Folder
	Services   *services.Services
	// LiveIndices are those a signal rule is live on.
	LiveIndices func() []string
	Login       func(ctx context.Context) (Login, error)
	Database    Database

	// What the admin's parts say of what is theirs, each when it is there.
	Recorder, Feed, Engine, News, Days, Backups, Disk, EdgeWatch, Cluster Look
}

// Report is what one look found.
type Report struct {
	At        time.Time
	Entries   []Entry
	Queues    []services.Queue
	Watchlist *pyjson.Object // what the watchlist manager said of itself
}

// Overall is the worst of its entries that counts: down, a warning, or fine.
func (r *Report) Overall() Status {
	overall := OK
	for _, entry := range r.Entries {
		switch {
		case entry.Status == Down:
			return Down
		case entry.Status == Warning:
			overall = Warning
		}
	}
	return overall
}

// Look asks everything at the same time.
func (h *Health) Look(ctx context.Context) *Report {
	var (
		report  Report
		beats   map[string]Beat
		readers [3]Entry // RabbitMQ, and the two that read its queues
		found   = make([][]Entry, 15)
		asked   []func()
	)
	several := func(place int, look func() []Entry) { asked = append(asked, func() { found[place] = look() }) }
	one := func(place int, look Look) {
		if look != nil {
			several(place, func() []Entry {
				if entry, is := look(ctx); is {
					return []Entry{entry}
				}
				return nil
			})
		}
	}
	one(0, h.saxo)
	one(1, h.webServer)
	several(2, h.byTheirLogs)
	asked = append(asked, func() { readers, report.Queues = h.queues(ctx) })
	several(4, func() []Entry {
		entry, said := h.watchlist(ctx)
		report.Watchlist = said
		return []Entry{entry}
	})
	for i, look := range []Look{h.Recorder, h.Feed, h.Engine, h.News, h.Days, h.database, h.Backups, h.Disk, h.EdgeWatch, h.Cluster} {
		one(5+i, look)
	}
	// Without the beats, each entry stays as it is said otherwise.
	asked = append(asked, func() { beats, _ = h.Database.Beats(ctx) })
	fault.Together(asked...)

	found[3] = readers[1:]
	for _, entries := range found {
		report.Entries = append(report.Entries, entries...)
	}
	report.At = pytime.Now()
	report.Entries = withBeats(append(report.Entries, readers[0]), beats, report.At, h.Zone)
	return &report
}

// Object is a report as the console reads it.
func (h *Health) Object(r *Report) (*pyjson.Object, error) {
	file, err := os.Stat(h.ConfigPath)
	if err != nil {
		return nil, err
	}
	entries, queues := make([]*pyjson.Object, len(r.Entries)), make([]*pyjson.Object, len(r.Queues))
	for i, entry := range r.Entries {
		entries[i] = entry.object()
	}
	for i, queue := range r.Queues {
		queues[i] = queue.Object()
	}
	return pyjson.Obj(
		"version", h.Version, "checked_at", pytime.ISO(r.At), "status", string(r.Overall()), "services", entries, "queues", queues,
		"watchlist", r.Watchlist, "config_modified_at", pytime.Modified(file.ModTime()),
	), nil
}

func (h *Health) saxo(ctx context.Context) (Entry, bool) {
	login, err := h.Login(ctx)
	if err != nil {
		return saxo.is(Unknown, "Token status unreadable: "+err.Error()), true
	}
	return login.entry(), true
}

func (h *Health) database(ctx context.Context) (Entry, bool) {
	if err := h.Database.Ping(ctx); err != nil {
		return database.is(Down, err.Error()), true
	}
	return database.is(OK, "Answering queries"), true
}

func (h *Health) webServer(ctx context.Context) (Entry, bool) {
	signals, err := h.Services.LatestSignals(ctx)
	if err != nil {
		return webServer.is(Down, err.Error()), true
	}
	webhook, _ := h.Services.WebhookState(ctx)
	return webServerEntry(len(signals), webhook, h.LiveIndices()), true
}

func (h *Health) watchlist(ctx context.Context) (Entry, *pyjson.Object) {
	if !h.Services.WatchlistOn {
		return watchlist.is(Disabled, "Disabled in the configuration"), nil
	}
	said, err := h.Services.WatchlistHealth(ctx)
	if err != nil {
		return watchlist.is(Down, err.Error()), nil
	}
	return watchlistEntry(said), said
}

func (h *Health) queues(ctx context.Context) (entries [3]Entry, counted []services.Queue) {
	counted, err := h.Services.Queues(ctx)
	if err != nil {
		const lost = "RabbitMQ is unreachable"
		return [3]Entry{queues.is(Down, err.Error()), positionMonitor.is(Unknown, lost), telegram.is(Unknown, lost)}, nil
	}
	entries = [3]Entry{queues.is(OK, "Management API answering"), positionMonitor, telegram}
	for _, queue := range counted {
		reader := &entries[1]
		if queue.Name == rabbit.Telegram.Name {
			reader = &entries[2]
		}
		if *reader = reader.is(OK, "Consuming "+queue.Name); queue.Consumers == 0 {
			*reader = reader.is(Down, "No consumer on "+queue.Name)
		}
	}
	return entries, counted
}

// The services that offer nothing to ask are known by their logs: where they are written, and what each writes once it is
// ready, as it starts, and as it stops.
var byTheirLogs = []struct {
	Entry
	file                     string
	ready, starting, stopped string
}{
	{trader, "wata-trader-async", "Trader startup complete", "Starting WATA Async Trader", "Shutting down WATA Async Trader"},
	{scheduler, "wata-scheduler", "WATA scheduler is running", "Started wata-scheduler application", "WATA scheduler stopped"},
}

func (h *Health) byTheirLogs() []Entry {
	entries := make([]Entry, len(byTheirLogs))
	for i, service := range byTheirLogs {
		which, at, err := h.Logs.Last(service.file, service.ready, service.starting, service.stopped)
		const from = " (from its log)"
		switch {
		case err != nil:
			entries[i] = service.is(Unknown, "Its log cannot be read: "+err.Error())
		case which == 0:
			entries[i] = service.is(OK, "Started "+at+from)
		case which == 1:
			entries[i] = service.is(Warning, "Starting since "+at+from)
		case which == 2:
			entries[i] = service.is(Down, "Stopped "+at+from)
		default:
			entries[i] = service.is(Unknown, "No start line in its current log file")
		}
	}
	return entries
}
