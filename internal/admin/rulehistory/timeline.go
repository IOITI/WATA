package rulehistory

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// What the console writes in the audit trail of a rule, read back for its page: its id in parentheses in the detail, the
// switch said in the action.
const (
	WentLive    = "signal rule live"
	LeftLive    = "signal rule no longer live ("
	ChangedLive = "live signal rule changed"
	Without     = " WITHOUT its readiness ("
	Licence     = ", the licence of its script ("
	Checked     = ") checked by the operator"
	proposed    = "Proposed by the AI agent: "
	Changed     = " changed="
	// A live rule's change writes its line in the history and its audit entry in one request: one change, said once.
	sameChange = 10 // seconds
)

// pin is a script's pin as people read it: its name (the script's now), its version.
func pin(value any, names map[string]string) any {
	of, is := value.(*pyjson.Object)
	if !is {
		return nil
	}
	var name any
	if found, known := names[of.Text("id")]; known {
		name = found
	}
	return pyjson.Obj("id", of.Get("id"), "name", name, "version", of.Get("version"))
}

func libraries(pins []any) []any {
	listed := []any{}
	for _, one := range pins {
		if of, is := one.(*pyjson.Object); is {
			listed = append(listed, pyjson.Obj("name", of.Get("name"), "version", of.Get("version")))
		}
	}
	return listed
}

// runsSaid is what a rule ran, as its history keeps it, with its script's name: its inputs counted.
func runsSaid(fields *pyjson.Object, names map[string]string) *pyjson.Object {
	return pyjson.Obj("script", pin(fields.Get("script"), names), "libraries", libraries(fields.List("libraries")),
		"asset", fields.Get("asset"), "side", fields.Get("side"), "bars", fields.Get("bars"),
		"history_days", fields.Get("history_days"), "inputs", len(fields.List("inputs")))
}

// changesBetween is what a change of what a rule runs changed, a field at a time (its script by id and version, not its
// digest), and its inputs one by one, each named as the rule's dialog names it.
func changesBetween(before, after *pyjson.Object, names map[string]string) []any {
	changes := []any{}
	old, now := before.In("script"), after.In("script")
	if !pyjson.Equal(old.Get("id"), now.Get("id")) || !pyjson.Equal(old.Get("version"), now.Get("version")) {
		said := func(of *pyjson.Object) any {
			if of == nil || of.Len() == 0 {
				return nil
			}
			return pin(of, names)
		}
		changes = append(changes, pyjson.Obj("what", "script", "before", said(old), "after", said(now)))
	}
	was, is := libraries(before.List("libraries")), libraries(after.List("libraries"))
	if !pyjson.Equal(was, is) {
		changes = append(changes, pyjson.Obj("what", "libraries", "before", was, "after", is))
	}
	for _, field := range []string{"asset", "side", "bars", "history_days"} {
		if !pyjson.Equal(before.Get(field), after.Get(field)) {
			changes = append(changes, pyjson.Obj("what", field, "before", before.Get(field), "after", after.Get(field)))
		}
	}
	byID := func(of *pyjson.Object) (map[string]*pyjson.Object, []any) {
		found, ids := map[string]*pyjson.Object{}, []any{}
		for _, one := range of.List("inputs") {
			if input, is := one.(*pyjson.Object); is {
				key := pytext.Str(input.Get("id"))
				found[key] = input
				ids = append(ids, input.Get("id"))
			}
		}
		return found, ids
	}
	oldInputs, ids := byID(before)
	newInputs, more := byID(after)
	ids = append(ids, more...)
	slices.SortFunc(ids, func(a, b any) int {
		x, y := pytext.Str(a), pytext.Str(b)
		return cmp.Or(cmp.Compare(pytext.Len(x), pytext.Len(y)), cmp.Compare(x, y))
	})
	ids = slices.CompactFunc(ids, func(a, b any) bool { return pytext.Str(a) == pytext.Str(b) })
	for _, id := range ids {
		was, now := oldInputs[pytext.Str(id)], newInputs[pytext.Str(id)]
		if pyjson.Equal(was.Get("value"), now.Get("value")) && (was == nil) == (now == nil) {
			continue
		}
		named := cmp.Or(now, was)
		name := named.Get("title")
		if !pyjson.Truthy(name) {
			name = named.Get("var")
		}
		if !pyjson.Truthy(name) {
			name = id
		}
		changes = append(changes, pyjson.Obj("what", "input", "id", id, "name", name,
			"before", was.Get("value"), "after", now.Get("value")))
	}
	return changes
}

