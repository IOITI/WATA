package schema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/schema/pattern"
)

// The words of a schema, as the latest draft has them. Each says what is wrong in jsonschema's own words.

func wrong(message string) *Error { return &Error{Message: message} }

// extras is a list of what should not be there, and the verb that goes with it.
func extras(list []any) string {
	verb := "were"
	if len(list) == 1 {
		verb = "was"
	}
	return quoted(list) + " " + verb
}

func quoted(list []any) string {
	texts := make([]string, len(list))
	for i, one := range list {
		texts[i] = pytext.ReprOf(one)
	}
	return strings.Join(texts, ", ")
}

func follow(v validator, ref, value any, found report) error {
	part, from, err := v.from.lookup(ref)
	if err != nil {
		return wrapped(err)
	}
	return v.checkFrom(from, value, part, step{}, found)
}

func typeOf(v validator, names, value any, found report) error {
	types, err := listed(names)
	if err != nil {
		return err
	}
	for _, name := range types {
		if is, err := v.is(value, name); is || err != nil {
			return err
		}
	}
	return found(wrong(pytext.ReprOf(value) + " is not of type " + quoted(types)))
}

func enum(_ validator, values, value any, found report) error {
	of, err := each(values)
	if err != nil || slices.ContainsFunc(of, func(one any) bool { return equal(one, value) }) {
		return err
	}
	return found(wrong(pytext.ReprOf(value) + " is not one of " + pytext.ReprOf(values)))
}

func constant(_ validator, one, value any, found report) error {
	if equal(value, one) {
		return nil
	}
	return found(wrong(pytext.ReprOf(one) + " was expected"))
}

// bounded holds a number to a limit: breaks is whether one that stands so to it goes beyond.
func bounded(value, limit any, breaks func(c int) bool, says string, found report) error {
	if !number(value) {
		return nil
	}
	c, ordered, err := compare(value, limit)
	if err != nil || !ordered || !breaks(c) {
		return err
	}
	return found(wrong(pytext.ReprOf(value) + says + pytext.ReprOf(limit)))
}

func below(c int) bool   { return c < 0 }
func above(c int) bool   { return c > 0 }
func atMost(c int) bool  { return c <= 0 }
func atLeast(c int) bool { return c >= 0 }

const (
	isBelow   = " is less than the minimum of "
	isAbove   = " is greater than the maximum of "
	isAtMost  = " is less than or equal to the minimum of "
	isAtLeast = " is greater than or equal to the maximum of "
)

func minimum(_ validator, limit, value any, found report) error {
	return bounded(value, limit, below, isBelow, found)
}

func maximum(_ validator, limit, value any, found report) error {
	return bounded(value, limit, above, isAbove, found)
}

func exclusiveMinimum(_ validator, limit, value any, found report) error {
	return bounded(value, limit, atMost, isAtMost, found)
}

func exclusiveMaximum(_ validator, limit, value any, found report) error {
	return bounded(value, limit, atLeast, isAtLeast, found)
}

func multipleOf(_ validator, by, value any, found report) error {
	if !number(value) {
		return nil
	}
	if so, err := divides(value, by); so || err != nil {
		return err
	}
	return found(wrong(pytext.ReprOf(value) + " is not a multiple of " + pytext.Str(by)))
}

// atLeastOf and atMostOf hold how much there is of a value to a limit. A limit of one, or of nothing, has words of its
// own.
func atLeastOf(value any, size int, limit any, otherwise string, found report) error {
	c, ordered, err := compare(int64(size), limit)
	if err != nil || !ordered || c >= 0 {
		return err
	}
	if same(limit, int64(1)) {
		otherwise = "should be non-empty"
	}
	return found(wrong(pytext.ReprOf(value) + " " + otherwise))
}

func atMostOf(value any, size int, limit any, otherwise string, found report) error {
	c, ordered, err := compare(int64(size), limit)
	if err != nil || !ordered || c <= 0 {
		return err
	}
	if same(limit, int64(0)) {
		otherwise = "is expected to be empty"
	}
	return found(wrong(pytext.ReprOf(value) + " " + otherwise))
}

func minLength(_ validator, limit, value any, found report) error {
	if text, is := value.(string); is {
		return atLeastOf(value, pytext.Len(text), limit, "is too short", found)
	}
	return nil
}

