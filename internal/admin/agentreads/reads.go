package agentreads

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/tools"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// ChangesLines is how many lines a look at the changes gives at most.
	ChangesLines = 200
	// The journal's and the audit's newest entries read, of which the window keeps its own.
	read = 1000
)

// Actions of the audit said elsewhere (config.json's saves, key by key) or that change nothing.
var notChanges = []string{"configuration saved", "login", "login locked", "webhook address shown", "daily stats requested"}

var (
	positionKeys = []string{"position_id", "action", "instrument_name", "execution_time_open", "position_amount",
		"position_open_price", "position_max_performance_percent", "position_min_performance_percent", "live_bid",
		"live_performance_percent", "live_observed_at", "exits", "sell_refusals"}
	hourKeys = []string{"trading_start_hour", "trading_end_hour", "risky_trading_start_hour",
		"risky_trading_start_minute", "close_position_time", "market_timezone"}
	todayKeys = []string{"trade_count", "closed_count", "performance_percent", "profit_loss", "best_percent",
		"worst_percent"}
	stepKeys = []string{"container", "state", "detail"}
)

func object(in *pyjson.Object, key string) *pyjson.Object {
	if found, is := in.Get(key).(*pyjson.Object); is {
		return found
	}
	return &pyjson.Object{}
}

// picked is what stands under the keys, null for those that have nothing.
func picked(from *pyjson.Object, keys ...string) *pyjson.Object {
	found := &pyjson.Object{}
	for _, key := range keys {
		found.Set(key, from.Get(key))
	}
	return found
}

func steps(of *pyjson.Object) []any {
	found := []any{}
	for _, step := range of.Objects("steps") {
		found = append(found, picked(step, stepKeys...))
	}
	return found
}

// TradingNow is the dashboard's overview as the agent reads it.
func TradingNow(overview *pyjson.Object, now time.Time) (*pyjson.Object, error) {
	limits, day := object(overview, "limits"), object(overview, "day")
	zone := limits.Get("market_timezone")
	if !pyjson.Truthy(zone) {
		zone = overview.Get("timezone")
	}
	// The day of the week in the market's timezone: closed_today knows only the closed dates and US holidays, and a
	// Saturday or a Sunday is closed all the same.
	var weekday any
	if pyjson.Truthy(zone) {
		location, err := pytime.Zone(pytext.Str(zone))
		if err != nil {
			return nil, err
		}
		weekday = now.In(location).Weekday().String()
	}
	others := &pyjson.Object{}
	for key, value := range limits.All() {
		if !slices.Contains(hourKeys, key) {
			others.Set(key, value)
		}
	}
	positions := []any{}
	for _, position := range overview.Objects("open_positions") {
		kept := &pyjson.Object{}
		for _, key := range positionKeys {
			if position.Has(key) {
				kept.Set(key, position.Get(key))
			}
		}
		positions = append(positions, kept)
	}
	today := picked(day, todayKeys...)
	if day.Has("if_sold_now_percent") {
		today.Set("if_sold_now_percent", day.Get("if_sold_now_percent"))
	}
	said := pyjson.Obj(
		"now", pytime.ISOSeconds(now),
		"timezone", overview.Get("timezone"),
		"trading_mode", overview.Get("trading_mode"),
		"market", pyjson.Obj("closed_today", overview.Get("market_closed_today"), "weekday", weekday,
			"day", overview.Get("market_day"), "hours", picked(limits, hourKeys...)),
		"news", overview.Get("news"),
		"entries_paused_since", overview.Get("entries_paused_since"),
		"entries_paused_by_account_guard", overview.Get("entries_paused_by_account_guard"),
		"saxo_login", overview.Get("saxo_login"),
		"today", today,
		"limits", others,
		"cooldown", overview.Get("cooldown"),
		"breakers", overview.Get("breakers"),
		"open_positions", positions,
	)
	// What the day may still lose is there only while orders are sized to it.
	for _, key := range []string{"entries_paused_by_edge_guard", "day_limit"} {
		if overview.Has(key) {
			said.Set(key, overview.Get(key))
		}
	}
	return said, nil
}

