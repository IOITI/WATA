package feed

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// lately is what the figures of the quotes, their rate and their delays, are of: in seconds.
	lately = 60
	// again is how recent the last bar must be for the feed to be recording again.
	again = 30 * time.Second
	// loginIs is where a login that is refused is put right.
	loginIs = "CAPITAL_API_KEY, CAPITAL_IDENTIFIER and CAPITAL_PASSWORD in .env"
)

// writeState writes what the feed is doing, for the console: the age of it says whether the feed runs at all. Not while
// the database takes no bar.
func (r *recorder) writeState(ctx context.Context) {
	state := r.state() // which lets go of the quotes of more than a minute ago, whether it is written or not
	if r.databaseSays() != "" {
		return
	}
	writing, written := context.WithTimeout(ctx, databaseWithin)
	defer written()
	if err := r.store.WriteFeedState(writing, state); err != nil && ctx.Err() == nil {
		r.log.Debug("The feed's state could not be written: " + words(err))
	}
}

// state is what the feed is doing.
func (r *recorder) state() postgres.FeedState {
	stream, refused := r.stream(), r.market.Refusal()
	is, detail := "streaming", "Streaming "+strings.Join(r.settings.Epics(), ", ")
	switch {
	case refused != "":
		is, detail = "refused", fmt.Sprintf("Capital.com refused the login (%s): check %s", refused, loginIs)
	case stream.Since.IsZero():
		is, detail = "connecting", "Connecting to Capital.com's stream"
		if stream.LastBreak != "" {
			detail += " (last break: " + stream.LastBreak + ")"
		}
	case !r.expects():
		is, detail = "market_closed", "Every market followed is closed"
	}
	now := time.Now()
	return postgres.FeedState{
		UpdatedAt: now, StartedAt: r.started, Version: r.version, Environment: r.settings.Environment,
		State: is, Detail: r.scrub(detail), Figures: r.figures(now, stream),
	}
}