// literal reads a text as Python writes one (its repr); false for what is none.
func literal(said string) (string, bool) {
	var text strings.Builder
	rest, parts := said, 0
	for rest = strings.TrimSpace(rest); rest != ""; rest = strings.TrimLeft(rest, " \t") {
		if rest[0] == 'u' || rest[0] == 'U' {
			rest = rest[1:]
		}
		if rest == "" || rest[0] != '\'' && rest[0] != '"' {
			return "", false
		}
		quote := rest[0]
		rest = rest[1:]
		for {
			if rest == "" {
				return "", false
			}
			if rest[0] == quote {
				rest = rest[1:]
				break
			}
			if rest[0] == '\n' || rest[0] == '\r' {
				return "", false
			}
			if rest[0] != '\\' {
				_, size := utf8.DecodeRuneInString(rest)
				text.WriteString(rest[:size])
				rest = rest[size:]
				continue
			}
			if len(rest) < 2 {
				return "", false
			}
			escape := rest[1]
			rest = rest[2:]
			digits := 0
			switch escape {
			case '\\', '\'', '"':
				text.WriteByte(escape)
			case 'n':
				text.WriteByte('\n')
			case 'r':
				text.WriteByte('\r')
			case 't':
				text.WriteByte('\t')
			case 'x':
				digits = 2
			case 'u':
				digits = 4
			case 'U':
				digits = 8
			default:
				text.WriteByte('\\')
				text.WriteByte(escape)
			}
			if digits > 0 {
				if len(rest) < digits {
					return "", false
				}
				code, err := strconv.ParseUint(rest[:digits], 16, 32)
				if err != nil || code > 0x10FFFF {
					return "", false
				}
				text.WriteRune(rune(code))
				rest = rest[digits:]
			}
		}
		parts++
	}
	return text.String(), parts > 0
}

// proposal is the title of the AI agent's proposal an audit entry applied, nil without one.
func proposal(detail string) any {
	_, said, found := strings.Cut(detail, proposed)
	if !found {
		return nil
	}
	said = pytext.Strip(said)
	if title, is := literal(said); is {
		return title
	}
	return said
}

// wentLive is what a switch into live said of itself: what its readiness still missed, the licence the operator checked.
func wentLive(action string) (unmet []any, licence any) {
	if before, said, found := strings.Cut(action, Licence); found {
		action, licence = before, strings.TrimSuffix(said, Checked)
	}
	unmet = []any{}
	if _, said, found := strings.Cut(action, Without); found {
		for _, part := range strings.Split(strings.TrimSuffix(said, ")"), "; ") {
			if part = pytext.Strip(part); part != "" {
				unmet = append(unmet, part)
			}
		}
	}
	return unmet, licence
}

// event is one of a rule's history, with its place in its own source, oldest first: what breaks a tie of moments.
type event struct {
	place int
	said  *pyjson.Object
}

func (e event) instant() float64 {
	at, _ := Instant(e.said.Get("at"))
	return at
}

