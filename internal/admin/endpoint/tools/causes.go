package tools

import (
	"context"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the part causes of the day map lists at most: the sessions' notes hold in what a tool may answer with the rest.
const (
	causesChars    = 22_000
	causesListed   = 20
	strategiesSaid = 40
)

// newest are the last of a list, and how many were left out before them.
func newest(found []*pyjson.Object, most int) ([]*pyjson.Object, any) {
	if len(found) <= most {
		return found, nil
	}
	return found[len(found)-most:], len(found) - most
}

func firstOf(found []any, most int) []any { return found[:min(most, len(found))] }

// causesHead is what both answers of the part begin with, in the page's own figures.
func causesHead(found *pyjson.Object) *pyjson.Object {
	coverage := found.In("coverage").Clone()
	coverage.Set("losing_without", firstOf(coverage.List("losing_without"), causesListed))
	unnamed := found.In("unnamed")
	return pyjson.Obj("about", found.In("strategy").Get("strategy"), "name", found.In("strategy").Get("name"),
		"mode", found.In("strategy").Get("mode"), "linked", found.In("linked").Get("strategy"), "asset", found.Get("asset"),
		"period", present(found.In("period")), "first", found.Get("first"), "last", found.Get("last"), "coverage", coverage,
		"lockbox_sessions", found.Get("lockbox"), "noted_without_result", firstOf(found.List("noted_without_result"), causesListed),
		"notes_naming_no_strategy", unnamed.Get("notes"), "real_trades_unread", found.Get("unread"))
}

// causeRow is a cause without what is not there: one never noted keeps what measures it.
func causeRow(row *pyjson.Object) *pyjson.Object {
	said := present(row)
	if measured := row.In("measured"); measured != nil {
		said.Set("measured", present(measured))
	}
	return said
}

func mapCauses(found *pyjson.Object) *pyjson.Object {
	rows := []any{}
	for _, row := range found.Objects("rows") {
		if pyjson.Truthy(row.Get("sessions")) || pyjson.Truthy(row.In("measured").Get("with")) {
			rows = append(rows, causeRow(row))
		}
	}
	others := []any{}
	for _, one := range found.Objects("strategies") {
		others = append(others, []any{one.Get("strategy"), one.Get("name")})
	}
	return present(causesHead(found).Set("rows", rows).Set("strategies", firstOf(others, strategiesSaid)).
		Set("note", "sessions, losing and measured are counts, never without what they are out of (noted, losing_noted, of): a "+
			"cause is a judgement written once the result was known. A session with several causes is in the row of each: never "+
			"add two rows. since is before and after the last change; too_early is under 5 sessions noted since; older are "+
			"sessions since that a run of an earlier version of the script traded, on neither side."))
}

func mapCause(found *pyjson.Object) *pyjson.Object {
	room, sessions := causesChars, []any{}
	listed := found.Objects("sessions")
	for _, session := range listed {
		notes := []any{}
		for _, note := range session.Objects("notes") {
			notes = append(notes, noteLine(note))
		}
		said := present(session.Clone().Set("notes", notes))
		room -= utf8.RuneCount(pyjson.MustMarshal(said, pyjson.Style{Compact: true, Unicode: true})) + 1
		if len(sessions) > 0 && room < 0 {
			break
		}
		sessions = append(sessions, said)
	}
	var left any
	if len(sessions) < len(listed) {
		left = len(listed) - len(sessions)
	}
	changes, earlier := newest(found.Objects("changes"), causesListed)
	kinds := &pyjson.Object{}
	for by, counts := range found.In("kinds").All() {
		of := &pyjson.Object{}
		for name, counted := range counts.(*pyjson.Object).All() {
			if pyjson.Truthy(counted.(*pyjson.Object).Get("of")) {
				of.Set(name, counted)
			}
		}
		kinds.Set(by, of)
	}
	return present(causesHead(found).Set("cause", found.Get("cause")).Set("row", causeRow(found.In("row"))).
		Set("sessions", sessions).Set("sessions_left_out", left).Set("changes", changes).Set("changes_before", earlier).
		Set("kinds", kinds).Set("tests_that_fit", found.Get("tests")).Set("base", found.Get("base")).Set("experiments", found.Get("experiments")).
		Set("note", "sessions, the newest first: those noted with the cause, and those that only meet what measures it (noted "+
			"absent). An experiment on it names its cause and about, and the noted days in motivated_by."))
}

// causes is what recurs for a strategy, or one cause of it.
func (r *Research) causes(ctx context.Context, q marketdays.CausesAsked, cause string) (any, error) {
	if cause == "" {
		found, err := r.MarketDays.Causes(ctx, q)
		if err != nil {
			return nil, err
		}
		return compacted(mapCauses(found)), nil
	}
	found, err := r.MarketDays.Cause(ctx, q, cause)
	if err != nil {
		return nil, err
	}
	return compacted(mapCause(found)), nil
}
