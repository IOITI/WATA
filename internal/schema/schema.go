// Package schema checks a value with a JSON Schema, and says what is wrong with it in the words of Python's
// jsonschema, which WATA's logs and pages show and Claude reads. It knows each draft from the third to that of 2020-12.
package schema

import (
	"errors"
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/schema/pattern"
)

// Schema is a JSON Schema that was read. Several goroutines may check values with it at once.
type Schema struct {
	contents    any
	draft       draft
	library     *library
	expressions sync.Map // of what its words look for, by their text
	metaschema  bool
}

// Read takes a schema as pyjson reads it. It fails with an *Unusable when it is none.
func Read(contents any) (*Schema, error) {
	d, err := draftOf(contents, draft202012)
	if err != nil {
		return nil, err
	}
	var wrong *Error
	err = metaschemaOf(d).walk(contents, func(e *Error) error {
		wrong = e
		return errEnough
	})
	if wrong != nil {
		wrong.of = true
		return nil, &Unusable{"SchemaError", wrong.Error()}
	}
	if err != nil {
		return nil, err
	}
	return newSchema(contents, d)
}

func newSchema(contents any, d draft) (*Schema, error) {
	l, err := newLibrary(resource{contents, d})
	if err != nil {
		return nil, err
	}
	return &Schema{contents: contents, draft: d, library: l}, nil
}

// metaschemaOf is the schema that the schemas of a draft follow.
func metaschemaOf(d draft) *Schema { return ofDrafts()[d] }

var ofDrafts = sync.OnceValue(func() map[draft]*Schema {
	all := map[draft]*Schema{}
	for address, d := range addresses {
		s, err := newSchema(official().resources[address].contents, d)
		if err != nil {
			panic(err) // it is part of the program
		}
		s.metaschema = true
		all[d] = s
	}
	return all
})

// Check is nil for a value, read from JSON or made of what pyjson writes, that follows the schema. It fails with an *Error,
// the one that tells the most among what is wrong with the value, or with an *Unusable when the schema could not be
// followed to its end.
func (s *Schema) Check(value any) error {
	var most *Error
	var highest rank
	if err := s.walk(pyjson.AsRead(value), func(e *Error) error {
		r, err := e.rank()
		if err == nil && (most == nil || r.compare(highest) > 0) {
			most, highest = e, r
		}
		return err
	}); err != nil {
		return err
	}
	if most == nil {
		return nil
	}
	most, err := most.deepest()
	if err != nil {
		return err
	}
	return most
}

// walk reports whatever is wrong with a value.
func (s *Schema) walk(value any, found report) error {
	if truth, is := s.contents.(bool); is {
		if truth {
			return nil
		}
		return found(refused(value))
	}
	o, is := object(s.contents)
	if !is {
		return s.draft.noSchema(s.contents)
	}
	v := validator{schema: s, part: o, draft: s.draft, from: resolver{library: s.library, base: s.library.address}, formats: s.metaschema}
	return v.walk(s.draft, value, step{}, found)
}

// search looks for an expression of the schema's in a text.
func (s *Schema) search(expression any, text string) (bool, error) {
	written, is := expression.(string)
	if !is {
		return false, unusable("TypeError", "an expression is %s", pytext.ReprOf(expression))
	}
	read, known := s.expressions.Load(written)
	if !known {
		p, err := pattern.Read(written)
		if err != nil {
			return false, asUnusable(err)
		}
		read, _ = s.expressions.LoadOrStore(written, p)
	}
	found, err := read.(*pattern.Pattern).Search(text)
	if err != nil {
		return false, asUnusable(err)
	}
	return found, nil
}

// asUnusable is why an expression could not be looked for: Python refuses it, or Go cannot look for it.
func asUnusable(err error) error {
	var invalid *pattern.Invalid
	if errors.As(err, &invalid) {
		return &Unusable{invalid.Kind, invalid.Why}
	}
	return &Unusable{"UnsupportedPattern", err.Error()}
}
