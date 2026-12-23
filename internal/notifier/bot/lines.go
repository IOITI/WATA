package bot

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// A service is taken for stopped once it has written nothing for this long, as the admin takes it: the recorder writes a
// line every ten seconds, the feed its state as often (every minute while it is idle), the engine at each tick.
const (
	recorderSilentAfter = 70 * time.Second
	feedSilentAfter     = 90 * time.Second
	engineSilentAfter   = 180 * time.Second
	// A live value older than this is said to be old: the monitor writes one every few seconds.
	liveValueFresh = 60 * time.Second
)

const (
	nextReleaseDays  = 45 // how far ahead the next US release is looked for
	longestReason    = 140
	longestName      = 60
	shortReason      = 60
	refusal          = "Breaking trading rule: "
	fullTradingLevel = "FullTradingAndChat"
)

// clock says moments as the operator reads them: now, in the trading timezone, and that timezone's name.
type clock struct {
	now  time.Time
	zone string
}

// say gives a moment's hour, with its day unless that is today; "?" for none.
func (c clock) say(moment *time.Time) string { return c.with("15:04", moment) }

func (c clock) with(hour string, moment *time.Time) string {
	if moment == nil {
		return "?"
	}
	local := moment.In(c.now.Location())
	if pytime.DateOf(local) == pytime.DateOf(c.now) {
		return local.Format(hour)
	}
	return local.Format("Mon 2 Jan " + hour)
}

// beside gives a moment's hour alone when it falls on the day of another.
func (c clock) beside(moment, other float64) string {
	local := pytime.FromTimestamp(moment, c.now.Location())
	if pytime.DateOf(local) == pytime.DateOf(pytime.FromTimestamp(other, c.now.Location())) {
		return local.Format("15:04")
	}
	return c.say(&local)
}

func (c clock) ago(moment *time.Time) string {
	if moment == nil {
		return "?"
	}
	switch seconds := max(0, int(c.now.Sub(*moment)/time.Second)); {
	case seconds < 120:
		return fmt.Sprintf("%d s ago", seconds)
	case seconds < 7200:
		return fmt.Sprintf("%d min ago", seconds/60)
	case seconds < 172800:
		return fmt.Sprintf("%d h ago", seconds/3600)
	default:
		return fmt.Sprintf("%d days ago", seconds/86400)
	}
}

// silent says whether a moment is further back than a service may be without a word.
func (c clock) silent(last time.Time, after time.Duration) bool { return c.now.Sub(last) > after }

// today is the trading timezone's day, from the moment it starts until the moment it ends.
func (c clock) today() (from, until time.Time) {
	day, zone := pytime.DateOf(c.now), c.now.Location()
	return day.Localize(0, 0, 0, zone), day.Add(1).Localize(0, 0, 0, zone)
}

// signed writes a figure with its sign, a minus that is one.
func signed(x float64, unit string) string {
	return strings.ReplaceAll(pynum.Signed(x, 2), "-", "−") + " " + unit
}

func percent(x *float64) string {
	if x == nil {
		return "?"
	}
	return signed(*x, "%")
}

func price(x *float64) string {
	if x == nil {
		return "?"
	}
	return pynum.Fixed(*x, 2) + " €"
}

// side is a position's direction: Long, or Short.
func side(direction *string) string {
	if text(direction) == "" {
		return "?"
	}
	first, size := utf8.DecodeRuneInString(*direction)
	return string(unicode.ToTitle(first)) + strings.ToLower((*direction)[size:])
}

func count(number int, word string) string {
	if number == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", number, word)
}

func text(kept *string) string {
	if kept == nil {
		return ""
	}
	return *kept
}

func orUnknown(kept *string) string {
	if text(kept) == "" {
		return "?"
	}
	return *kept
}

var manyDigits = regexp.MustCompile(`\p{Nd}{7,}`)

// withoutIDs takes out the numbers of seven digits and more that stand alone: ids.
func withoutIDs(said string) string {
	inAWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }
	var kept strings.Builder
	end := 0
	for _, at := range manyDigits.FindAllStringIndex(said, -1) {
		before, _ := utf8.DecodeLastRuneInString(said[:at[0]])
		after, _ := utf8.DecodeRuneInString(said[at[1]:])
		if inAWord(before) || inAWord(after) {
			continue
		}
		kept.WriteString(said[end:at[0]] + "…")
		end = at[1]
	}
	return kept.String() + said[end:]
}

// cleaned is what a service wrote, fit for the chat: its secrets masked as in the logs, on one line, without an id, cut.
func (c *Commands) cleaned(written string, longest int) string {
	said := withoutIDs(pytext.Strip(strings.ReplaceAll(c.redact(written), "\n", " ")))
	if pytext.Len(said) <= longest {
		return said
	}
	return strings.TrimRightFunc(pytext.Head(said, longest-1), pytext.IsSpace) + "…"
}

