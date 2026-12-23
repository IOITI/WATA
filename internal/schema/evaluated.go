package schema

import (
	"github.com/IOITI/wata/internal/pyjson"
)

// evaluator finds what unevaluatedItems and unevaluatedProperties leave alone: what another word looked at, in the
// schema or in those that it refers to and is made of. It reads them all as the draft of the word that asks does, even
// a part that names another.
type evaluator struct {
	validator
	as draft
}

// next goes on with another part of the schema.
type next func(e evaluator, part any) error

func (e evaluator) latest() bool { return e.as == draft202012 }

// items is the places in a list that a part of the schema looked at.
func (e evaluator) items(list []any, part any) (map[int]bool, error) {
	seen := map[int]bool{}
	if _, is := part.(bool); is {
		return seen, nil
	}
	o, err := members(part)
	if err != nil {
		return nil, err
	}
	if e.validator, err = e.deeper(1); err != nil {
		return nil, err
	}
	until := func(n int) {
		for i := range n {
			seen[i] = true
		}
	}
	if e.latest() && o.Has("items") {
		until(len(list))
		return seen, nil
	}
	also := func(e evaluator, part any) error {
		more, err := e.items(list, part)
		for i := range more {
			seen[i] = true
		}
		return err
	}
	if err := e.referred(o, also); err != nil {
		return nil, err
	}
	first := "items"
	if e.latest() {
		first = "prefixItems"
	}
	if o.Has(first) {
		items := o.Get(first)
		if _, one := object(items); !e.latest() && (one || o.Has("additionalItems")) {
			until(len(list))
			return seen, nil
		}
		n, err := count(items)
		if err != nil {
			return nil, err
		}
		until(n)
	}
	if err := e.branch(o, list, also); err != nil {
		return nil, err
	}
	for _, word := range []string{"contains", "unevaluatedItems"} {
		if !o.Has(word) {
			continue
		}
		for i, one := range list {
			so, err := e.valid(one, o.Get(word))
			if err != nil {
				return nil, err
			}
			if so {
				seen[i] = true
			}
		}
	}
	return seen, e.followed(o, list, also)
}

// properties is the names of an object that a part of the schema looked at.
func (e evaluator) properties(value *pyjson.Object, part any) (map[string]bool, error) {
	seen := map[string]bool{}
	if _, is := part.(bool); is {
		return seen, nil
	}
	o, err := members(part)
	if err != nil {
		return nil, err
	}
	if e.validator, err = e.deeper(1); err != nil {
		return nil, err
	}
	also := func(e evaluator, part any) error {
		more, err := e.properties(value, part)
		for name := range more {
			seen[name] = true
		}
		return err
	}
	if err := e.referred(o, also); err != nil {
		return nil, err
	}
	named := e.namedUntil201909
	if e.latest() {
		named = e.named
	}
	if err := named(o, value, seen); err != nil {
		return nil, err
	}
	if err := e.like(o, value, seen); err != nil {
		return nil, err
	}
	if o.Has("dependentSchemas") {
		parts, err := members(o.Get("dependentSchemas"))
		if err != nil {
			return nil, err
		}
		for name, part := range parts.All() {
			if !value.Has(name) {
				continue
			}
			if err := also(e, part); err != nil {
				return nil, err
			}
		}
	}
	if err := e.followed(o, value, also); err != nil {
		return nil, err
	}
	return seen, e.branch(o, value, also)
}

// named adds the properties that a schema names, and those that follow what it says of the others.
func (e evaluator) named(o, value *pyjson.Object, seen map[string]bool) error {
	if properties, is := object(o.Get("properties")); is {
		for name := range properties.Keys() {
			seen[name] = true
		}
	}
	for _, word := range []string{"additionalProperties", "unevaluatedProperties"} {
		part := o.Get(word)
		if part == nil {
			continue
		}
		for name, member := range value.All() {
			so, err := e.passes(member, part)
			if err != nil {
				return err
			}
			if so {
				seen[name] = true
			}
		}
	}
	return nil
}

// namedUntil201909 takes the words of the schema that additionalProperties and unevaluatedProperties hold for names of
// properties, as jsonschema does.
func (e evaluator) namedUntil201909(o, value *pyjson.Object, seen map[string]bool) error {
	for _, word := range []string{"properties", "additionalProperties", "unevaluatedProperties"} {
		names, is := object(o.Get(word))
		if o.Get(word) == true {
			names, is = value, true
		}
		if !is {
			continue
		}
		for name := range names.Keys() {
			seen[name] = true
		}
	}
	return nil
}

// like adds the properties whose name one of the expressions of a schema is found in.
func (e evaluator) like(o, value *pyjson.Object, seen map[string]bool) error {
	if !o.Has("patternProperties") {
		return nil
	}
	for name := range value.Keys() {
		expressions, err := each(o.Get("patternProperties"))
		if err != nil {
			return err
		}
		for _, expression := range expressions {
			so, err := e.schema.search(expression, name)
			if err != nil {
				return err
			}
			if so {
				seen[name] = true
			}
		}
	}
	return nil
}

// referred goes on with the schemas that one refers to.
func (e evaluator) referred(o *pyjson.Object, also next) error {
	words := []string{"$ref", "$dynamicRef"}
	if !e.latest() {
		words = words[:1]
	}
	for _, word := range words {
		ref := o.Get(word)
		if ref == nil {
			continue
		}
		part, from, err := e.from.lookup(ref)
		if err != nil {
			return err
		}
		if err := e.refer(part, from, also); err != nil {
			return err
		}
	}
	if e.latest() || !o.Has("$recursiveRef") {
		return nil
	}
	part, from, err := e.from.lookupRecursive()
	if err != nil {
		return err
	}
	return e.refer(part, from, also)
}

func (e evaluator) refer(part any, from resolver, also next) error {
	if _, is := part.(bool); !is {
		var err error
		if e.validator, err = e.on(part); err != nil {
			return err
		}
	}
	e.from = from
	return also(e, part)
}

// branch goes on with an if that the value follows and its then, or with its else.
func (e evaluator) branch(o *pyjson.Object, value any, also next) error {
	if !o.Has("if") {
		return nil
	}
	so, err := e.valid(value, o.Get("if"))
	if err != nil {
		return err
	}
	words := []string{"else"}
	if so {
		words = []string{"if", "then"}
	}
	for _, word := range words {
		if !o.Has(word) {
			continue
		}
		if err := also(e, o.Get(word)); err != nil {
			return err
		}
	}
	return nil
}

// followed goes on with those of the schemas one is made of that the value follows.
func (e evaluator) followed(o *pyjson.Object, value any, also next) error {
	for _, word := range []string{"allOf", "oneOf", "anyOf"} {
		if !o.Has(word) {
			continue
		}
		parts, err := each(o.Get(word))
		if err != nil {
			return err
		}
		for _, part := range parts {
			so, err := e.passes(value, part)
			if err != nil {
				return err
			}
			if !so {
				continue
			}
			if err := also(e, part); err != nil {
				return err
			}
		}
	}
	return nil
}
