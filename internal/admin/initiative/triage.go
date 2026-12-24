package initiative

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/events"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// lookEvery is how often the triage under way is looked at, between two events.
	lookEvery = 30 * time.Second
	// onceEvery: each alert is triaged once in that time at most, and counted meanwhile.
	onceEvery     = time.Hour
	waitingAtMost = 3
	// quietAfter a deploy or a restart, a service's state is not judged.
	quietAfter = 120 * time.Second
	keptDays   = 30
)

// The services of the trading path, triaged when they go down in trading hours, and those a live rule needs.
var (
	tradingPath   = []string{"trader", "position_monitor", "web_server", "scheduler", "postgres", "rabbitmq", "watchlist_manager"}
	liveRulesNeed = []string{"ta_engine", "capital_feed"}
)

// alert is something that fired.
type alert struct {
	key  string // one per thing that fires
	what string // in words
	// subject is what the conversation is about, facts what the admin saw.
	subject, facts *pyjson.Object
	// service: a service's state, triaged in trading hours only, outside deploys and restarts.
	service bool
	// guard: a pause of new entries, triaged only when it is the account guard's.
	guard bool
}

// alertOf is what an event of the admin says that is worth a triage, or nil. at is now, YYYY-MM-DD HH:MM (UTC).
func alertOf(event *pyjson.Object, at string, liveRules bool) *alert {
	incident := func(id any) *pyjson.Object { return pyjson.Obj("kind", "incident", "id", id, "at", at) }
	switch event.Get("type") {
	case "order_refused":
		purpose := any("close")
		if event.Has("purpose") {
			purpose = event.Get("purpose")
		}
		if purpose != any("close") || !pyjson.Truthy(event.Get("position_id")) {
			return nil
		}
		position := pytext.Str(event.Get("position_id"))
		named := "its turbo"
		if pyjson.Truthy(event.Get("instrument_name")) {
			named = pytext.Str(event.Get("instrument_name"))
		}
		return &alert{
			key: "refused:" + position, what: fmt.Sprintf("Saxo refused the sale of position %s (%s)", position, named),
			subject: pyjson.Obj("kind", "position", "id", position),
			facts: pyjson.Obj("refused since the last alert", event.Get("count"), "refused in all", event.Get("total"),
				"Saxo's answer", event.Get("outcome"), "HTTP status", event.Get("http_status"),
				"error code", event.Get("error_code"), "error message", event.Get("error_message"),
				"last refusal at", event.Get("last_at")),
		}
	case "service_status":
		id, status := event.Get("id"), event.Get("status")
		name := event.Get("name")
		if !pyjson.Truthy(name) {
			name = id
		}
		facts := pyjson.Obj("status", status, "before", event.Get("previous"), "the health says", event.Get("detail"), "at", at)
		if id == any("edge_watch") && (status == any("warning") || status == any("down")) {
			return &alert{
				key: "service:edge_watch",
				what: "Edge Watch says real trades (the live trades, or a live rule's) are not what their reference " +
					"led to expect",
				subject: incident(id), facts: facts,
			}
		}
		service, _ := id.(string)
		if status == any("down") && (slices.Contains(tradingPath, service) || slices.Contains(liveRulesNeed, service) && liveRules) {
			return &alert{
				key: "service:" + service, what: pytext.Str(name) + " is down",
				subject: incident(id), facts: facts, service: true,
			}
		}
	case "saxo_authorisation_required":
		return &alert{key: "saxo", what: "Saxo's login needs to be authorised again", subject: incident("saxo"), facts: pyjson.Obj("at", at)}
	case "entries_paused":
		return &alert{key: "account_guard", what: "the account guard paused new entries", subject: incident("account_guard"),
			facts: pyjson.Obj("at", at), guard: true}
	}
	return nil
}

// Triage asks a diagnosis of each alert worth one, one at a time. Its state is for one goroutine: the one of Keep.
type Triage struct {
	Jobs
	Log *slog.Logger // under src.admin.agent_triage
	// Prompt is what a triage is asked: what fired, what was seen, and how often again since the last.
	Prompt func(what string, facts *pyjson.Object, seenAgain int) string
	// PausedByGuard says whether the pause of new entries is the account guard's; nil: no.
	PausedByGuard func(ctx context.Context) (bool, error)
	// Busy says whether a deploy applies or a restart runs; LiveRules whether a signal rule is live.
	Busy      func() bool
	LiveRules func() (bool, error)

	quietUntil time.Time
	working    string
	waiting    []*alert
}

// Keep looks at each event as it comes, and at the triage under way every half minute, until ctx is done.
func (t *Triage) Keep(ctx context.Context, hub *events.Hub) {
	happening, leave := hub.Listen()
	defer leave()
	for {
		var event *pyjson.Object
		select {
		case <-ctx.Done():
			return
		case one := <-happening:
			event = one.Object()
		case <-time.After(lookEvery):
		}
		if _, err := t.Look(ctx, event); err != nil && ctx.Err() == nil {
			var kind any
			if event != nil {
				kind = event.Get("type")
			}
			t.Log.Warn(fmt.Sprintf("The AI agent's triage could not look at %s: %v", pytext.Str(kind), err))
		}
	}
}

