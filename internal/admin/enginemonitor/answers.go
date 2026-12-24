package enginemonitor

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// rounded is a number of milliseconds to a tenth, null for none.
func rounded(value any) any {
	if x, is := pyjson.Number(value); is {
		return pynum.Round(x, 1)
	}
	return nil
}

func lastTick(row *pyjson.Object) *pyjson.Object {
	if row == nil || row.Len() == 0 {
		return nil
	}
	tick := row.Clone()
	tick.Delete("kept_since")
	at, _ := row.Get("tick_at").(time.Time)
	covered, _ := row.Get("covered_until").(time.Time)
	var lag any
	if !at.IsZero() && !covered.IsZero() {
		lag = pynum.Round(pytime.Seconds(at.Sub(covered))*1000, 1)
	}
	return tick.Set("feed_lag_ms", lag)
}

// slowestRun is the run of the live runner closest to its limit.
func (w Watched) slowestRun(runs []*pyjson.Object) *pyjson.Object {
	var worst *pyjson.Object
	var share float64
	for _, row := range runs {
		if row.Get("runner") != liveRunner || row.Get("append_max_ms") == nil {
			continue
		}
		of := number(row.Get("append_max_ms")) / float64(w.ruleLimit(w.Rules.In(pytext.Str(row.Get("rule_id")))))
		if worst == nil || of > share {
			worst, share = row, of
		}
	}
	if worst == nil {
		return nil
	}
	rule := w.Rules.In(pytext.Str(worst.Get("rule_id")))
	return pyjson.Obj("rule_id", worst.Get("rule_id"), "name", rule.Get("name"), "ms", worst.Get("append_max_ms"),
		"limit_ms", w.ruleLimit(rule))
}

// largest is the highest of a figure of the rows, rounded; null without one.
func largest(rows []*pyjson.Object, key string) any {
	var found any
	for _, row := range rows {
		if value := row.Get(key); value != nil && (found == nil || number(value) > number(found)) {
			found = value
		}
	}
	return rounded(found)
}

// Now is the Engine monitor's Now panel: the last minutes, their checks and what the page says beside them.
func (w Watched) Now(state *pyjson.Object, recent Recent, now time.Time) (*pyjson.Object, error) {
	ticks := recent.Ticks
	kept := w.recording(state, recent.KeptSince)
	var live []*pyjson.Object
	for _, row := range recent.Runs {
		if row.Get("mode") == "live" {
			live = append(live, row)
		}
	}
	var unsent int64
	for _, row := range recent.Signals {
		if notSent(row.Get("outcome")) && RefusalReason(row.Get("detail")) != closeWithEntryKey {
			unsent += count(row, "signals")
		}
	}
	checks, err := w.Checks(recent)
	if err != nil {
		return nil, err
	}
	notes, err := w.notes(recent, kept)
	if err != nil {
		return nil, err
	}
	orZero := func(key string) any {
		if value := ticks.Get(key); pyjson.Truthy(value) {
			return value
		}
		return 0
	}
	window := pyjson.Obj("ticks", orZero("ticks"), "tick_p50_ms", rounded(ticks.Get("tick_p50_ms")),
		"tick_max_ms", ticks.Get("tick_max_ms"), "steady_tick_max_ms", ticks.Get("steady_tick_max_ms"),
		"slow_ticks", orZero("slow_ticks"), "feed_lag_max_ms", rounded(ticks.Get("feed_lag_max_ms")),
		"memory_used_max_mb", ticks.Get("memory_used_max_mb"), "memory_limit_mb", ticks.Get("memory_limit_mb"),
		"oom_kills", orZero("oom_kills"), "deferred", orZero("deferred"), "runs", sum(recent.Runs, "runs"),
		"checks", sum(recent.Checks, "checks"), "checks_differed", sum(recent.Checks, "differed"),
		"failed", sum(recent.Runs, "failed"), "ended", sum(recent.Runs, "ended"),
		"live_age_max_ms", largest(live, "age_max_ms"), "live_delay_max_ms", largest(live, "delay_max_ms"),
		"live_signals", sum(recent.Signals, "signals"), "live_not_sent", unsent)
	return pyjson.Obj("checked_at", pytime.ISO(now), "window_minutes", windowMinutes, "recording", kept,
		"limits", w.limits(), "last_tick", lastTick(recent.LastTick), "window", window,
		"slowest_run", w.slowestRun(recent.Runs), "checks", checks, "notes", notes), nil
}

func spread(row *pyjson.Object, name string) *pyjson.Object {
	return pyjson.Obj("p50", rounded(row.Get(name+"_p50_ms")), "p95", rounded(row.Get(name+"_p95_ms")),
		"max", rounded(row.Get(name+"_max_ms")))
}

type raised struct{ raised, sent, notSent, shadow int64 }

