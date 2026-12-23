// Package enginemonitor is the Engine monitor: how fast the TA engine runs each rule, how late its signals are, and what
// became of them; and the checks of the last minutes, the first failed one of which health says.
//
// The limits are WATA's own, and a check fails at half of one, so that it says so before a signal is lost: a bar older
// than max_signal_age_seconds sends nothing, a run longer than run_timeout_seconds ends its runner, a tick that outlasts
// ten seconds leaves new bars waiting, a feed behind by stale_feed_seconds stops every signal; a live rule's continued
// run that a whole run gave otherwise had its signals from it until then. Health says only what can cost a live signal.
// The shadow runner's troubles, a script that fails and the shadow rules waiting their turn are said on the page alone.
package enginemonitor

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// windowMinutes are those the checks look back over: a trouble is said for this long after it ends, never on and off.
	windowMinutes = 15
	// DefaultHours is the period the page opens on.
	DefaultHours = 24
	// shareOfLimit is the share of the limit it watches at which a check fails.
	shareOfLimit = 0.5
	// slowTicks over the engine's tick in the window fail the check.
	slowTicks   = 3
	memoryShare = 0.85
	liveRunner  = "live"
	shadowOne   = "shadow"

	closeWithEntry    = pine.CloseWithEntry
	closeWithEntryKey = "close_with_entry"
	engineSection     = "trade.config.ta_engine"
	tickSeconds       = int64(pine.EngineTick / time.Second)
)

// periodHours are the periods the page offers, up to the days the engine keeps, and bucketSeconds their bars of time.
var (
	periodHours   = []int64{1, 6, 24, 72, 168, 336, 720}
	bucketSeconds = map[int64]int64{1: 60, 6: 300, 24: 600, 72: 1800, 168: 3600, 336: 7200, 720: 21600}
)

// wholeFor is why a rule's new bars stopped continuing its run, as the charts' marks say it.
var wholeFor = map[string]string{pine.ForHeap: "its runner's heap", pine.ForDifference: "a whole run gave otherwise", pine.ForRunner: "its runner"}

// deliverySteps are those of a live signal sent, each between two moments the journals keep: its signal (s), the run that
// raised it (r: its rule's whose tick_at is the signal's raised_at), the trader's journal (j) and its order (e).
var deliverySteps = []struct{ key, label, moments string }{
	{"close_to_tick", "Bar close → the engine's tick", "s.raised_at - s.bar_closed_at"},
	{"tick_to_run", "Tick → its run began (rules before it)", "r.started_at - s.raised_at"},
	{"run", "The script's run", "r.ended_at - r.started_at"},
	{"run_to_sent", "Run done → sent (journal, web server)", "s.sent_at - r.ended_at"},
	{"sent_to_order", "Sent → the order left (the trader)", "e.sent_at - s.sent_at"},
	{"order_to_saxo", "Order left → Saxo accepted it", "e.accepted_at - e.sent_at"},
	{"saxo_to_position", "Accepted → position confirmed", "e.confirmed_at - e.accepted_at"},
	{"sent_to_decided", "Sent → the trader's outcome, without an order", "CASE WHEN j.outcome <> 'executed' THEN j.decided_at - s.sent_at END"},
	{"close_to_sent", "Bar close → sent", "s.sent_at - s.bar_closed_at"},
	{"close_to_position", "Bar close → position confirmed", "e.confirmed_at - s.bar_closed_at"},
}

// startOf is a text the engine writes up to its first value.
func startOf(template string) string {
	start, _, _ := strings.Cut(template, "%")
	return start
}

// refusals are why a live signal was not sent, by the start of what its journal says.
var refusals = []struct{ key, label, start string }{
	{"not_alone", "Another rule is live on its indice", startOf(pine.NotAlone)},
	{"not_source", "Its indice takes TradingView's signals", startOf(pine.NotSource)},
	{"too_old", "Its bar closed too long before", startOf(pine.TooOld)},
	{"stale_feed", "The Capital.com feed was stale", pine.StaleFeed},
	{"no_sender", "No way to send signals", pine.NoSender},
	{"not_taken", "Not a signal the web server takes", startOf(pine.NotTaken)},
	{"message", "Its message is no WATA signal", "The message"},
}

var traderOutcomes = map[string]string{
	"executed": "Executed", "closed": "Positions closed", "refused": "Refused", "failed": "Failed", "ignored": "Nothing to do",
}