// Look looks at an event (nil: none, the tick), and starts what waits once nothing is under way: the conversation that
// began, "" when none did.
func (t *Triage) Look(ctx context.Context, event *pyjson.Object) (string, error) {
	now := t.Now()
	if t.Busy != nil && t.Busy() {
		t.quietUntil = now.Add(quietAfter)
	}
	if !t.Agent.Ready() || !t.Settings.Triage.On {
		return "", nil
	}
	if event != nil {
		live := false
		if t.LiveRules != nil {
			var err error
			if live, err = t.LiveRules(); err != nil {
				return "", err
			}
		}
		if found := alertOf(event, now.UTC().Format("2006-01-02 15:04"), live); found != nil {
			worth, err := t.worth(ctx, found, now)
			if err != nil {
				return "", err
			}
			if worth {
				t.wait(found)
			}
		}
	}
	if len(t.waiting) == 0 {
		return "", nil
	}
	if under, err := t.underWay(ctx); under || err != nil {
		return "", err
	}
	next := t.waiting[0]
	t.waiting = t.waiting[1:]
	return t.start(ctx, next, now)
}

func (t *Triage) worth(ctx context.Context, found *alert, now time.Time) (bool, error) {
	if found.guard {
		if t.PausedByGuard == nil {
			return false, nil
		}
		if paused, err := t.PausedByGuard(ctx); !paused || err != nil {
			return false, err
		}
	}
	if found.service {
		if now.Before(t.quietUntil) {
			return false, nil
		}
		config, err := t.config()
		if err != nil {
			return false, err
		}
		trading, err := hours.Of(config)
		if err != nil || !trading.Hold(now) {
			return false, err
		}
	}
	return true, nil
}

func (t *Triage) wait(found *alert) {
	if slices.ContainsFunc(t.waiting, func(one *alert) bool { return one.key == found.key }) {
		return
	}
	if len(t.waiting) >= waitingAtMost {
		t.Log.Info(fmt.Sprintf("The AI agent's triage leaves out %s: %d alerts wait already", found.key, waitingAtMost))
		return
	}
	t.waiting = append(t.waiting, found)
}

func (t *Triage) underWay(ctx context.Context) (bool, error) {
	if t.working == "" {
		return false, nil
	}
	meta, err := t.Agent.Conversation(ctx, t.working)
	if err != nil && !refuse.Is(err, refuse.NotFound) {
		return false, err
	}
	if err == nil && underWay(meta) {
		return true, nil
	}
	t.working = ""
	return false, nil
}

// triageState is triage.json: each alert's last triage, and the triages of each day.
func (t *Triage) state() (path string, alerts, days *pyjson.Object) {
	path = filepath.Join(t.Folder, "triage.json")
	kept, err := jsonfile.Object(path)
	if err != nil {
		kept = nil
	}
	alerts, days = kept.In("alerts"), kept.In("days")
	if alerts == nil {
		alerts = &pyjson.Object{}
	}
	if days == nil {
		days = &pyjson.Object{}
	}
	return path, alerts, days
}

func (t *Triage) start(ctx context.Context, found *alert, now time.Time) (string, error) {
	path, alerts, days := t.state()
	write := func() error { return writeWhole(path, pyjson.Obj("alerts", alerts, "days", newest(days, keptDays))) }
	last := alerts.In(found.key)
	if last == nil {
		last = &pyjson.Object{}
	}
	repeats, _ := pyjson.Whole(last.Get("repeats"))
	if at := last.Text("last_at"); at != "" && at > stamp(now.Add(-onceEvery)) {
		last.Set("repeats", repeats+1)
		return "", write()
	}
	day := stamp(now)[:10]
	today, _ := pyjson.Whole(days.Get(day))
	if today >= int64(t.Settings.PerDay) {
		t.Log.Info(fmt.Sprintf("The AI agent's triage leaves out %s: %d triaged today", found.key, t.Settings.PerDay))
		return "", nil
	}
	conversation, err := t.Agent.Create(ctx, Ask{
		Subject: found.subject, Prompt: t.Prompt(found.what, found.facts, int(repeats)), By: "triage",
		Model: pyjson.TextOrNull(t.Settings.Triage.Model), Effort: pyjson.TextOrNull(t.Settings.Triage.Effort),
		Job: pyjson.Obj("kind", "triage", "alert", found.key, "max_usd", t.Settings.Triage.Dollars, "backtests", 0,
			"title", "Triage: "+found.what),
	})
	if refuse.Is(err, refuse.NotPossible) || refuse.Is(err, refuse.Invalid) {
		// Paused, without a key, the month spent, or what it is about gone: not triaged, and not counted.
		t.Log.Info(fmt.Sprintf("The AI agent's triage of %s was not asked: %v", found.key, err))
		return "", nil
	}
	if err != nil {
		return "", err
	}
	t.working = conversation
	alerts.Set(found.key, pyjson.Obj("last_at", stamp(now), "conversation", conversation, "repeats", 0))
	days.Set(day, today+1)
	if err := write(); err != nil {
		return "", err
	}
	if t.Settings.Triage.Telegram {
		return conversation, t.tell(teller.Note{Conversation: conversation, Kind: teller.Triage, Request: new(int), Label: found.what})
	}
	return conversation, nil
}