func (r raised) object() *pyjson.Object {
	return pyjson.Obj("raised", r.raised, "sent", r.sent, "not_sent", r.notSent, "shadow", r.shadow)
}

func signalCounts(rows []*pyjson.Object) map[string]*raised {
	counts := map[string]*raised{}
	for _, row := range rows {
		id := pytext.Str(row.Get("rule_id"))
		entry := counts[id]
		if entry == nil {
			entry = &raised{}
			counts[id] = entry
		}
		signals, outcome := count(row, "signals"), row.Get("outcome")
		entry.raised += signals
		switch {
		case row.Get("mode") == "shadow":
			entry.shadow += signals
		case outcome == "sent":
			entry.sent += signals
		case (notSent(outcome) || outcome == "sending") && RefusalReason(row.Get("detail")) != closeWithEntryKey:
			entry.notSent += signals
		}
	}
	return counts
}

// checked are the checks of a rule's continued runs over a period, whatever runner and mode it had.
type checked struct {
	checks, differed    int64
	longest, difference any
}

func checksOf(rows []*pyjson.Object) map[string]*checked {
	found := map[string]*checked{}
	for _, row := range rows {
		id := pytext.Str(row.Get("rule_id"))
		entry := found[id]
		if entry == nil {
			entry = &checked{}
			found[id] = entry
		}
		entry.checks += count(row, "checks")
		entry.differed += count(row, "differed")
		if longest := row.Get("check_max_ms"); longest != nil {
			// max(a or 0, b) of Python: the first of two equals.
			before := entry.longest
			if !pyjson.Truthy(before) {
				before = 0
			}
			if number(longest) > number(before) {
				before = longest
			}
			entry.longest = before
		}
		if !pyjson.Truthy(entry.difference) {
			entry.difference = row.Get("last_difference")
		}
	}
	return found
}

func truthyOr(value, fallback any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return fallback
}

func (w Watched) ruleEntry(id string, row *pyjson.Object, deferred int64, signals *raised, of *checked, left *pyjson.Object) *pyjson.Object {
	rule := w.Rules.In(id)
	if of == nil {
		of = &checked{}
	}
	if signals == nil {
		signals = &raised{}
	}
	zero := func(key string) any { return truthyOr(row.Get(key), 0) }
	var leftContinued *pyjson.Object
	if left != nil {
		leftContinued = pyjson.Obj("at", iso(left.Get("at")), "why", left.Get("why"), "cause", left.Get("cause"))
	}
	return pyjson.Obj("rule_id", id, "name", rule.Get("name"), "mode", rule.Get("mode"), "made_by", rule.Get("made_by"),
		"bars", rule.Get("bars"), "limit_ms", w.ruleLimit(rule), "runs", zero("runs"), "loads", zero("loads"),
		// The runs that continued the rule's run, and its checks against a whole run.
		"continued", zero("continued"), "checks", of.checks, "differed", of.differed, "check_ms_max", of.longest,
		"last_difference", of.difference, "failed", zero("failed"), "ended", zero("ended"), "deferred", deferred,
		"asks", zero("asks"), "run_ms", spread(row, "run"), "pinets_ms_avg", rounded(row.Get("pinets_avg_ms")),
		"load_ms_max", row.Get("load_max_ms"), "bars_max", row.Get("bars_max"), "delay_ms", spread(row, "delay"),
		"age_max_ms", rounded(row.Get("age_max_ms")), "last_run_at", iso(row.Get("last_run_at")),
		"last_failure", row.Get("last_failure"), "signals", signals.object(),
		// Each of its new bars a whole run since its run was let go, as it is now; the last time that happened.
		"whole", w.wholeNow(w.States.In(id)), "left_continued", leftContinued)
}

// marks are the moments the charts mark: the daily restart, the live runner started again, the engine started again.
func marks(points []*pyjson.Object) []*pyjson.Object {
	found := []*pyjson.Object{}
	var before any
	for _, point := range points {
		low, high := point.Get("runner_starts_min"), point.Get("runner_starts_max")
		mark := func(kind, label string) {
			found = append(found, pyjson.Obj("t", point.Get("t"), "kind", kind, "label", label))
		}
		switch {
		case pyjson.Truthy(point.Get("restarted")):
			mark("daily_restart", "Daily restart")
		case before != nil && low != nil && number(low) < number(before):
			mark("engine_started", "The engine started again")
		case high != nil && (before != nil && number(high) > number(before) || low != nil && number(high) > number(low)):
			mark("runner_started", "The live runner started again")
		}
		if high != nil {
			before = high
		}
	}
	return found
}

