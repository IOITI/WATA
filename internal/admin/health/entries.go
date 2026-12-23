package health

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// Status is how a thing WATA rests on is.
type Status string

// What a status may be. Unknown is what cannot be looked at now, Disabled what the configuration switches off.
const (
	OK       Status = "ok"
	Warning  Status = "warning"
	Down     Status = "down"
	Unknown  Status = "unknown"
	Disabled Status = "disabled"
)

// Entry is one of them, as the System page lists it.
type Entry struct {
	ID, Name string
	Status   Status
	Detail   string
}

func (e Entry) object() *pyjson.Object {
	return pyjson.Obj("id", e.ID, "name", e.Name, "status", string(e.Status), "detail", e.Detail)
}

// is gives an entry its status, with why.
func (e Entry) is(status Status, detail string) Entry {
	e.Status, e.Detail = status, detail
	return e
}

// What is looked at, by the ids the console knows them by.
var (
	saxo            = Entry{ID: SaxoID, Name: "Saxo connection"}
	database        = Entry{ID: "postgres", Name: "PostgreSQL"}
	webServer       = Entry{ID: "web_server", Name: "Web server"}
	watchlist       = Entry{ID: "watchlist_manager", Name: "Watchlist manager"}
	queues          = Entry{ID: "rabbitmq", Name: "RabbitMQ"}
	positionMonitor = Entry{ID: "position_monitor", Name: "Position monitor"}
	telegram        = Entry{ID: "telegram", Name: "Telegram"}
	trader          = Entry{ID: "trader", Name: "Trader"}
	scheduler       = Entry{ID: "scheduler", Name: "Scheduler"}
	recorder        = Entry{ID: "price_recorder", Name: "Price recorder"}
	feed            = Entry{ID: "capital_feed", Name: "Capital.com feed"}
	engine          = Entry{ID: "ta_engine", Name: "TA engine"}
	newsCalendar    = Entry{ID: "macro_calendar", Name: "US releases calendar"}
	daysCalendar    = Entry{ID: "market_calendar", Name: "US market days calendar"}
	backups         = Entry{ID: "backups", Name: "Database backups"}
)

// SaxoID is the entry of Saxo's login, which is no service: the one condition under which every service is up and
// nothing can be traded.
const SaxoID = "saxo"

const (
	recorderSilent = 60 * time.Second // it writes a line every ten seconds
	bucket         = 10 * time.Second // the line of one is written when it ends
	// Both write their state every ten seconds, each minute while they are idle.
	feedSilent   = 90 * time.Second
	engineSilent = 180 * time.Second
	beatSilent   = 90 * time.Second
	indexSilent  = 15 // seconds without a quote of the index the exits are judged on
	dumpStale    = 30 * time.Hour
	copyStale    = 48 * time.Hour // a copy off the server may fail a night
)

func counted(n int64, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprint(n, " ", noun, "s")
}

// minutes are the whole ones of a duration, as Python's // counts them.
func minutes(long time.Duration) int64 { return int64(long.Truncate(time.Microsecond) / time.Minute) }

// Login is what is known of Saxo's.
type Login struct {
	Stored  bool // in PostgreSQL; the services may still read the token file of before
	Token   bool
	Expired bool // the refresh token
}

// NeedsAuthorisation says whether the services can no longer renew the login by themselves.
func (l Login) NeedsAuthorisation() bool { return l.Stored && (!l.Token || l.Expired) }

func (l Login) entry() Entry {
	switch {
	case !l.Stored:
		return saxo.is(Unknown, "Saxo's login is not in PostgreSQL yet: the services read its file of before (migration)")
	case l.NeedsAuthorisation():
		return saxo.is(Down, "Authorisation required: nothing can be traded until it is renewed")
	}
	return saxo.is(OK, "Authorised")
}

// webServerEntry is the web server's, with what is wrong with the sources of the signals: an index set to the engine with
// no rule live on it, or a rule live on an index that takes TradingView's. webhook is what it says of its webhook, nil
// when it does not.
func webServerEntry(signals int, webhook *pyjson.Object, live []string) Entry {
	detail := counted(int64(signals), "signal") + " in store"
	if webhook == nil {
		return webServer.is(OK, detail)
	}
	sources := rules.SourcesFrom(webhook.Get("sources"))
	if alone := sources.Unattended(live); len(alone) > 0 {
		return webServer.is(Warning, strings.Join(alone, ", ")+" takes the TA engine's signals and no rule is live on it: nothing trades it")
	}
	if unheard := sources.Unheard(live); len(unheard) > 0 {
		return webServer.is(Warning, "A rule is live on "+strings.Join(unheard, ", ")+", which takes TradingView's signals: the engine sends it none")
	}
	ignored, _ := webhook.Get("ignored").(*pyjson.Object)
	var said []string
	for index, count := range ignored.All() {
		of, _ := count.(*pyjson.Object)
		said = append(said, index+" "+pytext.Str(orElse(of, "count", int64(0))))
	}
	if len(said) > 0 {
		slices.Sort(said)
		detail += "; TradingView's alerts ignored since its start: " + strings.Join(said, ", ")
	}
	return webServer.is(OK, detail)
}

