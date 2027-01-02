package health

import (
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Beat is what the trader or the position monitor last said of itself, which they do every fifteen seconds.
type Beat struct {
	At      time.Time
	Figures *pyjson.Object
}

// withBeats has the trader and the position monitor judged by what they say of themselves, when they do. A monitor nobody
// can hand a message to stays down: a close asked from the admin would be lost.
func withBeats(entries []Entry, beats map[string]Beat, now time.Time, zone *time.Location) []Entry {
	judged := make([]Entry, len(entries))
	for i, entry := range entries {
		beat, beats := beats[entry.ID]
		switch {
		case beats && entry.ID == trader.ID:
			entry = entry.is(beat.trader(now, zone))
		case beats && entry.ID == positionMonitor.ID && entry.Status != Down:
			entry = entry.is(beat.positionMonitor(now, zone))
		}
		judged[i] = entry
	}
	return judged
}

func (b Beat) silent(now time.Time) (detail string, is bool) {
	long := now.Sub(b.At)
	return fmt.Sprintf("No heartbeat for %d min", minutes(long)), long > beatSilent
}

func (b Beat) object(key string) *pyjson.Object {
	object, _ := b.Figures.Get(key).(*pyjson.Object)
	return object
}

func (b Beat) trader(now time.Time, zone *time.Location) (Status, string) {
	if detail, silent := b.silent(now); silent {
		return Down, detail
	}
	clock := func(value any) string { return clockOf(value, zone) }
	if login := b.object("saxo_login"); pyjson.Truthy(login.Get("renewal_failing_since")) {
		return Warning, fmt.Sprintf("Saxo refuses to renew the login since %s (%s): no new position",
			clock(login.Get("renewal_failing_since")), pytext.Str(login.Get("error")))
	}
	if since := b.Figures.Get("poll_failing_since"); pyjson.Truthy(since) {
		return Warning, fmt.Sprintf("Cannot reach the web server since %s: %s", clock(since), pytext.Str(b.Figures.Get("poll_error")))
	}
	last := clock(b.Figures.Get("last_signal_at"))
	if pyjson.Truthy(b.Figures.Get("signals_silent")) {
		return Warning, "No signal since " + last
	}
	detail := "Polling the web server, last signal " + last
	session := b.object("saxo_session")
	const full = "FullTradingAndChat"
	level := session.Get("trade_level")
	if !pyjson.Truthy(level) || level == full {
		return OK, detail
	}
	if session.Get("wanted") == full {
		refused := ""
		if why := session.Get("request_error"); pyjson.Truthy(why) {
			refused = ": " + pytext.Str(why)
		}
		return Warning, fmt.Sprintf("Saxo serves the session at %s, delayed prices, though WATA asks for the full level%s", pytext.Str(level), refused)
	}
	return OK, detail + "; Saxo session at " + pytext.Str(level)
}

func (b Beat) positionMonitor(now time.Time, zone *time.Location) (Status, string) {
	if detail, silent := b.silent(now); silent {
		return Down, detail
	}
	if intents := b.Figures.List("close_intents"); len(intents) > 0 {
		first, _ := intents[0].(*pyjson.Object)
		more := ""
		if others := int64(len(intents) - 1); others > 0 {
			more = ", and " + counted.Of(others, "other position")
		}
		attempts, _ := first.Get("attempts").(int64)
		return Warning, fmt.Sprintf("Selling position %s since %s (%s: %s)%s", pytext.Str(first.Get("position_id")), clockOf(first.Get("since"), zone),
			counted.Of(attempts, "failed attempt"), pytext.Str(first.Get("last_error")), more)
	}
	if !pyjson.Truthy(b.Figures.Get("stream_connected")) {
		return Warning, "Not connected to Saxo's position stream"
	}
	if since := b.Figures.Get("rest_fallback_since"); pyjson.Truthy(since) {
		return Warning, "The position stream is silent: positions checked through REST since " + clockOf(since, zone)
	}
	if index, is := b.Figures.Get("index_between_quotes").(*pyjson.Object); is {
		if said := indexWarning(index, b.At); said != "" {
			return Warning, said
		}
	}
	if listed, _ := b.Figures.Get("positions_listed").(int64); listed != 0 {
		return OK, fmt.Sprintf("Streaming, %s at Saxo", counted.Of(listed, "position"))
	}
	return OK, "Streaming, no position at Saxo"
}

// indexWarning is what keeps the positions from being judged on the index between Saxo's quotes, "" when nothing does.
func indexWarning(index *pyjson.Object, beat time.Time) string {
	epic := index.Get("epic")
	if !pyjson.Truthy(epic) {
		return "Exits between Saxo's quotes are on, but no index is followed: the Capital.com feed records none for the one indice the trader takes"
	}
	if !pyjson.Truthy(index.Get("in_trading_hours")) {
		return ""
	}
	text, _ := index.Get("quote_at").(string)
	at, _, err := pytime.Parse(text)
	if err != nil {
		return fmt.Sprintf("No quote of %s received: exits wait for Saxo's quotes", pytext.Str(epic))
	}
	if age := pytime.Seconds(beat.Sub(at)); age > indexSilent {
		return fmt.Sprintf("No quote of %s for %d s: exits wait for Saxo's quotes", pytext.Str(epic), int64(age))
	}
	return ""
}

// clockOf is the time of the day of a moment, "?" when there is none.
func clockOf(value any, zone *time.Location) string {
	text, _ := value.(string)
	at, _, err := pytime.Parse(text)
	if err != nil {
		return "?"
	}
	return at.In(zone).Format("15:04")
}