func maxLength(_ validator, limit, value any, found report) error {
	if text, is := value.(string); is {
		return atMostOf(value, pytext.Len(text), limit, "is too long", found)
	}
	return nil
}

func minItems(_ validator, limit, value any, found report) error {
	if list, is := value.([]any); is {
		return atLeastOf(value, len(list), limit, "is too short", found)
	}
	return nil
}

func maxItems(_ validator, limit, value any, found report) error {
	if list, is := value.([]any); is {
		return atMostOf(value, len(list), limit, "is too long", found)
	}
	return nil
}

func minProperties(_ validator, limit, value any, found report) error {
	if o, is := object(value); is {
		return atLeastOf(value, o.Len(), limit, "does not have enough properties", found)
	}
	return nil
}

func maxProperties(_ validator, limit, value any, found report) error {
	if o, is := object(value); is {
		return atMostOf(value, o.Len(), limit, "has too many properties", found)
	}
	return nil
}

func matching(v validator, expression, value any, found report) error {
	text, is := value.(string)
	if !is {
		return nil
	}
	if so, err := v.schema.search(expression, text); so || err != nil {
		return err
	}
	return found(wrong(pytext.Repr(text) + " does not match " + pytext.ReprOf(expression)))
}

// format is heeded in a schema that is checked alone, for the one format that Python can tell there: an expression.
func format(v validator, name, value any, found report) error {
	text, is := value.(string)
	if !is || !v.formats || name != "regex" {
		return nil
	}
	_, err := pattern.Read(text)
	if err == nil {
		return nil
	}
	if err = asUnusable(err); kindOf(err) != "PatternError" {
		return err
	}
	return found(wrong(pytext.Repr(text) + " is not a 'regex'"))
}

func items(v validator, part, value any, found report) error {
	list, is := value.([]any)
	if !is {
		return nil
	}
	before := 0
	if v.part.Has("prefixItems") {
		var err error
		if before, err = count(v.part.Get("prefixItems")); err != nil {
			return err
		}
	}
	more := len(list) - before
	if more <= 0 {
		return nil
	}
	if part == false {
		var rest any = list[before:]
		if more == 1 {
			rest = list[before]
		}
		noun := "items"
		if before == 1 {
			noun = "item"
		}
		return found(wrong(fmt.Sprintf("Expected at most %d %s but found %d extra: %s", before, noun, more, pytext.ReprOf(rest))))
	}
	return v.checkEach(list, before, part, found)
}

// checkEach checks each member of a list, from one of them on, with one schema.
func (v validator) checkEach(list []any, from int, part any, found report) error {
	for i := from; i < len(list); i++ {
		if err := v.check(list[i], part, step{path: i}, found); err != nil {
			return err
		}
	}
	return nil
}

// checkInOrder checks the members of a list each with a schema of its own.
func (v validator) checkInOrder(list []any, parts any, found report) error {
	all, err := each(parts)
	if err != nil {
		return err
	}
	for i := range min(len(list), len(all)) {
		if err := v.check(list[i], all[i], step{i, i}, found); err != nil {
			return err
		}
	}
	return nil
}

func prefixItems(v validator, parts, value any, found report) error {
	if list, is := value.([]any); is {
		return v.checkInOrder(list, parts, found)
	}
	return nil
}

func contains(v validator, part, value any, found report) error {
	list, is := value.([]any)
	if !is {
		return nil
	}
	least, most := any(int64(1)), any(int64(len(list)))
	if v.part.Has("minContains") {
		least = v.part.Get("minContains")
	}
	if v.part.Has("maxContains") {
		most = v.part.Get("maxContains")
	}
	matches := 0
	for _, one := range list {
		so, err := v.valid(one, part)
		if err != nil {
			return err
		}
		if !so {
			continue
		}
		matches++
		c, ordered, err := compare(int64(matches), most)
		if err != nil {
			return err
		}
		if ordered && c > 0 {
			return found(&Error{Message: "Too many items match the given schema (expected at most " + pytext.Str(most) + ")", keyword: "maxContains"})
		}
	}
	c, ordered, err := compare(int64(matches), least)
	switch {
	case err != nil || !ordered || c >= 0:
		return err
	case matches == 0:
		return found(wrong(pytext.ReprOf(value) + " does not contain items matching the given schema"))
	}
	return found(&Error{Message: fmt.Sprintf("Too few items match the given schema (expected at least %s but only %d matched)", pytext.Str(least), matches), keyword: "minContains"})
}