// figures are what a service says of itself, beside being alive.
func figures(of *postgres.SeenService) *pyjson.Object {
	value, _ := pyjson.UnmarshalString(text(of.Figures))
	object, _ := value.(*pyjson.Object)
	return object
}

// since is the moment kept under a name of the figures; nil when there is none.
func since(figures *pyjson.Object, name string) *time.Time {
	written, _ := figures.Get(name).(string)
	moment, _, err := pytime.Parse(written)
	if err != nil {
		return nil
	}
	return &moment
}

func within(figures *pyjson.Object, name string) *pyjson.Object {
	object, _ := figures.Get(name).(*pyjson.Object)
	return object
}

func traderLine(trader *postgres.SeenService, at clock) string {
	if trader == nil {
		return "Trader: no heartbeat in the database"
	}
	if at.silent(trader.At, program.SilentAfter) {
		return "Trader: DOWN, last heartbeat " + at.ago(&trader.At)
	}
	version := ""
	if text(trader.Version) != "" {
		version = " (v" + *trader.Version + ")"
	}
	seen := figures(trader)
	lastSignal := since(seen, "last_signal_at")
	var notes []string
	if failing := since(within(seen, "saxo_login"), "renewal_failing_since"); failing != nil {
		notes = append(notes, "Saxo refuses to renew the login since "+at.say(failing)+": no new position")
	}
	if failing := since(seen, "poll_failing_since"); failing != nil {
		notes = append(notes, "cannot reach the web server since "+at.say(failing))
	}
	if pyjson.Truthy(seen.Get("signals_silent")) {
		notes = append(notes, "no signal since "+at.say(lastSignal))
	}
	if level, _ := within(seen, "saxo_session").Get("trade_level").(string); level != "" && level != fullTradingLevel {
		notes = append(notes, "Saxo serves the session at "+level+": delayed prices")
	}
	switch {
	case len(notes) > 0:
		return "Trader: WARNING" + version + ", " + strings.Join(notes, "; ")
	case lastSignal != nil:
		return "Trader: running" + version + ", last signal " + at.say(lastSignal)
	}
	return "Trader: running" + version
}

func monitorLine(monitor *postgres.SeenService, at clock) string {
	if monitor == nil {
		return "Position monitor: no heartbeat in the database"
	}
	if at.silent(monitor.At, program.SilentAfter) {
		return "Position monitor: DOWN, last heartbeat " + at.ago(&monitor.At)
	}
	seen := figures(monitor)
	if sales, _ := seen.Get("close_intents").([]any); len(sales) > 0 {
		first, _ := sales[0].(*pyjson.Object)
		attempts, _ := pyjson.Whole(first.Get("attempts"))
		line := fmt.Sprintf("Position monitor: WARNING, selling a position since %s (%s)",
			at.say(since(first, "since")), count(int(attempts), "failed attempt"))
		if len(sales) > 1 {
			line += ", and " + count(len(sales)-1, "other position")
		}
		return line
	}
	if !pyjson.Truthy(seen.Get("stream_connected")) {
		return "Position monitor: WARNING, not connected to Saxo's position stream"
	}
	if silent := since(seen, "rest_fallback_since"); silent != nil {
		return "Position monitor: WARNING, the position stream is silent: positions checked through REST since " + at.say(silent)
	}
	if listed, _ := pyjson.Whole(seen.Get("positions_listed")); listed != 0 {
		return "Position monitor: streaming, " + count(int(listed), "position") + " at Saxo"
	}
	return "Position monitor: streaming, no position at Saxo"
}

func pauseLine(pause postgres.SeenPause, at clock) string {
	if pause.Since == nil {
		return "Entries: taken (not paused)"
	}
	by := "from the admin"
	switch {
	case pause.AccountGuard != nil:
		by = "by the account guard"
	case pause.EdgeGuard != nil:
		by = "by the edge guard"
	}
	return "Entries: PAUSED " + by + " since " + at.say(pause.Since)
}

func saxoLine(login *postgres.SeenLogin, at clock) string {
	switch {
	case login == nil:
		return "Saxo login: none in the database"
	case login.NeedsAuthorization != nil:
		return "Saxo login: NEEDS AUTHORISING since " + at.say(login.NeedsAuthorization) + " (the admin's Saxo page)"
	case login.RefreshExpires == nil:
		return "Saxo login: no refresh token"
	case !login.RefreshExpires.After(at.now):
		return "Saxo login: EXPIRED at " + at.say(login.RefreshExpires) + " (the admin's Saxo page)"
	}
	return "Saxo login: renewable until " + at.say(login.RefreshExpires)
}

func stateLine(name string, last *postgres.SeenState, silentAfter time.Duration, at clock) string {
	switch {
	case last == nil:
		return name + ": never ran"
	case at.silent(last.At, silentAfter):
		return name + ": SILENT, last sign " + at.ago(&last.At)
	case last.State == "":
		return name + ": running, " + at.ago(&last.At)
	}
	return name + ": " + last.State + ", " + at.ago(&last.At)
}

