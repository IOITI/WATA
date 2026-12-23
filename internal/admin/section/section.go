// Package section reads a section of the configuration that the console checks whole: a key that is missing has its usual
// value, one of the wrong kind or out of its bounds is refused, and so is one that means nothing there.
package section

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Field is a key of a section, and where its value goes.
type Field struct {
	Name string

	kind kind
	read func(value any, given bool) (ok bool)
	want string // what the value must be, said when it is not
	give func() any
}

// kind orders the fields as they are checked.
type kind int

const (
	aChoice kind = iota
	aWhole
	aSwitch
	anAmount
)

// Choice is a text among some.
func Choice(name string, into *string, usual string, among []string) Field {
	return Field{name, aChoice, func(value any, given bool) bool {
		*into = usual
		if given {
			*into, _ = value.(string)
		}
		return slices.Contains(among, *into)
	}, "one of " + strings.Join(among, ", "), func() any { return *into }}
}

// Whole is a whole number between two others.
func Whole(name string, into *int, usual, least, most int) Field {
	return Field{name, aWhole, func(value any, given bool) bool {
		*into = usual
		if !given {
			return true
		}
		number, is := pyjson.Whole(value)
		*into = int(number)
		return is && least <= *into && *into <= most
	}, fmt.Sprintf("a whole number from %d to %d", least, most), func() any { return *into }}
}

// Switch is on or off.
func Switch(name string, into *bool, usual bool) Field {
	return Field{name, aSwitch, func(value any, given bool) bool {
		*into = usual
		if !given {
			return true
		}
		on, is := value.(bool)
		*into = on
		return is
	}, "true or false", func() any { return *into }}
}

// Amount is a number between two others, whole or not.
func Amount(name string, into *float64, usual, least, most float64) Field {
	return Field{name, anAmount, func(value any, given bool) bool {
		*into = usual
		if !given {
			return true
		}
		number, is := pyjson.Number(value)
		*into = number
		return is && least <= number && number <= most
	}, "an amount from " + pynum.General(least, 6) + " to " + pynum.General(most, 6), func() any { return *into }}
}

// Read reads the fields of the section at a path. Its error is the first thing wrong there.
func Read(path string, given any, fields []Field) error {
	section, is := given.(*pyjson.Object)
	if !is && given != nil {
		return fmt.Errorf("Config field '%s' must be an object", path) //nolint:staticcheck // the sentence of the Python
	}
	var unknown []string
	for name := range section.Keys() {
		if !slices.ContainsFunc(fields, func(field Field) bool { return field.Name == name }) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return errors.New("Unknown field(s) in '" + path + "': " + strings.Join(unknown, ", ")) //nolint:staticcheck // the sentence of the Python
	}
	// The section's own switch first, then kind by kind.
	place := func(field Field) int {
		if field.Name == "enabled" {
			return -1
		}
		return int(field.kind)
	}
	for _, field := range slices.SortedStableFunc(slices.Values(fields), func(a, b Field) int { return place(a) - place(b) }) {
		if !field.read(section.Get(field.Name), section.Has(field.Name)) {
			return fmt.Errorf("Config field '%s.%s' must be %s", path, field.Name, field.want) //nolint:staticcheck // the sentence of the Python
		}
	}
	return nil
}

// Object is the section whole, every field with its value.
func Object(fields []Field) *pyjson.Object {
	object := &pyjson.Object{}
	for _, field := range fields {
		object.Set(field.Name, field.give())
	}
	return object
}