// moment is when an entry of a journal says it happened, in UTC when it says no offset.
func moment(value any) (time.Time, bool) {
	at, aware, err := pytime.Parse(strings.ReplaceAll(pytext.Str(value), "Z", "+00:00"))
	if err != nil {
		return at, false
	}
	if !aware {
		at = time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), time.UTC)
	}
	return at, true
}

// said is str(value or "").
func said(value any) string {
	if !pyjson.Truthy(value) {
		return ""
	}
	return pytext.Str(value)
}

// ChangesBetween is what changed between two moments, newest first: config.json's saves key by key, the operator's
// actions, the last deploy. Who did it is never said (an address), a credential by its name alone.
func ChangesBetween(history, audit []*pyjson.Object, lastDeploy *pyjson.Object, since, until time.Time) *pyjson.Object {
	within := func(value any) (string, bool) {
		at, is := moment(value)
		return pytime.ISOSeconds(at), is && !at.Before(since) && !at.After(until)
	}
	lines := []*pyjson.Object{}
	for _, entry := range history {
		at, in := within(entry.Get("at"))
		if !in {
			continue
		}
		changes := []any{}
		for _, change := range entry.Objects("changes") {
			changes = append(changes, picked(change, "path", "before", "after", "added", "removed"))
		}
		lines = append(lines, pyjson.Obj("at", at, "what", "config.json", "how", entry.Get("action"), "changes", changes))
	}
	for _, entry := range audit {
		at, in := within(entry.Get("at"))
		action := said(entry.Get("action"))
		if !in || slices.Contains(notChanges, action) {
			continue
		}
		line := pyjson.Obj("at", at, "what", "operator action", "action", action)
		if detail := pytext.Strip(ending.ReplaceAllString(said(entry.Get("detail")), "")); detail != "" {
			line.Set("detail", detail)
		}
		lines = append(lines, line)
	}
	if pyjson.Truthy(lastDeploy) {
		finished := lastDeploy.Get("finished_at")
		if !pyjson.Truthy(finished) {
			finished = lastDeploy.Get("started_at")
		}
		if at, in := within(finished); in {
			lines = append(lines, pyjson.Obj("at", at, "what", "deploy", "kind", lastDeploy.Get("kind"),
				"version", lastDeploy.Get("version"), "forced", pyjson.Truthy(lastDeploy.Get("force")),
				"steps", steps(lastDeploy), "error", lastDeploy.Get("error")))
		}
	}
	slices.SortStableFunc(lines, func(a, b *pyjson.Object) int { return cmp.Compare(b.Text("at"), a.Text("at")) })
	kept := lines[:min(len(lines), ChangesLines)]
	found := pyjson.Obj("from", pytime.ISOSeconds(since), "to", pytime.ISOSeconds(until), "lines", len(lines),
		"changes", kept)
	if len(kept) < len(lines) {
		found.Set("cut", "the oldest lines of the window were left out: ask for fewer hours")
	}
	return found
}

// ReleaseNow is what waits for the newest release and why, whether an apply is under way, how the last one ended. status
// is what watadeploy last said, held why each container is held now, waiting each container that waits.
func ReleaseNow(status *pyjson.Object, held map[string]string, waiting, applying *pyjson.Object) *pyjson.Object {
	if !pyjson.Truthy(status) {
		return pyjson.Obj("available", false, "said", "watadeploy has said nothing on this server yet")
	}
	containers := []any{}
	if waiting != nil {
		for name, value := range waiting.All() {
			entry, _ := value.(*pyjson.Object)
			if entry == nil {
				entry = &pyjson.Object{}
			}
			why := entry.Get("held")
			if held[name] != "" {
				why = held[name]
			}
			containers = append(containers, pyjson.Obj("container", name, "version", entry.Get("version"),
				"kind", entry.Get("kind"), "when", entry.Get("when"), "said", entry.Get("said"), "held", why))
		}
	}
	var under, last any
	if pyjson.Truthy(applying) {
		under = picked(applying, "kind", "version", "started_at").Set("steps", steps(applying))
	}
	if ended := object(status, "last"); pyjson.Truthy(ended) {
		last = pyjson.Obj("kind", ended.Get("kind"), "version", ended.Get("version"),
			"forced", pyjson.Truthy(ended.Get("force")), "started_at", ended.Get("started_at"),
			"finished_at", ended.Get("finished_at"), "steps", steps(ended), "error", ended.Get("error"))
	}
	return pyjson.Obj("available", true, "newest", status.Get("newest"), "checked_at", status.Get("at"),
		"waiting", containers, "applying", under, "last", last)
}