// orElse is dict.get with a default.
func orElse(object *pyjson.Object, key string, otherwise any) any {
	if object.Has(key) {
		return object.Get(key)
	}
	return otherwise
}

func watchlistEntry(snapshot *pyjson.Object) Entry {
	number := func(key string) string { return pytext.Str(orElse(snapshot, key, int64(0))) }
	warm := number("warm_entries") + "/" + number("configured_targets") + " turbos cached"
	failed, _ := snapshot.Get("last_refresh_errors").([]any)
	switch {
	case !pyjson.Truthy(snapshot.Get("ready")):
		return watchlist.is(Warning, "Warming up, "+warm)
	case pyjson.Truthy(snapshot.Get("stale_entries")) || len(failed) > 0:
		return watchlist.is(Warning, fmt.Sprintf("%s, %s stale, %s", warm, number("stale_entries"), counted(int64(len(failed)), "refresh error")))
	}
	return watchlist.is(OK, warm)
}

// Sign is the last one a service gave of itself in the row it writes as it works.
type Sign struct {
	At            time.Time
	State, Detail string
	Figures       *pyjson.Object
}

// RecorderState is what the last ten seconds the price recorder wrote say of it: the moment they began, none when it
// never wrote any, and how many bars they had.
func RecorderState(at time.Time, bars int, trading bool, now time.Time) (Status, string) {
	silent := now.Sub(at) - bucket
	switch {
	case at.IsZero():
		return Down, "Nothing recorded yet"
	case silent > recorderSilent:
		return Down, fmt.Sprintf("No sign of it for %d min", minutes(silent))
	case bars > 0:
		return OK, "Recording " + counted(int64(bars), "instrument")
	case trading:
		return Down, "Running, but no price is being recorded"
	}
	return OK, "Running; the markets are closed"
}

// FeedState is the Capital.com feed's, as the Providers page and the System page say it: switched on or off in the
// configuration as it is on the disk now, and what it last wrote of itself, nil when it never did.
func FeedState(on bool, last *Sign, now time.Time) (Status, string) {
	if last == nil || last.At.IsZero() || now.Sub(last.At) > feedSilent {
		switch {
		case !on:
			return Disabled, "Switched off in the configuration"
		case last == nil:
			return Down, `Never started: add "capital" to COMPOSE_PROFILES in .env and start it`
		}
		return Down, fmt.Sprintf("No sign of it for %d min", minutes(now.Sub(last.At)))
	}
	if status, detail, is := switched(on, last.State, "it records until it is restarted"); is {
		return status, detail
	}
	switch last.State {
	case "streaming":
		return OK, streaming(last)
	case "market_closed":
		detail := "Markets closed"
		if opens := firstOpening(last.Figures); opens != "" {
			detail += ": the first opens at " + opens
		}
		return OK, detail
	case "connecting", "starting":
		return Warning, cmp.Or(last.Detail, "Connecting")
	}
	return Down, cmp.Or(last.Detail, last.State, "Unknown state")
}

// switched is the state of a service that runs on another configuration than the one on the disk, or switched off.
func switched(on bool, state, meanwhile string) (status Status, detail string, is bool) {
	switch {
	case state == "disabled" && on:
		return Warning, "Switched on in the configuration: it starts at its next start", true
	case state == "disabled":
		return Disabled, "Switched off in the configuration", true
	case !on:
		return Warning, "Switched off in the configuration: " + meanwhile, true
	}
	return "", "", false
}

func streaming(last *Sign) string {
	parts := []string{cmp.Or(last.Detail, "Streaming")}
	if perMinute, is := pyjson.Real(last.Figures.Get("quotes_per_minute")); is {
		parts = append(parts, fmt.Sprintf("%.1f quotes/s", perMinute/60))
	}
	delays, _ := last.Figures.Get("delay_ms").(*pyjson.Object)
	if delay, is := pyjson.Real(delays.Get("p50")); is {
		parts = append(parts, fmt.Sprintf("delay %.0f ms", delay))
	}
	return strings.Join(parts, " · ")
}