// RefusalReason is the kind of reason a live signal was not sent for.
func RefusalReason(detail any) string {
	if detail == closeWithEntry {
		return closeWithEntryKey
	}
	if text := said(detail); text != "" {
		for _, refusal := range refusals {
			if strings.HasPrefix(text, refusal.start) {
				return refusal.key
			}
		}
	}
	return "other"
}

func notSent(outcome any) bool { return outcome == "refused" || outcome == "failed" }

// said is a value as a sentence quotes it, "" for none.
func said(value any) string {
	if !pyjson.Truthy(value) {
		return ""
	}
	return pytext.Str(value)
}

func or(value any, fallback string) string { return cmp.Or(said(value), fallback) }

func count(row *pyjson.Object, key string) int64 {
	value, _ := pyjson.Whole(row.Get(key))
	return value
}

func sum(rows []*pyjson.Object, key string) int64 {
	var total int64
	for _, row := range rows {
		total += count(row, key)
	}
	return total
}

func number(value any) float64 {
	x, _ := pyjson.Number(value)
	return x
}

// Watched is what the monitor judges by: the engine's settings and state, the rules, and the trading timezone.
type Watched struct {
	Settings pine.EngineSettings
	// ShadowDay is what an engine day of Claude's shadow rules was held to when saved, in ms.
	ShadowDay int
	// Rules are the signal rules by id as rules.json has them now, in the order of the file.
	Rules *pyjson.Object
	// States are how the engine runs them, by id.
	States *pyjson.Object
	Zone   *time.Location
}

func seconds(d time.Duration) int64 { return int64(d / time.Second) }

// KeptDays are the days the engine keeps its measures: what it said it applies, or the configured ones before it did.
func (w Watched) KeptDays(state *pyjson.Object) int64 {
	days := state.In("figures").In("monitoring").Get("days")
	if value, is := pyjson.Whole(days); is && pyjson.IsInt(days) && value > 0 {
		return value
	}
	return int64(w.Settings.MonitoringDays)
}

// Periods are the periods offered, in hours, up to the days kept; those days whole when they are no period of their own.
func Periods(days int64) []int64 {
	var offered []int64
	for _, hours := range periodHours {
		if hours <= days*24 {
			offered = append(offered, hours)
		}
	}
	if !slices.Contains(offered, days*24) {
		offered = append(offered, days*24)
	}
	return offered
}

// PeriodOf is the period asked for, brought down to the days kept; an error for one the page never offers.
func PeriodOf(hours, days int64) (int64, error) {
	offered := Periods(days)
	if slices.Contains(offered, hours) {
		return hours, nil
	}
	if slices.Contains(periodHours, hours) {
		return slices.Max(offered), nil
	}
	listed := make([]string, len(offered))
	for i, entry := range offered {
		listed[i] = strconv.FormatInt(entry, 10)
	}
	return 0, fmt.Errorf("No period of %d h: one of %s", hours, strings.Join(listed, ", "))
}

// BucketOf is the seconds of each bar of time of a period's charts: 60 to 170 of them.
func BucketOf(hours int64) int64 {
	for _, period := range periodHours {
		if hours <= period {
			return bucketSeconds[period]
		}
	}
	return bucketSeconds[periodHours[len(periodHours)-1]]
}

// PeriodStart is the start of the bucket of so many hours ago, so that the bars of time are whole from the first.
func PeriodStart(now time.Time, hours, bucket int64) time.Time {
	start := pytime.Timestamp(now.Add(-time.Duration(hours) * time.Hour))
	return time.Unix(int64(pynum.FloorDiv(start, float64(bucket)))*bucket, 0).UTC()
}

// limits are WATA's limits the checks watch, in ms (MB for memory), as the page draws them.
func (w Watched) limits() *pyjson.Object {
	var shadowDay any
	if w.ShadowDay != 0 {
		shadowDay = w.ShadowDay
	}
	return pyjson.Obj("tick_ms", tickSeconds*1000, "run_timeout_ms", seconds(w.Settings.RunTimeout)*1000,
		"max_signal_age_ms", seconds(w.Settings.MaxSignalAge)*1000, "stale_feed_ms", seconds(w.Settings.StaleFeed)*1000,
		"share", shareOfLimit, "memory_share", memoryShare, "slow_ticks", slowTicks,
		"runner_memory_mb", w.Settings.RunnerMemory, "shadow_runner_memory_mb", w.Settings.ShadowRunnerMemory,
		"shadow_ms_per_tick", seconds(w.Settings.ShadowTime)*1000, "shadow_day_ms", shadowDay)
}