func (r *recorder) figures(now time.Time, stream capital.Status) *pyjson.Object {
	quotes, late := r.arrived(now)
	delays := pyjson.Obj("p50", percentile(late, 0.5), "p95", percentile(late, 0.95), "max", percentile(late, 1), "count", len(late))
	live := r.live.figures()
	days, lastDay := 0, ""
	if r.days != nil {
		days, lastDay = r.days.figures()
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	instruments := make([]any, len(r.settings.Instruments))
	for i, one := range r.settings.Instruments {
		instruments[i] = r.followed[one.Epic].figures(now, stream)
	}
	return pyjson.Obj(
		"instruments", instruments,
		"quotes_per_minute", quotes,
		"delay_ms", delays,
		"stream", pyjson.Obj(
			"connected", !stream.Since.IsZero(), "since", moment(stream.Since), "connections", stream.Connections,
			"last_error", r.orNothing(stream.LastBreak),
		),
		"live", pyjson.Obj("sent", live.sent, "dropped", live.dropped, "failing", live.failing, "last_error", r.orNothing(live.lastError)),
		"minutes", pyjson.Obj("enabled", r.settings.Minutes, "last", moment(r.minutesAt), "error", r.orNothing(r.minutesErr)),
		"day_files", pyjson.Obj("enabled", r.settings.DayFiles, "written", days, "last", r.orNothing(lastDay)),
		"quote_files", r.quoteFigures(now),
		"rest_error", r.orNothing(r.marketsErr),
		"pending_buckets", len(r.pending),
		"dropped_buckets", r.lost,
		"last_bar_at", moment(r.barsUntil),
	)
}

func (f *followed) figures(now time.Time, stream capital.Status) *pyjson.Object {
	is := "unknown"
	open, known := f.open(now)
	switch {
	case open:
		is = "open"
	case known:
		is = "closed"
	}
	var opens time.Time
	if f.hours != nil && !open {
		opens, _ = f.hours.Next(now)
	}
	var status, answer any
	if f.status != nil {
		status = *f.status
	}
	if said, is := stream.Answers[f.Epic]; is {
		answer = said
	}
	return pyjson.Obj(
		"epic", f.Epic, "label", f.Label, "name", orNone(f.name), "market", is, "status", status,
		"last_quote_at", moment(f.lastQuote), "next_opening", moment(opens), "subscription", answer,
	)
}

// quoteFigures are what became of the quotes kept in files. failed stays 0: taking one cannot fail here.
func (r *recorder) quoteFigures(now time.Time) *pyjson.Object {
	if r.quotes == nil {
		return pyjson.Obj("enabled", false)
	}
	did, waiting := r.quotes.figures()
	var at any
	if !did.at.IsZero() {
		at = pytime.ISOSeconds(did.at.UTC())
	}
	return pyjson.Obj(
		"enabled", true, "written_today", did.written[pytime.DateOf(now.UTC())], "pending_bytes", waiting,
		"dropped", did.dropped, "late", did.late, "last_finished", r.orNothing(did.finished), "last_write_at", at,
		"locked_out", did.lockedOut, "error", r.orNothing(did.err), "failed", 0,
	)
}

// arrived gives how many quotes came lately, and how late each was that says when it was quoted, the least first.
func (r *recorder) arrived(now time.Time) (quotes int, late []float64) {
	r.mu.Lock()
	recent := slices.IndexFunc(r.arrivals, func(one arrival) bool { return seconds(now)-one.at <= lately })
	if recent < 0 {
		recent = len(r.arrivals)
	}
	r.arrivals = slices.Delete(r.arrivals, 0, recent)
	quotes = len(r.arrivals)
	for _, one := range r.arrivals {
		if one.timed {
			late = append(late, one.late)
		}
	}
	r.mu.Unlock()
	slices.Sort(late)
	return quotes, late
}

// percentile is the value under which a share of them is, nil when there is none.
func percentile(sorted []float64, share float64) any {
	if len(sorted) == 0 {
		return nil
	}
	return shareOf(sorted, share)
}

func shareOf(sorted []float64, share float64) float64 {
	return sorted[pynum.RoundInt(share*float64(len(sorted)-1))]
}

// moment is one as the console reads it, nil when there is none.
func moment(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format(pytime.Zulu)
}

// orNothing is a text without the login, nil when it is empty.
func (r *recorder) orNothing(text string) any {
	if text == "" {
		return nil
	}
	return r.scrub(text)
}

func orNone(text *string) any {
	if text == nil {
		return nil
	}
	return *text
}

// beHeard says to Telegram that nothing is recorded any more while a market is open, once, then that it is again; and,
// once too, that Capital.com refuses the login.
func (r *recorder) beHeard(ctx context.Context) {
	now := time.Now()
	refused := r.market.Refusal()
	if refused != "" && refused != r.refusalSaid {
		r.say(ctx, fmt.Sprintf("WATA Capital.com feed: Capital.com refused the login (%s). Check %s, then restart the feed.", refused, loginIs))
	}
	r.refusalSaid = refused

	open := r.expects()
	switch {
	case !open:
		r.openSince = time.Time{} // a closed market is silent: nothing to count
	case r.openSince.IsZero():
		r.openSince = now
	}
	last := r.lastBar()
	if r.silent {
		if !last.IsZero() && now.Sub(last) <= again {
			r.silent = false
			r.say(ctx, "WATA Capital.com feed: recording again.")
		}
		return
	}
	since := r.openSince
	if last.After(since) {
		since = last
	}
	if nothingFor := now.Sub(since); open && nothingFor >= r.settings.AlertAfter {
		r.silent = true
		r.say(ctx, fmt.Sprintf(
			"WATA Capital.com feed: nothing recorded for %d min while the market is open, %s. These prices cannot be fetched later.",
			nothingFor/time.Minute, r.why(),
		))
	}
}

// why is why nothing is recorded.
func (r *recorder) why() string {
	stream, refused := r.stream(), r.market.Refusal()
	switch says := r.databaseSays(); {
	case says != "":
		r.mu.Lock()
		defer r.mu.Unlock()
		return fmt.Sprintf("the database does not take the bars (%s); %d bucket(s) are waiting", says, len(r.pending))
	case refused != "":
		return fmt.Sprintf("Capital.com refuses the login (%s)", refused)
	case stream.Since.IsZero() && stream.LastBreak != "":
		return "the stream is not connected (" + stream.LastBreak + ")"
	case stream.Since.IsZero():
		return "the stream is not connected"
	}
	return "no quote is arriving from Capital.com"
}

// say says something in the log and to Telegram.
func (r *recorder) say(ctx context.Context, text string) {
	text = r.scrub(text)
	r.log.Warn(text)
	telling, told := context.WithTimeout(ctx, telegramWithin)
	defer told()
	if err := r.tell(telling, text); err != nil && ctx.Err() == nil {
		r.log.Warn("The Telegram notification could not be sent: " + words(err))
	}
}
