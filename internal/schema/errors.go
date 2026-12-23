package schema

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pytext"
)

// Error is what is wrong with a value.
type Error struct {
	// Message says it in a sentence.
	Message string

	keyword string // of the schema, which the value breaks; "" for a schema that is false
	path    []any  // to the value, from the one that the error it is a cause of is about
	rule    []any  // to what the value breaks, likewise; its last step is the keyword
	value   any
	part    any      // of the schema: the one that holds the keyword
	draft   draft    // whose types the value has
	causes  []*Error // when several schemas could do, what is wrong with the value by each
	of      bool     // the value is itself a schema, checked with a metaschema
}

// Error is Python's str(error): the message, then the part of the schema and the value that do not agree.
func (e *Error) Error() string {
	schema, instance := "schema", "instance"
	if e.of {
		schema, instance = "metaschema", "schema"
	}
	keyword := "None"
	if e.keyword != "" {
		keyword = pytext.Repr(e.keyword)
	}
	return e.Message + "\n\nFailed validating " + keyword + " in " + schema + steps(e.rule[:max(len(e.rule)-1, 0)]) + ":\n    " + inset(e.part) +
		"\n\nOn " + instance + steps(e.path) + ":\n    " + inset(e.value)
}

func steps(path []any) string {
	var text strings.Builder
	for _, step := range path {
		text.WriteString("[" + pytext.ReprOf(step) + "]")
	}
	return text.String()
}

func inset(value any) string { return strings.ReplaceAll(pytext.Pretty(value, 72), "\n", "\n    ") }

// Unusable is why a value could not be checked: the schema is none, or goes beyond what is done here.
type Unusable struct {
	// Kind is the exception Python raises, by its name: SchemaError, or what it met on its way.
	Kind string
	Why  string
}

func (e *Unusable) Error() string { return e.Why }

func unusable(kind, why string, about ...any) error {
	return &Unusable{kind, fmt.Sprintf(why, about...)}
}

// rank is what the errors of a value are compared by. The highest is told: the nearest to the whole value, then the
// last along it, then one that is no choice between schemas, then one about a value that is not even of the type asked
// for. Of the causes of a choice, it is the lowest that says the most.
type rank struct {
	path  []any
	plain bool
	typed bool
}

func (e *Error) rank() (rank, error) {
	typed, err := e.typed()
	return rank{e.path, e.keyword != "anyOf" && e.keyword != "oneOf", typed}, err
}

// typed is whether the value is of the type that the schema asks for.
func (e *Error) typed() (bool, error) {
	part, is := object(e.part)
	if !is || !part.Has("type") {
		return false, nil
	}
	types, err := listed(part.Get("type"))
	if err != nil {
		return false, err
	}
	for _, name := range types {
		text, is := name.(string)
		if !is && !hashable(name) {
			return false, unusable("TypeError", "a type is %s", pytext.ReprOf(name))
		}
		of, known := e.draft.is(e.value, text)
		if !is || !known {
			return false, unusable("UndefinedTypeCheck", "Type %s is unknown to this type checker", pytext.ReprOf(name))
		}
		if of {
			return true, nil
		}
	}
	return false, nil
}

func (r rank) compare(other rank) int {
	return cmp.Or(
		cmp.Compare(len(other.path), len(r.path)),
		slices.CompareFunc(r.path, other.path, compareSteps),
		trueLast(r.plain, other.plain),
		trueLast(!r.typed, !other.typed),
	)
}

// compareSteps compares two steps out of one value: both are names, or both are places in a list.
func compareSteps(a, b any) int {
	if name, is := a.(string); is {
		return strings.Compare(name, b.(string))
	}
	return cmp.Compare(a.(int), b.(int))
}

func trueLast(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// deepest is the error itself or, while it is a choice between schemas, the lowest of its causes, unless two rank the
// same.
func (e *Error) deepest() (*Error, error) {
	for len(e.causes) > 0 {
		ranks := make([]rank, len(e.causes))
		for i, cause := range e.causes {
			var err error
			if ranks[i], err = cause.rank(); err != nil {
				return nil, err
			}
		}
		least := 0
		for i := range ranks {
			if ranks[i].compare(ranks[least]) < 0 {
				least = i
			}
		}
		for i := range ranks {
			if i != least && ranks[i].compare(ranks[least]) == 0 {
				return e, nil
			}
		}
		e = e.causes[least]
	}
	return e, nil
}

// wrapped is why a $ref leads nowhere, in the exception of its own that jsonschema has for it.
func wrapped(err error) error {
	switch kindOf(err) {
	case "Unresolvable", "PointerToNowhere", "NoSuchAnchor", "InvalidAnchor":
		return unusable("_WrappedReferencingError", "%s: %s", kindOf(err), err)
	}
	return err
}

func kindOf(err error) string {
	var u *Unusable
	if errors.As(err, &u) {
		return u.Kind
	}
	return ""
}
