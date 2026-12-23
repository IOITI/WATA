package schema

import (
	"errors"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// report is told each error as it is found, and ends the search by an error of its own.
type report func(*Error) error

// errEnough ends a search that the first error settles.
var errEnough = errors.New("one error is enough")

func first(*Error) error { return errEnough }

// validator checks values with a schema, or with a part of one.
type validator struct {
	schema  *Schema        // the whole
	part    *pyjson.Object // the one that is read
	draft   draft
	from    resolver
	depth   int
	formats bool // a value must have the format it is said to have
}

// deepest is about how far Python goes, two calls for each schema in another, before it gives up.
const deepest = 950

func (v validator) deeper(calls int) (validator, error) {
	if v.depth += calls; v.depth > deepest {
		return v, unusable("RecursionError", "maximum recursion depth exceeded")
	}
	return v, nil
}

// on is the validator of another part, by the draft that it names. A $id it has is passed over.
func (v validator) on(part any) (validator, error) {
	named, err := draftOf(part, v.draft)
	if err != nil {
		return v, err
	}
	o, is := object(part)
	if !is {
		return v, unusable("AttributeError", "%s where a schema is", pytext.ReprOf(part))
	}
	v.part, v.draft = o, named
	return v, nil
}

// step is where a part of a value and a part of a schema are in those that hold them, nil for the same.
type step struct{ path, rule any }

// check goes through what is wrong with a value by a part of the schema.
func (v validator) check(value, part any, at step, found report) error {
	if truth, is := part.(bool); is {
		if truth {
			return nil
		}
		return found(refused(value)) // where it is is not said
	}
	id, has, err := v.draft.id(part)
	if err != nil {
		return err
	}
	if has {
		if v.from, err = v.from.at(id); err != nil {
			return err
		}
	}
	return v.checkFrom(v.from, value, part, at, found)
}

func refused(value any) *Error {
	return &Error{Message: "False schema does not allow " + pytext.ReprOf(value), value: value, part: false}
}

// checkFrom is check with a part whose references start from elsewhere.
func (v validator) checkFrom(from resolver, value, part any, at step, found report) error {
	if truth, is := part.(bool); is {
		if truth {
			return nil
		}
		return found(refused(value))
	}
	around := v.draft
	v, err := v.on(part)
	if err != nil {
		return err
	}
	v.from = from
	return v.walk(around, value, at, found)
}

// valid is whether nothing is wrong with a value by a part of the schema, whose own $id is passed over.
func (v validator) valid(value, part any) (bool, error) {
	if truth, is := part.(bool); is {
		return truth, nil
	}
	v, err := v.on(part)
	if err != nil {
		return false, err
	}
	return without(v.walk(v.draft, value, step{}, first))
}

// passes is valid, a $id heeded.
func (v validator) passes(value, part any) (bool, error) {
	return without(v.check(value, part, step{}, first))
}

func without(err error) (bool, error) {
	if errors.Is(err, errEnough) {
		return false, nil
	}
	return err == nil, err
}

// errorsBy is what is wrong with a value by a part of the schema.
func (v validator) errorsBy(value, part any, at step) ([]*Error, error) {
	var all []*Error
	err := v.check(value, part, at, func(e *Error) error {
		all = append(all, e)
		return nil
	})
	return all, err
}

// walk checks a value with each word of a schema in turn. It is the draft around the schema that says whether a $ref
// stands alone in it.
func (v validator) walk(around draft, value any, at step, found report) error {
	v, err := v.deeper(2)
	if err != nil {
		return err
	}
	var word string
	tell := func(e *Error) error {
		if e.part == nil {
			e.value, e.part = value, v.part
			if e.keyword == "" {
				e.keyword = word
			}
		}
		if e.draft == 0 {
			e.draft = v.draft
		}
		if word != "if" && word != "$ref" {
			e.rule = slices.Insert(e.rule, 0, any(word))
		}
		if at.path != nil {
			e.path = slices.Insert(e.path, 0, at.path)
		}
		if at.rule != nil {
			e.rule = slices.Insert(e.rule, 0, at.rule)
		}
		return found(e)
	}
	if ref := v.part.Get("$ref"); ref != nil && around.alone() {
		word = "$ref"
		return follow(v, ref, value, tell)
	}
	for name, given := range v.part.All() {
		if check := v.draft.keyword(name); check != nil {
			word = name
			if err := check(v, given, value, tell); err != nil {
				return err
			}
		}
	}
	return nil
}

// is tells whether a value is of a type of the draft's.
func (v validator) is(value, name any) (bool, error) {
	text, is := name.(string)
	if !is && !hashable(name) {
		return false, unusable("TypeError", "a type is %s", pytext.ReprOf(name))
	}
	of, known := v.draft.is(value, text)
	if !is || !known {
		return false, unusable("UnknownType", "Unknown type %s for validator with schema", pytext.ReprOf(name))
	}
	return of, nil
}
