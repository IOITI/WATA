package livecheck

import (
	"maps"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Check is one part of a strategy compared: it passes, fails, or is only worth a note.
type Check struct{ ID, State, Detail string }

// Strategy says whether a run plays a rule's strategy, and what was compared.
type Strategy struct {
	Same   bool
	Checks []Check
}

// Object is the answer's.
func (s Strategy) Object() *pyjson.Object {
	checks := make([]*pyjson.Object, len(s.Checks))
	for i, c := range s.Checks {
		checks[i] = pyjson.Obj("id", c.ID, "state", c.State, "detail", c.Detail)
	}
	return pyjson.Obj("same", s.Same, "checks", checks)
}

// Apart are the parts that the run was made otherwise, by their ids.
func (s Strategy) Apart() []string {
	apart := []string{}
	for _, c := range s.Checks {
		if c.State == "fail" {
			apart = append(apart, c.ID)
		}
	}
	return apart
}

func (s *Strategy) check(id string, passed bool, detail string) {
	state := "fail"
	if passed {
		state = "pass"
	}
	s.Checks = append(s.Checks, Check{id, state, detail})
}

// canonical is a value with its numbers as floats and its objects' keys in order: how it is written in a detail.
func canonical(value any) any {
	if x, is := pyjson.Number(value); is {
		return x
	}
	switch v := value.(type) {
	case *pyjson.Object:
		sorted := &pyjson.Object{}
		for _, key := range slices.Sorted(v.Keys()) {
			sorted.Set(key, canonical(v.Get(key)))
		}
		return sorted
	case []any:
		list := make([]any, len(v))
		for i, item := range v {
			list[i] = canonical(item)
		}
		return list
	}
	return value
}

// by is what each name of a list (or of a mapping) is given.
func by(items any, key, value string) map[string]any {
	found := map[string]any{}
	switch v := items.(type) {
	case *pyjson.Object:
		for name, item := range v.All() {
			found[name] = canonical(item)
		}
	case []any:
		for _, item := range v {
			one, is := item.(*pyjson.Object)
			if is && pyjson.Truthy(one.Get(key)) {
				found[pytext.Str(one.Get(key))] = canonical(one.Get(value))
			}
		}
	}
	return found
}

// apart are the names on one side only, and those on both that are given otherwise, each in order.
func apart(one, other map[string]any) (first, second, differ []string) {
	for _, name := range slices.Sorted(maps.Keys(one)) {
		if theirs, has := other[name]; !has {
			first = append(first, name)
		} else if !pyjson.Equal(one[name], theirs) {
			differ = append(differ, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(other)) {
		if _, has := one[name]; !has {
			second = append(second, name)
		}
	}
	return first, second, differ
}

// SameStrategy says whether a Pine run (its request and settings) plays the rule's strategy: the same script and
// libraries by their sha256 (not their ids: a copy of a script under another name is the same strategy), asset, side
// and bars, alerts and history; the inputs key by key, one set on one side only named (it is the same only if it is the
// script's default there). engineHistoryDays is what a rule that says nothing of its history has.
func SameStrategy(rule, request, settings *pyjson.Object, engineHistoryDays any) Strategy {
	of := func(o *pyjson.Object, name string) *pyjson.Object {
		found, _ := o.Get(name).(*pyjson.Object)
		return found
	}
	source := of(request, "source")
	ran := of(source, "rule")
	found := Strategy{}
	if kind, _ := source.Get("kind").(string); kind != "pine" {
		found.check("source", false, "The run is not a replay of a Pine script")
		return found
	}
	script, mine := of(ran, "script"), of(rule, "script")
	sha := script.Get("sha256")
	suffix := ": another source"
	if pyjson.Equal(sha, mine.Get("sha256")) {
		suffix = ": the same source"
	}
	found.check("script", pyjson.Truthy(sha) && pyjson.Equal(sha, mine.Get("sha256")),
		"Script "+pytext.Str(script.Get("id"))+" v"+pytext.Str(script.Get("version"))+" against the rule's "+
			pytext.Str(mine.Get("id"))+" v"+pytext.Str(mine.Get("version"))+suffix)

	libraries, ruled := by(ran.Get("libraries"), "name", "sha256"), by(rule.Get("libraries"), "name", "sha256")
	only, onlyRule, differ := apart(libraries, ruled)
	sides := append(only, onlyRule...)
	slices.Sort(sides)
	switch {
	case len(sides) == 0 && len(differ) == 0:
		detail := "No library on either side"
		if len(libraries) > 0 {
			detail = "The same libraries"
		}
		found.check("libraries", true, detail)
	default:
		var said []string
		if len(sides) > 0 {
			said = append(said, "imported on one side only: "+strings.Join(sides, ", "))
		}
		if len(differ) > 0 {
			said = append(said, "another version of "+strings.Join(differ, ", "))
		}
		found.check("libraries", false, "Libraries differ: "+strings.Join(said, "; "))
	}

	chart := true
	for _, part := range []string{"asset", "side", "bars"} {
		chart = chart && pyjson.Equal(canonical(ran.Get(part)), canonical(rule.Get(part)))
	}
	detail := "Another asset, side or bars"
	if chart {
		detail = "The same asset, side and bars"
	}
	found.check("chart", chart, detail)

	only, onlyRule, differ = apart(by(ran.Get("alerts"), "title", "action"), by(rule.Get("alerts"), "title", "action"))
	alike := len(only) == 0 && len(onlyRule) == 0 && len(differ) == 0
	detail = "Alerts mapped otherwise"
	if alike {
		detail = "The same alerts, mapped alike"
	}
	found.check("alerts", alike, detail)

	history := engineHistoryDays
	if rule.Has("history_days") {
		history = rule.Get("history_days")
	}
	ranHistory := settings.Get("history_days")
	same := ranHistory == nil || pyjson.Equal(canonical(ranHistory), canonical(history))
	days := func(value any) string {
		if whole, is := value.(int64); is {
			return counted.Of(whole, "day")
		}
		return pytext.Str(value) + " days"
	}
	detail = days(ranHistory) + " of history before each engine day, against the rule's " + pytext.Str(history)
	if same {
		detail = days(history) + " of history before each engine day, as the rule"
	}
	found.check("history", same, detail)

	inputs, ruleInputs := by(ran.Get("inputs"), "id", "value"), by(rule.Get("inputs"), "id", "value")
	runOnly, ruleOnly, differ := apart(inputs, ruleInputs)
	named := func(names []string, values map[string]any) string {
		said := make([]string, len(names))
		for i, name := range names {
			said[i] = name + " " + pytext.Str(values[name])
		}
		return strings.Join(said, ", ")
	}
	switch {
	case len(differ) > 0:
		said := make([]string, len(differ))
		for i, name := range differ {
			said[i] = name + " " + pytext.Str(inputs[name]) + " against " + pytext.Str(ruleInputs[name])
		}
		found.check("inputs", false, "Inputs differ: "+strings.Join(said, ", "))
	case len(ruleOnly) > 0 || len(runOnly) > 0:
		var said []string
		if len(ruleOnly) > 0 {
			said = append(said, "set on the rule only: "+named(ruleOnly, ruleInputs))
		}
		if len(runOnly) > 0 {
			said = append(said, "set on the backtest only: "+named(runOnly, inputs))
		}
		found.Checks = append(found.Checks, Check{"inputs", "note",
			"Inputs " + strings.Join(said, "; ") + " (the same only where it is the script's default)"})
	default:
		found.check("inputs", true, "The same inputs")
	}
	found.Same = !slices.ContainsFunc(found.Checks, func(c Check) bool { return c.State == "fail" })
	return found
}