// Release is what the admin knows of a release.
type Release interface {
	// Status is what watadeploy last said, an empty object when it said nothing.
	Status(ctx context.Context) (*pyjson.Object, error)
	Waiting(status *pyjson.Object) *pyjson.Object
	Applying(status *pyjson.Object) *pyjson.Object
	// Held is why each container is held now, as the Release page says it.
	Held(ctx context.Context, status *pyjson.Object) (map[string]string, error)
}

// Sources are what the reads are made from. A nil one is a part the admin does not have.
type Sources struct {
	// Health is the health as System shows it.
	Health func(ctx context.Context) (*pyjson.Object, error)
	// Log is a service's log as the Logs page reads it; nil unless admin.ai_agent.read_logs.
	Log func(service string, lines int, level, contains string) (*pyjson.Object, error)
	// Overview is the dashboard's overview.
	Overview func(ctx context.Context) (*pyjson.Object, error)
	// History is the newest saves of config.json, Audit the newest actions audited.
	History func(limit int) ([]*pyjson.Object, error)
	Audit   func(limit int) ([]*pyjson.Object, error)
	// Engine is the Engine monitor's Now panel.
	Engine  func(ctx context.Context) (*pyjson.Object, error)
	Release Release
	Now     func() time.Time
}

// Reads are the reads the agent is given.
func Reads(s Sources) *tools.OpsReads {
	now := s.Now
	if now == nil {
		now = pytime.Now
	}
	reads := &tools.OpsReads{Health: s.Health, Engine: s.Engine}
	if s.Log != nil {
		reads.Logs = func(service string, lines int, level, contains string) (*pyjson.Object, error) {
			found, err := s.Log(service, lines, level, contains)
			if err != nil {
				return nil, err
			}
			return MaskedLog(found), nil
		}
	}
	reads.Trading = func(ctx context.Context) (*pyjson.Object, error) {
		overview, err := s.Overview(ctx)
		if err != nil {
			return nil, err
		}
		return TradingNow(overview, now().UTC())
	}
	reads.Changes = func(ctx context.Context, since, until time.Time) (*pyjson.Object, error) {
		var history, audit []*pyjson.Object
		var last *pyjson.Object
		var err error
		if s.History != nil {
			if history, err = s.History(read); err != nil {
				return nil, err
			}
		}
		if s.Audit != nil {
			if audit, err = s.Audit(read); err != nil {
				return nil, err
			}
		}
		if s.Release != nil {
			status, err := s.Release.Status(ctx)
			if err != nil {
				return nil, err
			}
			if status != nil {
				last, _ = status.Get("last").(*pyjson.Object)
			}
		}
		return ChangesBetween(history, audit, last, since, until), nil
	}
	if s.Release != nil {
		reads.Release = func(ctx context.Context) (*pyjson.Object, error) {
			status, err := s.Release.Status(ctx)
			if err != nil {
				return nil, err
			}
			if !pyjson.Truthy(status) {
				return ReleaseNow(nil, nil, nil, nil), nil
			}
			held, err := s.Release.Held(ctx, status)
			if err != nil {
				return nil, err
			}
			return ReleaseNow(status, held, s.Release.Waiting(status), s.Release.Applying(status)), nil
		}
	}
	return reads
}