// ruleLimit is how long a run of a rule may take, in ms: the runner's time limit, or its bar when shorter (it would
// fall behind).
func (w Watched) ruleLimit(rule *pyjson.Object) int64 {
	limit := seconds(w.Settings.RunTimeout)
	bars := rule.In("bars")
	if bars.Get("type") == "time" {
		if of, is := pine.TimeframeSeconds(said(bars.Get("timeframe"))); is && of != 0 {
			limit = min(limit, of)
		}
	}
	return limit * 1000
}

// iso is a moment as the answers write it: a number of seconds since 1970 as a moment in UTC.
func iso(value any) any {
	switch v := value.(type) {
	case nil:
		return nil
	case time.Time:
		return pytime.ISO(v)
	}
	if at, is := pyjson.Number(value); is {
		return pytime.ISO(pytime.FromTimestamp(at, time.UTC))
	}
	return value
}

// recording is how the engine keeps its measures: the days it applies and those configured, since when, its last write.
func (w Watched) recording(state *pyjson.Object, keptSince any) *pyjson.Object {
	figures := state.In("figures").In("monitoring")
	truthy := func(key string) any {
		if value := figures.Get(key); pyjson.Truthy(value) {
			return value
		}
		return 0
	}
	return pyjson.Obj("days", w.KeptDays(state), "configured_days", w.Settings.MonitoringDays, "since", iso(keptSince),
		"written_at", iso(figures.Get("written_at")), "waiting", truthy("waiting"), "dropped", truthy("dropped"),
		"error", figures.Get("error"))
}

// duration is a duration as the page says it: 820 ms, 3.4 s, 75 s.
func duration(ms any) string {
	value, is := pyjson.Number(ms)
	switch {
	case !is:
		return "-"
	case value < 1000:
		return fmt.Sprintf("%d ms", pynum.RoundInt(value))
	case value < 10_000:
		return pynum.Fixed(value/1000, 1) + " s"
	}
	return fmt.Sprintf("%d s", pynum.RoundInt(value/1000))
}