// Timeline is one rule's history for its page, newest first: its making, the changes of what it runs, its switches into
// and out of live, and the changes of the live rule that changed nothing it runs. audit is the trail's entries, the newest
// first; names are the scripts' by id. Nobody's address is read.
func Timeline(lines, audit []*pyjson.Object, rule *pyjson.Object, names map[string]string) []any {
	id := rule.Text("id")
	var events []event
	made := false
	for place, line := range lines {
		if line.Get("rule_id") != id || pyjson.Truthy(line.Get("deleted")) {
			continue
		}
		if line.Get("before") == nil {
			made = true
			events = append(events, event{place, pyjson.Obj("at", line.Get("at"), "kind", "made", "by", rule.Get("made_by"),
				"runs", runsSaid(line.In("after"), names))})
		} else {
			events = append(events, event{place, pyjson.Obj("at", line.Get("at"), "kind", "changed",
				"changes", changesBetween(line.In("before"), line.In("after"), names), "live", false, "also", []any{})})
		}
	}
	if !made && pyjson.Truthy(rule.Get("created_at")) {
		events = append(events, event{-1, pyjson.Obj("at", rule.Get("created_at"), "kind", "made", "by", rule.Get("made_by"), "runs", nil)})
	}

	marker := "(" + id + ")"
	text := func(of *pyjson.Object, key string) string {
		if value := of.Get(key); pyjson.Truthy(value) {
			return pytext.Str(value)
		}
		return ""
	}
	for place, entry := range slices.Backward(audit) {
		place = len(audit) - 1 - place
		detail, action := text(entry, "detail"), text(entry, "action")
		if !strings.Contains(detail, marker) {
			continue
		}
		at, title := entry.Get("at"), proposal(detail)
		switch {
		case strings.HasPrefix(action, WentLive):
			unmet, licence := wentLive(action)
			events = append(events, event{place, pyjson.Obj("at", at, "kind", "live", "unmet", unmet, "licence", licence, "proposed", title)})
		case strings.HasPrefix(action, LeftLive):
			events = append(events, event{place, pyjson.Obj("at", at, "kind", "left_live",
				"to", strings.TrimSuffix(strings.TrimPrefix(action, LeftLive), ")"), "proposed", title)})
		case action == ChangedLive:
			fields := []any{}
			if at := strings.LastIndex(detail, Changed); at >= 0 {
				for _, name := range strings.Split(detail[at+len(Changed):], ",") {
					if name != "" {
						fields = append(fields, name)
					}
				}
			}
			run, also := map[string]bool{}, []any{}
			for _, name := range fields {
				if slices.Contains(runFields, name.(string)) {
					run[name.(string)] = true
				} else {
					also = append(also, name)
				}
			}
			if same := sameAs(events, at, run); same != nil {
				same.Set("at", at).Set("live", true).Set("also", also)
			} else {
				events = append(events, event{place, pyjson.Obj("at", at, "kind", "changed_live", "fields", fields)})
			}
		}
	}
	slices.SortStableFunc(events, func(a, b event) int {
		return cmp.Or(cmp.Compare(b.instant(), a.instant()), cmp.Compare(b.place, a.place))
	})
	shown := []any{}
	for _, one := range events {
		// A line whose change shows nothing (its script's digest alone) is left out.
		if one.said.Get("kind") != "changed" || len(one.said.List("changes")) > 0 {
			shown = append(shown, one.said)
		}
	}
	return shown
}

// sameAs is the line of a live rule's change that its audit entry says again: a change of the same fields it runs within
// ten seconds, the latest of them (two changes of one second differ by them).
func sameAs(events []event, at any, fields map[string]bool) *pyjson.Object {
	moment, is := Instant(at)
	if !is || len(fields) == 0 {
		return nil
	}
	var found *pyjson.Object
	latest := math.MinInt
	for _, one := range events {
		if one.said.Get("kind") != "changed" || pyjson.Truthy(one.said.Get("live")) || math.Abs(one.instant()-moment) > sameChange {
			continue
		}
		changed := map[string]bool{}
		for _, change := range one.said.Objects("changes") {
			what := change.Text("what")
			if what == "input" {
				what = "inputs"
			}
			changed[what] = true
		}
		same := len(changed) == len(fields)
		for name := range changed {
			same = same && fields[name]
		}
		if same && one.place > latest {
			found, latest = one.said, one.place
		}
	}
	return found
}
