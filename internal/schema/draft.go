package schema

import (
	"math"
	"math/big"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// draft is a version of JSON Schema: what a schema's words mean changes from one to the next.
type draft int

const (
	draft3 draft = iota + 1
	draft4
	draft6
	draft7
	draft201909
	draft202012
)

var addresses = map[string]draft{
	"http://json-schema.org/draft-03/schema":       draft3,
	"http://json-schema.org/draft-04/schema":       draft4,
	"http://json-schema.org/draft-06/schema":       draft6,
	"http://json-schema.org/draft-07/schema":       draft7,
	"https://json-schema.org/draft/2019-09/schema": draft201909,
	"https://json-schema.org/draft/2020-12/schema": draft202012,
}

// draftOf is the draft that a schema names in its $schema, or the one around it: jsonschema's validator_for.
func draftOf(part any, around draft) (draft, error) {
	if _, is := part.(bool); is {
		return around, nil
	}
	names, err := in(part, "$schema")
	if err != nil || !names {
		return around, err
	}
	o, is := object(part)
	if !is {
		return 0, unusable("TypeError", "%s has no $schema", pytext.ReprOf(part))
	}
	switch name := o.Get("$schema").(type) {
	case string:
		address, err := split(name)
		if err != nil {
			return 0, err
		}
		if named, known := addresses[address.String()]; known {
			return named, nil
		}
	case []any, *pyjson.Object:
		return 0, unusable("TypeError", "$schema is %s", pytext.ReprOf(name))
	default:
		if pyjson.Truthy(name) {
			return 0, unusable("AttributeError", "$schema is %s", pytext.ReprOf(name))
		}
	}
	return around, nil
}

// is tells whether a value is of a type, and whether the draft has a type of that name.
func (d draft) is(value any, name string) (is, known bool) {
	switch name {
	case "array":
		_, is = value.([]any)
	case "boolean":
		_, is = value.(bool)
	case "integer":
		switch v := value.(type) {
		case int64, *big.Int:
			is = true
		case float64:
			is = d >= draft6 && math.Trunc(v) == v && !math.IsInf(v, 0)
		}
	case "null":
		is = value == nil
	case "number":
		is = number(value)
	case "object":
		_, is = object(value)
	case "string":
		_, is = value.(string)
	case "any":
		is = true
		return is, d == draft3
	default:
		return false, false
	}
	return is, true
}

// keyword checks a value with one word of a schema, v being the validator of the schema that holds it.
type keyword func(v validator, word, value any, found report) error

// keyword is what the draft makes of a word, nil for one it does not know.
func (d draft) keyword(word string) keyword {
	latest := d == draft202012
	switch word {
	case "$ref":
		return follow
	case "$recursiveRef":
		return when(d == draft201909, recursiveReference)
	case "$dynamicRef":
		return when(latest, follow)
	case "type":
		return either(d == draft3, typeUntil3, typeOf)
	case "enum":
		return enum
	case "const":
		return when(d >= draft6, constant)

	case "minimum":
		return either(d <= draft4, minimumUntil4, minimum)
	case "maximum":
		return either(d <= draft4, maximumUntil4, maximum)
	case "exclusiveMinimum":
		return when(d >= draft6, exclusiveMinimum)
	case "exclusiveMaximum":
		return when(d >= draft6, exclusiveMaximum)
	case "multipleOf":
		return when(d >= draft4, multipleOf)
	case "divisibleBy":
		return when(d == draft3, multipleOf)
	case "minLength":
		return minLength
	case "maxLength":
		return maxLength
	case "pattern":
		return matching
	case "format":
		return format

	case "items":
		if latest {
			return items
		}
		return either(d <= draft4, itemsUntil4, itemsUntil201909)
	case "prefixItems":
		return when(latest, prefixItems)
	case "additionalItems":
		return when(!latest, additionalItems)
	case "unevaluatedItems":
		return when(d >= draft201909, unevaluatedItems)
	case "contains":
		return when(d >= draft6, either(d <= draft7, containsUntil7, contains))
	case "minItems":
		return minItems
	case "maxItems":
		return maxItems
	case "uniqueItems":
		return uniqueItems

	case "properties":
		return either(d == draft3, propertiesUntil3, properties)
	case "patternProperties":
		return patternProperties
	case "additionalProperties":
		return additionalProperties
	case "unevaluatedProperties":
		return when(d >= draft201909, unevaluatedProperties)
	case "propertyNames":
		return when(d >= draft6, propertyNames)
	case "required":
		return when(d >= draft4, required)
	case "minProperties":
		return when(d >= draft4, minProperties)
	case "maxProperties":
		return when(d >= draft4, maxProperties)
	case "dependencies":
		return when(d <= draft7, either(d == draft3, dependenciesUntil3, dependenciesUntil7))
	case "dependentRequired":
		return when(d >= draft201909, dependentRequired)
	case "dependentSchemas":
		return when(d >= draft201909, dependentSchemas)

	case "allOf":
		return when(d >= draft4, allOf)
	case "anyOf":
		return when(d >= draft4, anyOf)
	case "oneOf":
		return when(d >= draft4, oneOf)
	case "not":
		return when(d >= draft4, not)
	case "if":
		return when(d >= draft7, ifThenElse)
	case "extends":
		return when(d == draft3, extends)
	case "disallow":
		return when(d == draft3, disallow)
	}
	return nil
}

func when(known bool, k keyword) keyword { return either(known, k, nil) }

func either(first bool, a, b keyword) keyword {
	if first {
		return a
	}
	return b
}

// alone is whether the draft passes over what stands beside a $ref.
func (d draft) alone() bool { return d <= draft7 }

// holding is where a word of a schema holds others.
type holding int

const (
	none    holding = iota
	itself          // its value is one
	inOrder         // in its list
	byName          // in its object
)

// holds is where a draft has schemas under a word, but for what it has in a form or another: items and dependencies.
func (d draft) holds(word string) holding {
	known, where := false, itself
	switch word {
	case "definitions", "patternProperties", "properties":
		known, where = true, byName
	case "$defs", "dependentSchemas":
		known, where = d >= draft201909, byName
	case "allOf", "anyOf", "oneOf":
		known, where = d >= draft4, inOrder
	case "prefixItems":
		known, where = d == draft202012, inOrder
	case "extends":
		known, where = d == draft3, inOrder
	case "additionalProperties":
		known = true
	case "additionalItems":
		known = d < draft202012
	case "not":
		known = d >= draft4
	case "contains", "propertyNames":
		known = d >= draft6
	case "if", "then", "else":
		known = d >= draft7
	case "contentSchema", "unevaluatedItems", "unevaluatedProperties":
		known = d >= draft201909
	case "items":
		known = d == draft202012
	}
	if !known {
		return none
	}
	return where
}

// name is the word a schema gives its own address in.
func (d draft) name() string {
	if d <= draft4 {
		return "id"
	}
	return "$id"
}

// id is the address a schema gives itself, "" with false when it gives none.
func (d draft) id(part any) (string, bool, error) {
	if _, is := part.(bool); is && d >= draft6 {
		return "", false, nil
	}
	o, is := object(part)
	if !is {
		return "", false, d.noSchema(part)
	}
	if d.alone() && o.Has("$ref") {
		return "", false, nil
	}
	switch id := o.Get(d.name()).(type) {
	case nil:
		return "", false, nil
	case string:
		if d.alone() && strings.HasPrefix(id, "#") {
			return "", false, nil // the name of a place, not an address
		}
		return strings.TrimRight(id, "#"), true, nil
	default:
		return "", false, unusable("AttributeError", "%s is %s", d.name(), pytext.ReprOf(id))
	}
}

// noSchema is what Python meets when it looks for a word in what is no schema.
func (d draft) noSchema(part any) error {
	kind := "AttributeError"
	if _, err := each(part); err != nil && d.alone() {
		kind = "TypeError"
	}
	return unusable(kind, "%s where a schema is", pytext.ReprOf(part))
}