// wholeMarks are the moments a rule's new bars stopped continuing its run, at the start of the bar of time each falls in.
func (w Watched) wholeMarks(rows []*pyjson.Object, bucket int64) []*pyjson.Object {
	var found []*pyjson.Object
	for _, row := range rows {
		at, is := row.Get("at").(time.Time)
		if !is {
			continue
		}
		cause := "its runner"
		if key, is := row.Get("cause").(string); is && wholeFor[key] != "" {
			cause = wholeFor[key]
		}
		// What happened first: a mark near the chart's edge is cut there, and a rule's name can be long.
		found = append(found, pyjson.Obj("t", pynum.FloorDivInt(at.Unix(), bucket)*bucket, "kind", "run_whole",
			"label", "Runs whole from here ("+cause+"): "+w.name(pytext.Str(row.Get("rule_id")))))
	}
	return found
}

// delivery is how long the live signals sent took at each step, and what stopped the others.
func delivery(measures Measures, rule *string) *pyjson.Object {
	steps := map[string]*pyjson.Object{}
	for _, row := range measures.Steps {
		steps[row.Text("step")] = row
	}
	var sent, unsent, sending, shadow, closes, shadowLate int64
	type refused struct {
		key     string
		count   int64
		example any
	}
	var refusedBy []*refused
	for _, row := range measures.Signals {
		signals, outcome := count(row, "signals"), row.Get("outcome")
		switch {
		case row.Get("mode") == "shadow":
			shadow += signals
			shadowLate += count(row, "late")
		case outcome == "sent":
			sent += signals
		case outcome == "sending":
			sending += signals
		case notSent(outcome):
			reason := "failed"
			if outcome == "refused" {
				reason = RefusalReason(row.Get("detail"))
			}
			if reason == closeWithEntryKey {
				closes += signals
				continue
			}
			unsent += signals
			at := slices.IndexFunc(refusedBy, func(entry *refused) bool { return entry.key == reason })
			if at < 0 {
				at = len(refusedBy)
				refusedBy = append(refusedBy, &refused{key: reason, example: row.Get("detail")})
			}
			refusedBy[at].count += signals
		}
	}
	labels := map[string]string{"failed": "The web server did not take it", "other": "Another reason"}
	for _, refusal := range refusals {
		labels[refusal.key] = refusal.label
	}
	slices.SortStableFunc(refusedBy, func(a, b *refused) int { return cmp.Compare(b.count, a.count) })
	listed := []any{}
	for _, entry := range refusedBy {
		listed = append(listed, pyjson.Obj("key", entry.key, "count", entry.count, "example", entry.example,
			"label", cmp.Or(labels[entry.key], entry.key)))
	}

	type answered struct {
		object *pyjson.Object
		count  int64
	}
	var trader []*answered
	seen := map[[2]any]*answered{}
	for _, row := range measures.Trader {
		outcome, reason := row.Get("outcome"), row.Get("reason")
		key := [2]any{outcome, reason}
		entry := seen[key]
		if entry == nil {
			label := any("No outcome yet")
			if outcome != nil {
				label = outcome
				if known, is := traderOutcomes[pytext.Str(outcome)]; is {
					label = known
				}
			}
			entry = &answered{object: pyjson.Obj("key", truthyOr(outcome, "none"), "label", label, "reason", reason, "count", 0)}
			seen[key] = entry
			trader = append(trader, entry)
		}
		entry.count += count(row, "signals")
		entry.object.Set("count", entry.count)
	}
	slices.SortStableFunc(trader, func(a, b *answered) int { return cmp.Compare(b.count, a.count) })
	outcomes := []any{}
	for _, entry := range trader {
		outcomes = append(outcomes, entry.object)
	}

	timed := []any{}
	for _, step := range deliverySteps {
		row := steps[step.key]
		timed = append(timed, pyjson.Obj("step", step.key, "label", step.label, "total", step.key == "close_to_sent" || step.key == "close_to_position",
			"signals", truthyOr(row.Get("signals"), 0), "p50", rounded(row.Get("p50")), "p95", rounded(row.Get("p95")),
			"max", rounded(row.Get("max"))))
	}
	counted := func(key, label string, count int64) *pyjson.Object {
		return pyjson.Obj("key", key, "label", label, "count", count)
	}
	slowest := []any{}
	for _, row := range measures.Slowest {
		uuid, _ := row.Get("signal_uuid").(string)
		slowest = append(slowest, pyjson.Obj("ref", book.AddressOf(uuid, row.Get("ta_signal_id")), "rule_id", row.Get("rule_id"),
			"rule_name", row.Get("rule_name"), "action", row.Get("action"), "bar_closed_at", iso(row.Get("bar_closed_at")),
			"total_ms", rounded(row.Get("total_ms")), "to_position", pyjson.Truthy(row.Get("to_position")),
			"trader_outcome", row.Get("trader_outcome"), "position_id", row.Get("position_id")))
	}
	return pyjson.Obj("rule", pyjson.OrNull(rule), "sent", sent, "steps", timed,
		"engine", []any{
			counted("sent", "Sent", sent),
			counted("not_sent", "Not sent", unsent),
			counted("sending", "Never completed (the engine stopped as it sent)", sending),
			counted(closeWithEntryKey, "Closes on a bar that raised an entry (by design)", closes),
			counted("shadow", "In shadow (journaled, never sent)", shadow),
		},
		"refusals", listed, "shadow_late", shadowLate, "trader", outcomes, "slowest", slowest)
}

