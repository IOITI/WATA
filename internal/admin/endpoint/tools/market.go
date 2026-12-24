package tools

// The Market days page for Claude: what kind of day each session of the index was, how each backtest configuration did on
// it, and what could be known of a session before it was over. Read only: the page's thresholds and windows are the
// operator's.
//
// Every mean comes with how many sessions it rests on, and "too few" under the fewest a cell is judged from; the lock
// box's sessions have their type and never a result (the service leaves them out).

import (
	"context"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// The sessions one call lists at most, the newest: a longer period is asked in pieces.
const mostSessions = 120

var (
	marketParts    = []string{"sessions", "session", "table", "today"}
	marketViews    = []string{"shape", "size", "gap", "before", "early_size", "early_shape", "release", "release_kind"}
	releaseFilters = []string{"all", "with", "without"}
	// When what a view of the table reads is known: only what is known in time could ever be acted on.
	viewKnown = map[string]string{
		"shape":        "once the session is over",
		"size":         "once the session is over",
		"gap":          "at the open",
		"before":       "before the open",
		"release":      "before the open (releases are scheduled ahead)",
		"release_kind": "before the open (releases are scheduled ahead)",
		"early_size":   "60 minutes into the window; a cell counts only the trades bought after them",
		"early_shape":  "60 minutes into the window; a cell counts only the trades bought after them",
	}
	// A window's figures a session is read by; the rest is the page's (its minute bars are data_bars' and chart_view's).
	windowFigures = []string{"start", "end", "minutes", "coverage", "longest_hole", "open", "high", "low", "close",
		"change_percent", "range_percent", "volatility_percent", "efficiency_walk", "close_location", "body_share", "gap_percent",
		"gap_touched_minute", "high_minute", "low_minute", "average_crosses", "above_average_share", "major_turns"}
)

func rowResults(value any) *pyjson.Object {
	said := &pyjson.Object{}
	for name, one := range objectOf(value).All() {
		result := objectOf(one)
		said.Set(name, []any{result.Get("percent"), result.Get("trades"), result.Get("wins")})
	}
	return said
}

// pickedRows are the rows of the page in the order they are listed: a live rule's own first, then the configurations picked.
func pickedRows(found *pyjson.Object) []any {
	var rows []*pyjson.Object
	if pyjson.Truthy(found.Get("real")) {
		rows = objectsOf(found.Get("rules"))
	}
	chosen := sequence(found.Get("picked"))
	for _, row := range objectsOf(found.Get("configurations")) {
		if slices.ContainsFunc(chosen, func(id any) bool { return pyjson.Equal(id, row.Get("id")) }) {
			rows = append(slices.Clip(rows), row)
		}
	}
	listed := []any{}
	for _, row := range rows {
		listed = append(listed, present(picked(row, []string{"id", "name", "kind", "rule", "run", "from", "to", "stale", "avoids_releases"})))
	}
	return listed
}

func sessionLine(session *pyjson.Object) *pyjson.Object {
	var us, status any
	if session.Get("us") != "open" {
		us = session.Get("us")
	}
	if session.Get("status") != "typed" {
		status = session.Get("status")
	}
	release := session.Get("release")
	if !pyjson.Truthy(release) {
		// "unknown": a kind asked was not kept in the calendar on that day; never "without".
		release = "unknown"
	}
	said := pyjson.Obj("day", session.Get("day"), "weekday", session.Get("weekday"), "us", us, "status", status)
	extend(said, picked(session, []string{"shape", "direction", "size", "gap", "before", "range_percent", "relative_range",
		"change_percent", "releases"}))
	return present(said.Set("release", release).Set("release_places", session.Get("release_places")).Set("look", session.Get("look")).
		Set("lockbox", session.Get("lockbox")).Set("results", rowResults(session.Get("results"))))
}

func marketSessions(found *pyjson.Object) *pyjson.Object {
	sessions := objectsOf(found.Get("sessions"))
	listed := sessions[max(0, len(sessions)-mostSessions):]
	windows, lines := []any{}, []any{}
	for _, window := range objectsOf(found.Get("windows")) {
		windows = append(windows, picked(window, []string{"name", "label", "start", "end", "timezone"}))
	}
	for _, session := range listed {
		lines = append(lines, sessionLine(session))
	}
	return pyjson.Obj("asset", found.Get("asset"), "window", found.Get("window"), "market_timezone", found.Get("market_timezone"),
		"windows", windows, "kept", pyjson.Obj("first", found.Get("first"), "last", found.Get("last")),
		"sessions", lines, "left_out", len(sessions)-len(listed), "rows", pickedRows(found),
		"types", found.Get("frequencies"), "releases", pyjson.Obj("kept", found.Get("releases"), "kinds", found.Get("release_kinds")),
		"lockbox", found.Get("lockbox"),
		"note", "A result is [percent, trades, wins]: the trades bought in the window, compounded, in points of the "+
			"turbo; a tested session without a trade is 0, an untested one has no result. A session without a "+
			"status is typed; one with us closed or early_close says so.")
}

func tableCell(cell *pyjson.Object) *pyjson.Object {
	if !pyjson.Truthy(cell.Get("n")) {
		return pyjson.Obj("n", int64(0))
	}
	said := picked(cell, []string{"n", "mean", "median", "up", "down"})
	// Under the fewest sessions a cell is judged from: given, never tested.
	return present(said.Set("too_few", cell.Get("few")).Set("p", cell.Get("p")).Set("q", cell.Get("q")).Set("apart", cell.Get("marked")))
}

func marketTable(found *pyjson.Object) *pyjson.Object {
	matrix := objectOf(found.Get("matrix"))
	by, _ := found.Get("by").(string)
	var known any
	if said, there := viewKnown[by]; there {
		known = said
	}
	rows := []any{}
	for _, row := range objectsOf(matrix.Get("rows")) {
		cells := &pyjson.Object{}
		for _, cell := range objectsOf(row.Get("cells")) {
			cells.Set(cell.Text("column"), tableCell(cell))
		}
		rows = append(rows, pyjson.Obj("id", row.Get("configuration"), "name", row.Get("name"),
			"all", pyjson.Obj("n", row.Get("n"), "mean", row.Get("mean")), "cells", cells))
	}
	answer := pyjson.Obj("asset", found.Get("asset"), "window", found.Get("window"), "by", found.Get("by"),
		"views", found.Get("views"), "known", known, "period", pyjson.Obj("from", found.Get("from"), "to", found.Get("to")),
		"typed_sessions", objectOf(found.Get("frequencies")).Get("typed"), "columns", matrix.Get("columns"), "rows", rows,
		"fewest_sessions", matrix.Get("minimum"), "tested", matrix.Get("tested"), "apart", matrix.Get("marked"),
		"permutations", matrix.Get("permutations"), "false_discovery_rate", matrix.Get("q"),
		"releases", pyjson.Obj("kept", found.Get("releases"), "kinds", found.Get("release_kinds")),
		"outside_every_window", present(objectOf(found.Get("outside"))), "lockbox", found.Get("lockbox"),
		"note", "A cell's mean is over its sessions' results (points of the turbo, compounded over the session's "+
			"trades); n is how many sessions it holds. too_few cells are neither tested nor to be compared. A "+
			"cell that is apart differs from the row's other sessions once every tested cell is taken together: "+
			"a lead to check on later sessions.")
	if by == "release" || by == "release_kind" {
		// Typed sessions in no column: one of the kinds was not kept in the calendar yet on their day.
		unknown := 0
		for _, session := range objectsOf(found.Get("sessions")) {
			if session.Get("status") == "typed" && session.Get("us") != "closed" && session.Get("release") == nil {
				unknown++
			}
		}
		chosen := sequence(found.Get("picked"))
		avoiding := []any{}
		for _, row := range objectsOf(found.Get("configurations")) {
			if pyjson.Truthy(row.Get("avoids_releases")) &&
				slices.ContainsFunc(chosen, func(id any) bool { return pyjson.Equal(id, row.Get("id")) }) {
				avoiding = append(avoiding, row.Get("id"))
			}
		}
		answer.Set("release_not_known", unknown).Set("avoid_releases", avoiding)
	}
	return answer
}

// why is the rule that named the shape with the figures it compared; for a mixed session, every rule with what failed.
func why(kind *pyjson.Object) any {
	if kind == nil || kind.Len() == 0 {
		return nil
	}
	rules, decided := []any{}, []any{}
	for _, rule := range objectsOf(kind.Get("rules")) {
		held, checks := true, []any{}
		for _, check := range objectsOf(rule.Get("checks")) {
			met := pyjson.Truthy(check.Get("met"))
			held = held && met
			checks = append(checks, []any{check.Get("name"), check.Get("value"), check.Get("bound"), check.Get("limit"), met})
		}
		said := pyjson.Obj("shape", rule.Get("shape"), "direction", rule.Get("direction"), "held", held, "checks", checks)
		rules = append(rules, said)
		if held {
			decided = append(decided, said)
		}
	}
	if len(decided) > 0 {
		return decided[:1]
	}
	return rules
}

func marketTwin(twin *pyjson.Object) *pyjson.Object {
	said := picked(twin, []string{"day", "closeness", "standing", "distance", "shares", "differs", "shape", "direction", "size"})
	return present(said.Set("other_index", twin.Get("asset")).Set("lockbox", twin.Get("lockbox")).
		Set("results", rowResults(twin.Get("results"))))
}

func marketTwins(found *pyjson.Object) *pyjson.Object {
	twins := []any{}
	for _, twin := range objectsOf(found.Get("twins")) {
		twins = append(twins, marketTwin(twin))
	}
	// A mean only for a row that tested every twin listed: a handful of sessions is an illustration.
	means := &pyjson.Object{}
	for name, value := range objectOf(found.Get("means")).All() {
		if mean := objectOf(value); pyjson.Truthy(mean.Get("n")) {
			means.Set(name, mean)
		}
	}
	answer := pyjson.Obj("minutes", found.Get("minutes"), "known", found.Get("known"), "enough_sessions", found.Get("enough"),
		"compared", found.Get("compared"), "twins", twins, "means", means)
	if len(twins) == 0 && pyjson.Truthy(found.Get("nearest")) {
		// No close twin: how far the nearest one stands, which is no closer than most pairs of sessions are.
		answer.Set("nearest_not_close", marketTwin(found.In("nearest")))
	}
	return present(answer)
}

func shapeAndSize(kind *pyjson.Object) any {
	if kind == nil || kind.Len() == 0 {
		return nil
	}
	return picked(kind, []string{"shape", "direction", "size"})
}

func marketDay(detail, alike *pyjson.Object, window string) (*pyjson.Object, error) {
	chosen, err := windowNamed(detail, window)
	if err != nil {
		return nil, err
	}
	features, around, kind := objectOf(chosen.Get("features")), objectOf(chosen.Get("context")), chosen.In("type")
	releases := []any{}
	for _, release := range objectsOf(detail.Get("releases")) {
		releases = append(releases, picked(release, []string{"event", "time_new_york", "at"}))
	}
	windows := &pyjson.Object{}
	for _, each := range objectsOf(detail.Get("windows")) {
		said := picked(each, []string{"label", "status", "start", "end"})
		windows.Set(each.Text("name"), present(said.Set("type", shapeAndSize(each.In("type")))))
	}
	results, untested := []any{}, []any{}
	for _, entry := range objectsOf(objectOf(detail.Get("ranking")).Get(chosen.Text("name"))) {
		results = append(results, present(extend(
			pyjson.Obj("id", entry.Get("configuration"), "name", entry.Get("name"), "kind", entry.Get("kind")),
			picked(entry, []string{"run", "run_day", "percent", "trades", "wins", "drawdown", "lowest", "losing_streak",
				"without_best", "one_trade", "to_cap", "rank", "tied", "best", "worst", "partial", "stale"}))))
	}
	for _, entry := range objectsOf(detail.Get("untested")) {
		reason := entry.Get("status")
		if !pyjson.Truthy(reason) {
			reason = "outside its days"
		}
		untested = append(untested, pyjson.Obj("id", entry.Get("configuration"), "why", reason))
	}
	answer := pyjson.Obj("day", detail.Get("day"), "weekday", detail.Get("weekday"), "asset", detail.Get("asset"),
		"us", detail.Get("us"), "us_name", detail.Get("us_name"), "market_timezone", detail.Get("market_timezone"),
		"window", chosen.Get("name"), "windows", windows, "type", shapeAndSize(kind), "status", chosen.Get("status"),
		"why", why(kind), "figures", present(picked(features, windowFigures)), "first_hour", features.Get("first_hour"),
		"against_the_sessions_before", present(picked(around, []string{"median_range_percent", "relative_range",
			"relative_activity", "reversals", "reversal_size_percent", "sessions_before", "borrowed"})),
		// What was known before the first trade of the session: all a type can ever be set against in time.
		"known_at_open", present(pyjson.Obj("gap", around.Get("gap"), "gap_percent", features.Get("gap_percent"),
			"session_before", chosen.Get("before"), "weekday", detail.Get("weekday"), "releases_scheduled", releases)),
		"lockbox", detail.Get("lockbox"), "results", results, "untested", untested,
		"earlier", detail.Get("earlier"), "later", detail.Get("later"))
	if alike != nil {
		early, like := []any{}, &pyjson.Object{}
		for _, one := range objectsOf(alike.Get("early")) {
			early = append(early, pyjson.Obj("minutes", one.Get("minutes"), "look", one.Get("look"), "ended", one.Get("final"),
				"sessions_counted", one.Get("sessions"), "of_another_index", one.Get("borrowed"),
				// How the other sessions that looked the same ended, as counts; then what such a look has been worth.
				"endings", one.Get("endings"), "worth", one.Get("skill")))
		}
		for way, found := range objectOf(alike.Get("twins")).All() {
			like.Set(way, marketTwins(objectOf(found)))
		}
		answer.Set("after_its_first_minutes", early).Set("sessions_like_it", like).Set("counted_on", alike.Get("reference"))
	}
	answer.Set("note", "worth: walking forward, how often naming the most common ending of the earlier sessions that looked the same "+
		"was right (right of guesses) against always naming the usual ending (usual_right); verdict better, no_better, "+
		"worse or too_few. A look's direction is counted on what the session did from those minutes to its close "+
		"(ended.rest), never on its whole move, which the first minutes are part of. A twin's results by start "+
		"count only the trades bought after its minutes. One session ranks nothing, and five twins are an illustration.")
	return present(answer), nil
}

func (r *Research) marketTools() []endpoint.Tool {
	return []endpoint.Tool{{Name: "market_days", Run: r.marketDays}}
}

func (r *Research) marketDays(ctx context.Context, a *pyjson.Object) (any, error) {
	reads := r.MarketDays
	if reads == nil {
		return nil, marketUnavailable()
	}
	part := a.Text("part")
	if !slices.Contains(marketParts, part) {
		return nil, refuse.NotPossiblef("part is one of %s", strings.Join(marketParts, ", "))
	}
	asset, window := a.Text("asset"), a.Text("window")
	real, _ := a.Get("real").(bool)
	texts := func(key string) []string {
		var found []string
		for _, one := range listOf(a.Get(key)) {
			if text, is := one.(string); is {
				found = append(found, text)
			}
		}
		return found
	}
	configurations := texts("configurations")
	switch part {
	case "today":
		now, err := reads.Today(ctx, asset)
		if err != nil {
			return nil, err
		}
		return compacted(now), nil
	case "session":
		of := day(a, "day")
		if of == nil {
			return nil, refuse.NotPossiblef("part session needs the day: day=YYYY-MM-DD")
		}
		detail, err := reads.Day(ctx, marketdays.DayAsked{Day: *of, Asset: asset, Configurations: configurations, WithoutRules: !real})
		if ofNoSession(err, *of) {
			return nil, noSession(*of)
		} else if err != nil {
			return nil, err
		}
		alike, err := reads.Alike(ctx, marketdays.AlikeAsked{Day: *of, Asset: asset, Window: window, Configurations: configurations,
			WithoutRules: !real})
		if ofNoSession(err, *of) {
			// A session of the other index alone: its figures and type, without the longer history's reads.
			alike = nil
		} else if err != nil {
			return nil, err
		}
		if window == "" && alike != nil {
			window = alike.Text("window")
		}
		answer, err := marketDay(detail, alike, window)
		if err != nil {
			return nil, err
		}
		return compacted(answer), nil
	}
	by, releases := a.Text("by"), a.Text("releases")
	if !slices.Contains(marketViews, by) {
		return nil, refuse.NotPossiblef("by is one of %s", strings.Join(marketViews, ", "))
	}
	if !slices.Contains(releaseFilters, releases) {
		return nil, refuse.NotPossiblef("releases is one of %s", strings.Join(releaseFilters, ", "))
	}
	found, err := reads.Overview(ctx, marketdays.Asked{First: day(a, "start_day"), Last: day(a, "end_day"), Asset: asset,
		Window: window, By: by, Releases: releases, Configurations: configurations, ReleaseKinds: texts("kinds"), WithoutRules: !real})
	if err != nil {
		return nil, err
	}
	if part == "table" {
		return compacted(marketTable(found)), nil
	}
	return compacted(marketSessions(found)), nil
}