func plural(count int64, noun string) string {
	if count == 1 {
		return fmt.Sprintf("%d %s", count, noun)
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

func (w Watched) name(id string) string {
	if rule := w.Rules.In(id); rule != nil {
		return "“" + pytext.Str(rule.Get("name")) + "”"
	}
	return "a rule no longer there (" + id + ")"
}

// sentence is a text as the start of a sentence: a rule no longer there is named in lower case.
func sentence(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(first)) + text[size:]
}

// wholeNow is since when, and why, a rule's new bars no longer continue its run, each a whole run over all its bars until
// the daily restart, as its state says it now; nil while they continue, or never did.
func (w Watched) wholeNow(state *pyjson.Object) *pyjson.Object {
	figures := state.In("figures")
	if !pyjson.Truthy(figures.Get("whole_since")) || pyjson.Truthy(figures.Get("continued")) {
		return nil
	}
	cause := figures.Get("whole_for")
	var setting any
	if cause == pine.ForHeap {
		name, mb := "runner_memory_mb", w.Settings.RunnerMemory
		if figures.Get("runner") == shadowOne {
			name, mb = "shadow_runner_memory_mb", w.Settings.ShadowRunnerMemory
		}
		setting = pyjson.Obj("path", engineSection+"."+name, "mb", mb)
	}
	return pyjson.Obj("since", figures.Get("whole_since"), "why", figures.Get("whole"), "cause", cause,
		"runner", figures.Get("runner"), "setting", setting)
}

// wholeSaid is what the Now panel and health say of a rule that runs whole, its moment in the trading timezone.
func (w Watched) wholeSaid(id string, whole *pyjson.Object) (string, error) {
	at, _, err := pytime.Parse(pytext.Str(whole.Get("since")))
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("%s runs whole at each new bar since %s (%s), until the daily restart at %s UTC.",
		w.name(id), at.In(w.Zone).Format("02 Jan 15:04 MST"), or(whole.Get("why"), "no reason given"), w.Settings.RestartTime)
	if setting := whole.In("setting"); setting != nil {
		text += fmt.Sprintf(" A larger heap for its runner holds its run: %s, %s MB in the configuration, read at the engine's start.",
			pytext.Str(setting.Get("path")), pytext.Str(setting.Get("mb")))
	}
	return sentence(text), nil
}

func check(id, label, state, detail string) *pyjson.Object {
	return pyjson.Obj("id", id, "label", label, "state", state, "detail", detail)
}

func (w Watched) sentCheck(signals []*pyjson.Object) *pyjson.Object {
	const id, label = "sent", "Live signals sent"
	raised := sum(signals, "signals")
	var unsent []*pyjson.Object
	for _, row := range signals {
		if notSent(row.Get("outcome")) && RefusalReason(row.Get("detail")) != closeWithEntryKey {
			unsent = append(unsent, row)
		}
	}
	if len(unsent) > 0 {
		worst := unsent[0]
		rules := map[any]bool{}
		for _, row := range unsent {
			if count(row, "signals") > count(worst, "signals") {
				worst = row
			}
			rules[row.Get("rule_id")] = true
		}
		fallback := "refused"
		if worst.Get("outcome") == "failed" {
			fallback = "not answered"
		}
		others := ""
		if len(rules) > 1 {
			others = fmt.Sprintf(" and %d other rule(s)", len(rules)-1)
		}
		return check(id, label, "fail", fmt.Sprintf("%s of %s%s not sent: %s.", plural(sum(unsent, "signals"), "live signal"),
			w.name(pytext.Str(worst.Get("rule_id"))), others, or(worst.Get("detail"), fallback)))
	}
	if raised == 0 {
		return check(id, label, "pass", fmt.Sprintf("No live signal in the last %d minutes.", windowMinutes))
	}
	return check(id, label, "pass", plural(raised, "live signal")+", none refused.")
}

func (w Watched) ageCheck(runs []*pyjson.Object) *pyjson.Object {
	const id, label = "age", "Live bars run in time"
	limit := seconds(w.Settings.MaxSignalAge) * 1000
	var worst *pyjson.Object
	for _, row := range runs {
		if row.Get("mode") == "live" && row.Get("age_max_ms") != nil &&
			(worst == nil || number(row.Get("age_max_ms")) > number(worst.Get("age_max_ms"))) {
			worst = row
		}
	}
	if worst == nil {
		return check(id, label, "open", fmt.Sprintf("No live rule ran on a new bar in the last %d minutes.", windowMinutes))
	}
	age := worst.Get("age_max_ms")
	if number(age) > shareOfLimit*float64(limit) {
		return check(id, label, "fail", fmt.Sprintf("A bar of %s reached the engine %s after it closed: its signal is refused past %s.",
			w.name(pytext.Str(worst.Get("rule_id"))), duration(age), duration(limit)))
	}
	return check(id, label, "pass", fmt.Sprintf("Live bars reached the engine at most %s after they closed (refused past %s).",
		duration(age), duration(limit)))
}

func (w Watched) runsCheck(runs []*pyjson.Object) *pyjson.Object {
	const id, label = "runs", "Runs within their limits"
	var onLive []*pyjson.Object
	for _, row := range runs {
		if row.Get("runner") == liveRunner {
			onLive = append(onLive, row)
		}
	}
	if len(onLive) == 0 {
		return check(id, label, "open", fmt.Sprintf("Nothing ran on the live runner in the last %d minutes.", windowMinutes))
	}
	for _, row := range onLive {
		if pyjson.Truthy(row.Get("ended")) {
			return check(id, label, "fail", fmt.Sprintf(
				"The live runner ended while it ran %s: %s. Its rules loaded again, and the alerts of that bar were not sent.",
				w.name(pytext.Str(row.Get("rule_id"))), or(row.Get("last_failure"), "no reason given")))
		}
	}
	type timed struct {
		share float64
		row   *pyjson.Object
		ms    any
		limit int64
		load  bool
	}
	timeout := seconds(w.Settings.RunTimeout) * 1000
	var worst *timed
	measure := func(row *pyjson.Object, ms any, limit int64, load bool) {
		if ms != nil && (worst == nil || number(ms)/float64(limit) > worst.share) {
			worst = &timed{number(ms) / float64(limit), row, ms, limit, load}
		}
	}
	for _, row := range onLive {
		measure(row, row.Get("append_max_ms"), w.ruleLimit(w.Rules.In(pytext.Str(row.Get("rule_id")))), false)
		measure(row, row.Get("load_max_ms"), timeout, true)
	}
	if worst == nil {
		return check(id, label, "open", "No run on the live runner was timed.")
	}
	name := w.name(pytext.Str(worst.row.Get("rule_id")))
	if worst.share > shareOfLimit {
		if worst.load {
			return check(id, label, "fail", fmt.Sprintf("Loading the history of %s took %s, over half of the runner's time limit (%s).",
				name, duration(worst.ms), duration(worst.limit)))
		}
		return check(id, label, "fail", fmt.Sprintf("A run of %s took %s, over half of its limit (%s).",
			name, duration(worst.ms), duration(worst.limit)))
	}
	what := "The slowest run"
	if worst.load {
		what = "Its history's load"
	}
	return check(id, label, "pass", fmt.Sprintf("%s on the live runner took %s (%s, its limit %s).",
		what, duration(worst.ms), name, duration(worst.limit)))
}

func ticksCheck(ticks *pyjson.Object) *pyjson.Object {
	const id, label = "ticks", "Ticks on time"
	if !pyjson.Truthy(ticks.Get("ticks")) {
		return check(id, label, "open", fmt.Sprintf("No tick in the last %d minutes.", windowMinutes))
	}
	if slow := count(ticks, "slow_ticks"); slow >= slowTicks {
		return check(id, label, "fail", fmt.Sprintf("%s took longer than %d s: new bars waited for the next one.",
			plural(slow, "tick"), tickSeconds))
	}
	if steadiest := ticks.Get("steady_tick_max_ms"); steadiest != nil {
		return check(id, label, "pass", fmt.Sprintf("Ticks took %s at most, one every %d s (the daily restart, loads and checks aside).",
			duration(steadiest), tickSeconds))
	}
	return check(id, label, "pass", "Every tick had a load, a check or the daily restart: none to judge by.")
}

func (w Watched) feedCheck(ticks *pyjson.Object) *pyjson.Object {
	const id, label = "feed", "Feed up to date"
	lag, limit := ticks.Get("feed_lag_max_ms"), seconds(w.Settings.StaleFeed)*1000
	if lag == nil {
		return check(id, label, "open", fmt.Sprintf("The feed's bars were not read in the last %d minutes.", windowMinutes))
	}
	if number(lag) > shareOfLimit*float64(limit) {
		return check(id, label, "fail", fmt.Sprintf("The Capital.com feed fell %s behind: nothing is sent past %s.",
			duration(lag), duration(limit)))
	}
	return check(id, label, "pass", fmt.Sprintf(
		"The Capital.com feed was %s behind at most, the engine's first tick after a start aside (nothing is sent past %s).",
		duration(lag), duration(limit)))
}

func memoryCheck(ticks *pyjson.Object) *pyjson.Object {
	const id, label = "memory", "Memory"
	if kills := count(ticks, "oom_kills"); kills > 0 {
		return check(id, label, "fail", fmt.Sprintf("The kernel stopped %s of the engine's container for memory.", plural(kills, "process")))
	}
	used, limit := ticks.Get("memory_used_max_mb"), ticks.Get("memory_limit_mb")
	if used == nil || !pyjson.Truthy(limit) {
		return check(id, label, "open", "The container's memory cannot be read here (it is, on Linux with cgroup v2).")
	}
	megabytes := func(value any) string { return pynum.GroupedInt(pynum.RoundInt(number(value))) }
	if number(used) > memoryShare*number(limit) {
		return check(id, label, "fail", fmt.Sprintf("The container used %s MB of its %s MB: at its limit, the kernel stops a runner.",
			megabytes(used), megabytes(limit)))
	}
	return check(id, label, "pass", fmt.Sprintf("The container used %s MB of its %s MB at most.", megabytes(used), megabytes(limit)))
}

func (w Watched) continuedCheck(found []*pyjson.Object) (*pyjson.Object, error) {
	const id, label = "continued", "Continued runs as whole runs"
	var live []*pyjson.Object
	for _, row := range found {
		if row.Get("mode") == "live" {
			live = append(live, row)
		}
	}
	for _, row := range live {
		if pyjson.Truthy(row.Get("differed")) {
			return check(id, label, "fail", fmt.Sprintf(
				"A whole run of %s gave otherwise than its continued run (%s): it runs whole at each new bar from now on, "+
					"and its signals since its last check were the continued run's.",
				w.name(pytext.Str(row.Get("rule_id"))), or(row.Get("last_difference"), "no detail"))), nil
		}
	}
	// A live rule whose run was let go earlier still runs whole: each of its bars a run over all of them.
	for rule := range w.States.Keys() {
		state := w.States.In(rule)
		if state.Get("mode") != "live" {
			continue
		}
		if whole := w.wholeNow(state); whole != nil {
			text, err := w.wholeSaid(rule, whole)
			return check(id, label, "fail", text), err
		}
	}
	if len(live) == 0 {
		return check(id, label, "open", fmt.Sprintf("No live rule's continued run was checked in the last %d minutes.", windowMinutes)), nil
	}
	return check(id, label, "pass", plural(sum(live, "checks"), "check")+" of the live rules' continued runs against a whole run: the same."), nil
}

// Checks are what the last minutes say of what can cost a live signal, in health's order.
func (w Watched) Checks(recent Recent) ([]*pyjson.Object, error) {
	continued, err := w.continuedCheck(recent.Checks)
	if err != nil {
		return nil, err
	}
	return []*pyjson.Object{
		w.sentCheck(recent.Signals), w.ageCheck(recent.Runs), w.runsCheck(recent.Runs), ticksCheck(recent.Ticks),
		w.feedCheck(recent.Ticks), memoryCheck(recent.Ticks), continued,
	}, nil
}

// HealthWarning is what health says of the TA engine when a check failed: the first, and how many more; "" for none.
func HealthWarning(checks []*pyjson.Object) string {
	var failed []*pyjson.Object
	for _, one := range checks {
		if one.Get("state") == "fail" {
			failed = append(failed, one)
		}
	}
	if len(failed) == 0 {
		return ""
	}
	if len(failed) == 1 {
		return failed[0].Text("detail")
	}
	return fmt.Sprintf("%s (%d more on the Engine monitor)", failed[0].Text("detail"), len(failed)-1)
}

// notes are what the page says beside the checks: nothing a live signal waits on.
func (w Watched) notes(recent Recent, kept *pyjson.Object) ([]any, error) {
	notes := []any{}
	// A shadow rule whose run was let go (a live one fails a check): first, what slows the engine most.
	for id := range w.States.Keys() {
		state := w.States.In(id)
		if state.Get("mode") == "live" {
			continue
		}
		if whole := w.wholeNow(state); whole != nil {
			text, err := w.wholeSaid(id, whole)
			if err != nil {
				return nil, err
			}
			notes = append(notes, text)
		}
	}
	for _, row := range recent.Runs {
		id := pytext.Str(row.Get("rule_id"))
		name, rule := w.name(id), w.Rules.In(id)
		shadow, appended := row.Get("runner") == shadowOne, row.Get("append_max_ms")
		if shadow && pyjson.Truthy(row.Get("ended")) {
			notes = append(notes, fmt.Sprintf(
				"The shadow rules' runner ended while it ran %s (%s): the shadow rules loaded again, no live rule was touched.",
				name, or(row.Get("last_failure"), "no reason given")))
		} else if shadow && appended != nil {
			if limit := w.ruleLimit(rule); number(appended) > shareOfLimit*float64(limit) {
				notes = append(notes, fmt.Sprintf("%s took %s a run on the shadow runner, over half of its limit (%s).",
					name, duration(appended), duration(limit)))
			}
		}
		if pyjson.Truthy(row.Get("failed")) {
			notes = append(notes, fmt.Sprintf("The script of %s failed %s: %s.",
				name, plural(count(row, "failed"), "time"), or(row.Get("last_failure"), "no reason given")))
		}
		if most := w.ShadowDay; pyjson.Truthy(rule.Get("made_by")) && most != 0 && number(appended) > float64(most) {
			notes = append(notes, fmt.Sprintf(
				"%s took %s a run, over the %s an engine day of it was held to when it was saved (admin.mcp.shadow_day_ms).",
				name, duration(appended), duration(most)))
		}
	}
	for _, row := range recent.Checks {
		if row.Get("mode") != "live" && pyjson.Truthy(row.Get("differed")) {
			notes = append(notes, fmt.Sprintf(
				"A whole run of %s gave otherwise than its continued run (%s): it runs whole at each new bar until the engine starts again.",
				w.name(pytext.Str(row.Get("rule_id"))), or(row.Get("last_difference"), "no detail")))
		}
	}
	for _, row := range recent.Deferred {
		ticks := count(row, "ticks")
		notes = append(notes, fmt.Sprintf("%s waited %s for the shadow rules' share of a tick (%d s): its bars waited with it, none was lost.",
			w.name(pytext.Str(row.Get("rule_id"))), plural(ticks, "tick"), seconds(w.Settings.ShadowTime)))
	}
	if pyjson.Truthy(kept.Get("dropped")) {
		why := ""
		if pyjson.Truthy(kept.Get("error")) {
			why = ": " + pytext.Str(kept.Get("error"))
		}
		notes = append(notes, fmt.Sprintf("%s of measures could not be written since the engine started%s.",
			plural(count(kept, "dropped"), "tick"), why))
	}
	return notes, nil
}