func uniqueItems(_ validator, asked, value any, found report) error {
	if list, is := value.([]any); is && pyjson.Truthy(asked) && !unique(list) {
		return found(wrong(pytext.ReprOf(value) + " has non-unique elements"))
	}
	return nil
}

func properties(v validator, parts, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	all, err := members(parts)
	if err != nil {
		return err
	}
	for name, part := range all.All() {
		if !o.Has(name) {
			continue
		}
		if err := v.check(o.Get(name), part, step{name, name}, found); err != nil {
			return err
		}
	}
	return nil
}

func patternProperties(v validator, parts, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	all, err := members(parts)
	if err != nil {
		return err
	}
	for expression, part := range all.All() {
		for name, member := range o.All() {
			so, err := v.schema.search(expression, name)
			if err != nil {
				return err
			}
			if !so {
				continue
			}
			if err := v.check(member, part, step{name, expression}, found); err != nil {
				return err
			}
		}
	}
	return nil
}

// additional is the names that neither properties nor patternProperties know. Python tries the expressions all at once,
// joined in one.
func (v validator) additional(o *pyjson.Object) ([]any, error) {
	var expressions []string
	if patterns := v.part.Get("patternProperties"); v.part.Has("patternProperties") {
		all, err := each(patterns)
		if err != nil {
			return nil, err
		}
		for _, one := range all {
			expression, is := one.(string)
			if !is {
				return nil, unusable("TypeError", "an expression is %s", pytext.ReprOf(one))
			}
			expressions = append(expressions, expression)
		}
	}
	joined := strings.Join(expressions, "|")
	var names []any
	for name := range o.Keys() {
		if v.part.Has("properties") {
			if known, err := in(v.part.Get("properties"), name); err != nil {
				return nil, err
			} else if known {
				continue
			}
		}
		if joined != "" {
			if so, err := v.schema.search(joined, name); err != nil {
				return nil, err
			} else if so {
				continue
			}
		}
		names = append(names, name)
	}
	return names, nil
}

// additionalProperties goes through the names in their order, where Python goes through a set, whose order changes with
// each start.
func additionalProperties(v validator, part, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	names, err := v.additional(o)
	if err != nil {
		return err
	}
	if _, is := object(part); is {
		for _, name := range names {
			if err := v.check(o.Get(name.(string)), part, step{path: name}, found); err != nil {
				return err
			}
		}
		return nil
	}
	if pyjson.Truthy(part) || len(names) == 0 {
		return nil
	}
	names = sorted(names)
	if !v.part.Has("patternProperties") {
		return found(wrong("Additional properties are not allowed (" + extras(names) + " unexpected)"))
	}
	expressions, err := each(v.part.Get("patternProperties"))
	if err != nil {
		return err
	}
	verb := "do"
	if len(names) == 1 {
		verb = "does"
	}
	return found(wrong(quoted(names) + " " + verb + " not match any of the regexes: " + quoted(sorted(expressions))))
}