// Span is the period a page shows.
type Span struct {
	Hours, Days, Bucket int64
	Start, End          time.Time
	Rule                *string
}

// Page is a period of the engine's runs and ticks, its signals' delivery and results.
func (w Watched) Page(span Span, state *pyjson.Object, measures Measures) *pyjson.Object {
	byRule, deferred, results := map[string]*pyjson.Object{}, map[string]int64{}, map[string]*pyjson.Object{}
	measured := map[string]bool{}
	for _, row := range measures.Rules {
		id := pytext.Str(row.Get("rule_id"))
		byRule[id], measured[id] = row, true
	}
	for _, row := range measures.Deferred {
		deferred[pytext.Str(row.Get("rule_id"))] = count(row, "ticks")
	}
	signals := signalCounts(measures.Signals)
	for id := range signals {
		measured[id] = true
	}
	of := checksOf(measures.Checks)
	// The rules on now and those measured in the period, in the order of their file; then the ones gone from it.
	var ids []string
	for id := range w.Rules.Keys() {
		if w.Rules.In(id).Get("mode") != "off" || measured[id] {
			ids = append(ids, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(measured)) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if span.Rule != nil {
		ids = []string{*span.Rule}
	}
	points := func(rows []*pyjson.Object, keys ...string) []*pyjson.Object {
		made := []*pyjson.Object{}
		for _, row := range rows {
			point := row.Clone()
			for _, key := range keys {
				point.Set(key, rounded(row.Get(key)))
			}
			made = append(made, point)
		}
		return made
	}
	ticks := points(measures.Ticks, "feed_lag_p50_ms", "feed_lag_max_ms", "tick_p50_ms")
	lastLeft := map[string]*pyjson.Object{}
	for _, row := range measures.LeftContinued {
		lastLeft[pytext.Str(row.Get("rule_id"))] = row
	}
	for _, row := range measures.Results {
		results[pytext.Str(row.Get("rule_id"))] = row
	}

	entries := []any{}
	for _, id := range ids {
		entries = append(entries, w.ruleEntry(id, byRule[id], deferred[id], signals[id], of[id], lastLeft[id]))
	}
	shown := []*pyjson.Object{}
	for _, point := range ticks {
		kept := point.Clone()
		for key := range point.Keys() {
			if strings.HasPrefix(key, "runner_starts") {
				kept.Delete(key)
			}
		}
		shown = append(shown, kept)
	}
	all := append(marks(ticks), w.wholeMarks(measures.LeftContinued, span.Bucket)...)
	slices.SortStableFunc(all, func(a, b *pyjson.Object) int { return cmp.Compare(number(a.Get("t")), number(b.Get("t"))) })
	byMoney := []any{}
	listed := map[string]bool{}
	for _, row := range measures.Results {
		id := pytext.Str(row.Get("rule_id"))
		if listed[id] {
			continue
		}
		listed[id] = true
		row := results[id]
		to := func(key string, digits int) any {
			if x, is := pyjson.Number(row.Get(key)); is {
				return pynum.Round(x, digits)
			}
			return nil
		}
		byMoney = append(byMoney, pyjson.Obj("rule_id", id, "positions", truthyOr(row.Get("positions"), 0),
			"open", truthyOr(row.Get("open"), 0), "won", truthyOr(row.Get("won"), 0), "lost", truthyOr(row.Get("lost"), 0),
			"profit_loss", to("profit_loss", 2), "average_percent", to("average_percent", 3)))
	}
	bySignals := measures.SignalsByBucket
	if bySignals == nil {
		bySignals = []*pyjson.Object{}
	}
	offered := Periods(span.Days)
	return pyjson.Obj("hours", span.Hours, "periods", offered, "bucket_seconds", span.Bucket,
		"start", pytime.ISO(span.Start), "end", pytime.ISO(span.End), "rule", pyjson.OrNull(span.Rule),
		"recording", w.recording(state, measures.KeptSince), "limits", w.limits(), "rules", entries,
		"series", pyjson.Obj("ticks", shown,
			"runs", points(measures.RunsByBucket, "run_p50_ms", "run_p95_ms", "delay_p50_ms", "delay_max_ms"),
			"signals", bySignals, "marks", all),
		"delivery", delivery(measures, span.Rule), "results", byMoney)
}