func firstOpening(figures *pyjson.Object) (first string) {
	instruments, _ := figures.Get("instruments").([]any)
	for _, one := range instruments {
		instrument, _ := one.(*pyjson.Object)
		if opens, _ := instrument.Get("next_opening").(string); opens != "" && (first == "" || opens < first) {
			first = opens
		}
	}
	return first
}

// EngineState is the TA engine's, as the System and the Signal rules pages say it.
func EngineState(on bool, last *Sign, now time.Time) (Status, string) {
	if last == nil || last.At.IsZero() || now.Sub(last.At) > engineSilent {
		switch {
		case !on:
			return Disabled, "Switched off in the configuration"
		case last == nil:
			return Down, `Never started: add "ta" to COMPOSE_PROFILES in .env and start it`
		}
		return Down, fmt.Sprintf("No sign of it for %d min", minutes(now.Sub(last.At)))
	}
	if status, detail, is := switched(on, last.State, "it runs until it is restarted"); is {
		return status, detail
	}
	switch last.State {
	case "running":
		return OK, cmp.Or(last.Detail, "Running")
	case "idle":
		return OK, cmp.Or(last.Detail, "No rule is on")
	case "stale_feed":
		return Warning, cmp.Or(last.Detail, "The Capital.com feed is not recording")
	}
	return Down, cmp.Or(last.Detail, last.State, "Unknown state")
}

// newsEntry is the calendar's of the US releases the trader keeps entries away from: a warning from 30 days before it runs
// out, past which it trades on without a window. A nil calendar could not be read.
func newsEntry(calendar *market.NewsCalendar, today pytime.Date, kinds []string) Entry {
	if calendar == nil {
		return newsCalendar.is(Warning, "Cannot be read: no window is kept around the releases")
	}
	if said := calendar.Upkeep(today, kinds); said != "" {
		return newsCalendar.is(Warning, said)
	}
	until, _ := calendar.KnownUntil(kinds)
	return newsCalendar.is(OK, "Known until "+until.String())
}

// daysEntry is the calendar's of the US market's holidays and early closes.
func daysEntry(calendar *market.DaysCalendar, today pytime.Date) Entry {
	if calendar == nil {
		return daysCalendar.is(Warning, "Cannot be read: no holiday nor early close is kept")
	}
	if said := calendar.Upkeep(today); said != "" {
		return daysCalendar.is(Warning, said)
	}
	return daysCalendar.is(OK, "Known until "+calendar.Until.String())
}

// backupsEntry is what the last night of the database's dumps did, by the report it left: nil without one, an empty one
// when it cannot be read.
func backupsEntry(last *pyjson.Object, now time.Time, zone *time.Location) Entry {
	if last == nil {
		return backups.is(Unknown, "No dump made yet: the first comes at 02:17 UTC")
	}
	at, ok := momentOf(last.Get("at"))
	if !ok {
		return backups.is(Warning, "Its last report cannot be read")
	}
	written := func(at time.Time) string { return at.In(zone).Format("02/01 15:04") }
	if !pyjson.Truthy(last.Get("ok")) {
		return backups.is(Warning, fmt.Sprintf("The dump of %s failed: %s", written(at), pytext.Str(last.Get("detail"))))
	}
	if now.Sub(at) > dumpStale {
		return backups.is(Warning, "No dump since "+written(at))
	}
	size, _ := pyjson.Real(last.Get("bytes"))
	dumped := fmt.Sprintf("Last dump %s, %.0f MB (%s)", written(at), size/1_000_000, pytext.Str(last.Get("file")))
	offsite, is := last.Get("offsite").(*pyjson.Object)
	if !is {
		return backups.is(OK, dumped+"; not sent off the server")
	}
	sent, was := momentOf(offsite.Get("last_ok_at"))
	why := pytext.Str(offsite.Get("detail"))
	switch {
	case !was:
		return backups.is(Warning, "No copy sent off the server yet: "+why)
	case now.Sub(sent) > copyStale:
		return backups.is(Warning, fmt.Sprintf("No copy sent off the server since %s: %s", written(sent), why))
	case !pyjson.Truthy(offsite.Get("ok")):
		return backups.is(OK, fmt.Sprintf("%s; its copy off the server failed (%s), the last one sent %s", dumped, why, written(sent)))
	}
	return backups.is(OK, dumped+", sent off the server")
}

func momentOf(value any) (time.Time, bool) {
	text, is := value.(string)
	if !is {
		return time.Time{}, false
	}
	at, _, err := pytime.Parse(strings.ReplaceAll(text, "Z", "+00:00"))
	return at, err == nil
}