// sorted is some names in the order of their characters.
func sorted(names []any) []any {
	names = slices.Clone(names)
	slices.SortStableFunc(names, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	return names
}

func propertyNames(v validator, part, value any, found report) error {
	if o, is := object(value); is {
		for name := range o.Keys() {
			if err := v.check(name, part, step{}, found); err != nil {
				return err
			}
		}
	}
	return nil
}

func required(_ validator, names, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	all, err := each(names)
	if err != nil {
		return err
	}
	for _, name := range all {
		if has, err := in(o, name); err != nil {
			return err
		} else if has {
			continue
		}
		if err := found(wrong(pytext.ReprOf(name) + " is a required property")); err != nil {
			return err
		}
	}
	return nil
}

// needed reports each of some names that an object which has a property lacks.
func needed(o *pyjson.Object, names []any, property string, found report) error {
	for _, name := range names {
		if has, err := in(o, name); err != nil {
			return err
		} else if has {
			continue
		}
		if err := found(wrong(pytext.ReprOf(name) + " is a dependency of " + pytext.Repr(property))); err != nil {
			return err
		}
	}
	return nil
}

func dependentRequired(_ validator, names, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	all, err := members(names)
	if err != nil {
		return err
	}
	for property, dependency := range all.All() {
		if !o.Has(property) {
			continue
		}
		names, err := each(dependency)
		if err != nil {
			return err
		}
		if err := needed(o, names, property, found); err != nil {
			return err
		}
	}
	return nil
}

func dependentSchemas(v validator, parts, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	all, err := members(parts)
	if err != nil {
		return err
	}
	for property, part := range all.All() {
		if !o.Has(property) {
			continue
		}
		if err := v.check(value, part, step{rule: property}, found); err != nil {
			return err
		}
	}
	return nil
}

func allOf(v validator, parts, value any, found report) error {
	all, err := each(parts)
	if err != nil {
		return err
	}
	for i, part := range all {
		if err := v.check(value, part, step{rule: i}, found); err != nil {
			return err
		}
	}
	return nil
}

// choose is the place of the first of some schemas that a value follows, or what is wrong with it by each.
func (v validator) choose(value any, parts []any) (int, []*Error, error) {
	var causes []*Error
	for i, part := range parts {
		wrong, err := v.errorsBy(value, part, step{rule: i})
		if err != nil {
			return 0, nil, err
		}
		if len(wrong) == 0 {
			return i, nil, nil
		}
		causes = append(causes, wrong...)
	}
	return len(parts), causes, nil
}

func noneOf(value any, causes []*Error) *Error {
	return &Error{Message: pytext.ReprOf(value) + " is not valid under any of the given schemas", causes: causes}
}

func anyOf(v validator, parts, value any, found report) error {
	all, err := each(parts)
	if err != nil {
		return err
	}
	chosen, causes, err := v.choose(value, all)
	if err != nil || chosen < len(all) {
		return err
	}
	return found(noneOf(value, causes))
}

func oneOf(v validator, parts, value any, found report) error {
	all, err := each(parts)
	if err != nil {
		return err
	}
	chosen, causes, err := v.choose(value, all)
	if err != nil {
		return err
	}
	if chosen == len(all) {
		return found(noneOf(value, causes))
	}
	var more []any
	for _, part := range all[chosen+1:] {
		so, err := v.valid(value, part)
		if err != nil {
			return err
		}
		if so {
			more = append(more, part)
		}
	}
	if len(more) == 0 {
		return nil
	}
	return found(wrong(pytext.ReprOf(value) + " is valid under each of " + quoted(append(more, all[chosen]))))
}

func not(v validator, part, value any, found report) error {
	if so, err := v.valid(value, part); !so || err != nil {
		return err
	}
	return found(wrong(pytext.ReprOf(value) + " should not be valid under " + pytext.ReprOf(part)))
}

func ifThenElse(v validator, part, value any, found report) error {
	so, err := v.valid(value, part)
	if err != nil {
		return err
	}
	branch := "else"
	if so {
		branch = "then"
	}
	if !v.part.Has(branch) {
		return nil
	}
	return v.check(value, v.part.Get(branch), step{rule: branch}, found)
}

func unevaluatedItems(v validator, _, value any, found report) error {
	list, is := value.([]any)
	if !is {
		return nil
	}
	seen, err := evaluator{v, v.draft}.items(list, v.part)
	if err != nil {
		return err
	}
	var rest []any
	for i, one := range list {
		if !seen[i] {
			rest = append(rest, one)
		}
	}
	if len(rest) == 0 {
		return nil
	}
	return found(wrong("Unevaluated items are not allowed (" + extras(rest) + " unexpected)"))
}

func unevaluatedProperties(v validator, part, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	seen, err := evaluator{v, v.draft}.properties(o, v.part)
	if err != nil {
		return err
	}
	var rest []any
	for name, member := range o.All() {
		if seen[name] {
			continue
		}
		wrong, err := v.errorsBy(member, part, step{name, name})
		if err != nil {
			return err
		}
		for range wrong { // told once for each thing wrong with it
			rest = append(rest, name)
		}
	}
	if len(rest) == 0 {
		return nil
	}
	if part == false {
		return found(wrong("Unevaluated properties are not allowed (" + extras(sorted(rest)) + " unexpected)"))
	}
	return found(wrong("Unevaluated properties are not valid under the given schema (" + extras(rest) + " unevaluated and invalid)"))
}
