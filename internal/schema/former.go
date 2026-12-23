package schema

import (
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// The words that an older draft had otherwise, each named after the last one that has it so.

func typeUntil3(v validator, names, value any, found report) error {
	types, err := listed(names)
	if err != nil {
		return err
	}
	var causes []*Error
	for i, one := range types {
		if _, part := object(one); !part {
			if is, err := v.is(value, one); is || err != nil {
				return err
			}
			continue
		}
		wrong, err := v.errorsBy(value, one, step{rule: i})
		if len(wrong) == 0 || err != nil {
			return err
		}
		causes = append(causes, wrong...)
	}
	said := make([]any, len(types))
	for i, one := range types {
		said[i] = one
		if part, is := object(one); is && part.Has("name") {
			said[i] = part.Get("name")
		}
	}
	return found(&Error{Message: pytext.ReprOf(value) + " is not of type " + quoted(said), causes: causes})
}

func disallow(v validator, names, value any, found report) error {
	types, err := listed(names)
	if err != nil {
		return err
	}
	for _, one := range types {
		so, err := v.valid(value, pyjson.Obj("type", []any{one}))
		if err != nil {
			return err
		}
		if !so {
			continue
		}
		if err := found(wrong(pytext.ReprOf(one) + " is disallowed for " + pytext.ReprOf(value))); err != nil {
			return err
		}
	}
	return nil
}

func extends(v validator, parts, value any, found report) error {
	if _, one := object(parts); one {
		return v.check(value, parts, step{}, found)
	}
	return allOf(v, parts, value, found)
}

func minimumUntil4(v validator, limit, value any, found report) error {
	if pyjson.Truthy(v.part.Get("exclusiveMinimum")) {
		return bounded(value, limit, atMost, isAtMost, found)
	}
	return bounded(value, limit, below, isBelow, found)
}

func maximumUntil4(v validator, limit, value any, found report) error {
	if pyjson.Truthy(v.part.Get("exclusiveMaximum")) {
		return bounded(value, limit, atLeast, isAtLeast, found)
	}
	return bounded(value, limit, above, isAbove, found)
}

func itemsUntil4(v validator, parts, value any, found report) error {
	list, is := value.([]any)
	if !is {
		return nil
	}
	if _, one := object(parts); one {
		return v.checkEach(list, 0, parts, found)
	}
	return v.checkInOrder(list, parts, found)
}

func itemsUntil201909(v validator, parts, value any, found report) error {
	list, is := value.([]any)
	if !is {
		return nil
	}
	if _, several := parts.([]any); several {
		return v.checkInOrder(list, parts, found)
	}
	return v.checkEach(list, 0, parts, found)
}

func additionalItems(v validator, part, value any, found report) error {
	list, is := value.([]any)
	if !is || !v.part.Has("items") { // each item is then as it should be
		return nil
	}
	items := v.part.Get("items")
	if _, one := object(items); one {
		return nil
	}
	known, err := count(items)
	if err != nil {
		return err
	}
	if _, is := object(part); is {
		return v.checkEach(list, known, part, found)
	}
	if pyjson.Truthy(part) || len(list) <= known {
		return nil
	}
	return found(wrong("Additional items are not allowed (" + extras(list[known:]) + " unexpected)"))
}

func containsUntil7(v validator, part, value any, found report) error {
	list, is := value.([]any)
	if !is {
		return nil
	}
	for _, one := range list {
		if so, err := v.valid(one, part); so || err != nil {
			return err
		}
	}
	return found(wrong("None of " + pytext.ReprOf(value) + " are valid under the given schema"))
}

func propertiesUntil3(v validator, parts, value any, found report) error {
	o, is := object(value)
	if !is {
		return nil
	}
	all, err := members(parts)
	if err != nil {
		return err
	}
	for name, part := range all.All() {
		if o.Has(name) {
			if err := v.check(o.Get(name), part, step{name, name}, found); err != nil {
				return err
			}
			continue
		}
		member, err := members(part)
		if err != nil {
			return err
		}
		if !pyjson.Truthy(member.Get("required")) {
			continue
		}
		if err := found(&Error{
			Message: pytext.Repr(name) + " is a required property",
			keyword: "required", path: []any{name}, rule: []any{name, "required"}, value: value, part: v.part,
		}); err != nil {
			return err
		}
	}
	return nil
}

func dependenciesUntil3(v validator, dependencies, value any, found report) error {
	return v.dependent(dependencies, value, func(property string, dependency any) error {
		if _, is := object(dependency); is {
			return v.check(value, dependency, step{rule: property}, found)
		}
		names, err := listed(dependency)
		if err != nil {
			return err
		}
		return needed(value.(*pyjson.Object), names, property, found)
	})
}

func dependenciesUntil7(v validator, dependencies, value any, found report) error {
	return v.dependent(dependencies, value, func(property string, dependency any) error {
		if names, is := dependency.([]any); is {
			return needed(value.(*pyjson.Object), names, property, found)
		}
		return v.check(value, dependency, step{rule: property}, found)
	})
}

// dependent goes through what depends on each property that an object has.
func (v validator) dependent(dependencies, value any, check func(property string, dependency any) error) error {
	o, is := object(value)
	if !is {
		return nil
	}
	all, err := members(dependencies)
	if err != nil {
		return err
	}
	for property, dependency := range all.All() {
		if !o.Has(property) {
			continue
		}
		if err := check(property, dependency); err != nil {
			return err
		}
	}
	return nil
}

func recursiveReference(v validator, _, value any, found report) error {
	part, from, err := v.from.lookupRecursive()
	if err != nil {
		return err
	}
	return v.checkFrom(from, value, part, step{}, found)
}