func positionsLine(open []postgres.SeenPosition) string {
	if len(open) == 0 {
		return "Positions: none open"
	}
	results := make([]string, len(open))
	for i, position := range open {
		results[i] = percent(position.Performance)
	}
	return fmt.Sprintf("Positions: %d open, live %s", len(open), strings.Join(results, ", "))
}

func todayLine(closed []postgres.SeenTrade) string {
	if len(closed) == 0 {
		return "Today: no trade closed"
	}
	results, profits := make([]float64, len(closed)), make([]float64, len(closed))
	for i, trade := range closed {
		if trade.Performance != nil {
			results[i] = *trade.Performance
		}
		if trade.Profit != nil {
			profits[i] = *trade.Profit
		}
	}
	_, now := rules.BestAndNow(results)
	return fmt.Sprintf("Today: %s closed, %s compounded, %s", count(len(closed), "trade"), signed(now, "%"), signed(pynum.Sum(profits), "€"))
}

var newYork = pytime.MustZone("America/New_York")

// marketLine is the US market's day when it is no ordinary one; "" when it is.
func marketLine(calendar *market.DaysCalendar, at clock) string {
	today := market.NewYorkDay(pytime.Timestamp(at.now))
	if closed, is := calendar.Closed(today); is {
		return "US market: CLOSED today (" + closed.Name + ")"
	}
	if early, is := calendar.EarlyClose(today); is {
		return "US market: closes early today, at " + pytime.FromTimestamp(early.Close, newYork).Format("15:04") + " New York (" + early.Name + ")"
	}
	return ""
}

// releaseLine is the next US release the rule names, and the window it keeps; without a rule, the next of those WATA
// knows a day by.
func releaseLine(calendar *market.NewsCalendar, rule *market.NewsRule, at clock) string {
	kept := market.DefaultNewsRule()
	if rule != nil {
		kept = *rule
	}
	now := pytime.Timestamp(at.now)
	window, found := kept.Upcoming(calendar, now, nextReleaseDays)
	if !found {
		line := fmt.Sprintf("Next US release: none in the next %d days", nextReleaseDays)
		if until, known := calendar.KnownUntil(kept.Kinds); known && until.Before(pytime.DateOf(at.now).Add(nextReleaseDays)) {
			line += ": the calendar ends on " + until.String()
		}
		return line
	}
	released := pytime.FromTimestamp(window.Release.Moment, time.UTC)
	line := "Next US release: " + window.Release.Kind + " " + at.say(&released)
	switch span := fmt.Sprintf("no entry from %s to %s", at.beside(window.Start, window.Release.Moment), at.beside(window.End, window.Release.Moment)); {
	case rule == nil:
		return line + " (no window kept: no macro_news rule)"
	case window.Start <= now:
		return line + ", IN ITS WINDOW NOW: " + span
	default:
		return line + ", " + span
	}
}

func (c *Commands) positionLines(p postgres.SeenPosition, worst *float64, at clock) string {
	name := c.cleaned(text(p.Name), longestName)
	if name != "" {
		name = " · " + name
	}
	amount := "?"
	if p.Amount != nil && *p.Amount != 0 {
		amount = fmt.Sprint(*p.Amount)
	}
	live := "No live value yet"
	if p.Bid != nil {
		live = fmt.Sprintf("Now %s (%s), %s", price(p.Bid), percent(p.Performance), at.ago(p.QuotedAt))
		if p.QuotedAt != nil && at.silent(*p.QuotedAt, liveValueFresh) {
			live += " (OLD)"
		}
	}
	lowest := "not recorded"
	if worst != nil {
		lowest = percent(worst)
	}
	return strings.Join([]string{
		side(p.Direction) + name,
		fmt.Sprintf("Bought %s: %s at %s", at.say(p.OpenedAt), amount, price(p.OpenPrice)),
		live,
		fmt.Sprintf("Best %s, worst %s", percent(p.Best), lowest),
	}, "\n")
}

func (c *Commands) tradeLine(trade postgres.SeenTrade, at clock) string {
	line := fmt.Sprintf("%s → %s  %s  %s", at.say(trade.OpenedAt), at.say(trade.ClosedAt), side(trade.Direction), percent(trade.Performance))
	if reason := c.cleaned(text(trade.Reason), shortReason); reason != "" {
		line += "  " + reason
	}
	return line
}

func (c *Commands) signalLine(signal postgres.SeenSignal, at clock) string {
	when := signal.ReceivedAt
	if when == nil {
		when = signal.DecidedAt
	}
	line := at.with("15:04:05", when) + " " + orUnknown(signal.Action) + " " + orUnknown(signal.Index)
	if signal.Confidence != nil {
		line += ", confidence " + pynum.Fixed(*signal.Confidence, 2)
	}
	line += ": " + orUnknown(signal.Outcome)
	if reason := c.cleaned(strings.TrimPrefix(text(signal.Reason), refusal), longestReason); reason != "" {
		line += ", " + reason
	}
	return line
}
