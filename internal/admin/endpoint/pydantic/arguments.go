package pydantic

import (
	"strconv"

	"github.com/IOITI/wata/internal/pyjson"
)

// Arguments validates a tool's arguments by the schema the tool shows. It gives them converted, every one the schema names
// in its order (one left out is its default), or what is wrong, every fault, field after field. An argument the schema has
// not is left aside. A day is given as its text, YYYY-MM-DD.
func Arguments(schema, given *pyjson.Object) (*pyjson.Object, []Error) {
	properties := schema.In("properties")
	required := map[string]bool{}
	for _, name := range schema.List("required") {
		if text, is := name.(string); is {
			required[text] = true
		}
	}
	taken := pyjson.Obj()
	var errors []Error
	for name, described := range properties.All() {
		property, _ := described.(*pyjson.Object)
		if !given.Has(name) {
			if required[name] {
				errors = append(errors, missing([]string{name}, parsed(properties, given)))
				continue
			}
			taken.Set(name, property.Get("default"))
			continue
		}
		value := given.Get(name)
		if !plainText(property) {
			value = unwrapped(value)
		}
		converted, wrong := convert([]string{name}, property, value)
		errors = append(errors, wrong...)
		taken.Set(name, converted)
	}
	if errors != nil {
		return nil, errors
	}
	return taken, nil
}

func plainText(property *pyjson.Object) bool {
	return property.Text("type") == "string" && !property.Has("format")
}

// unwrapped is what the SDK does with a text where something else is asked: a list or an object written as JSON inside a
// text is read from it.
func unwrapped(value any) any {
	text, is := value.(string)
	if !is {
		return value
	}
	read, err := pyjson.UnmarshalString(text)
	if err != nil {
		return value
	}
	switch read.(type) {
	case nil, *pyjson.Object, []any:
		return read
	}
	return value
}

// parsed is the arguments as the validation sees them: what a missing field's fault shows.
func parsed(properties, given *pyjson.Object) *pyjson.Object {
	seen := pyjson.Obj()
	for name, value := range given.All() {
		if property, is := properties.Get(name).(*pyjson.Object); is && !plainText(property) {
			value = unwrapped(value)
		}
		seen.Set(name, value)
	}
	return seen
}

func convert(loc []string, property *pyjson.Object, value any) (any, []Error) {
	if either := property.Objects("anyOf"); either != nil { // something, or nothing
		if value == nil {
			return nil, nil
		}
		return convert(loc, either[0], value)
	}
	one := func(converted any, e *Error) (any, []Error) {
		if e != nil {
			return nil, []Error{*e}
		}
		return converted, nil
	}
	switch property.Text("type") {
	case "string":
		if property.Text("format") == "date" {
			day, e := Date(loc, value)
			return one(day, e)
		}
		if text, is := value.(string); is {
			return text, nil
		}
		return nil, []Error{wrong(loc, "string_type", "Input should be a valid string", value)}
	case "integer":
		n, e := Int(loc, value)
		return one(n, e)
	case "number":
		x, e := Float(loc, value)
		return one(x, e)
	case "boolean":
		yes, e := Bool(loc, value)
		return one(yes, e)
	case "object":
		if o, is := value.(*pyjson.Object); is {
			return o, nil
		}
		return nil, []Error{wrong(loc, "dict_type", "Input should be a valid dictionary", value)}
	case "array":
		list, is := value.([]any)
		if !is {
			return nil, []Error{wrong(loc, "list_type", "Input should be a valid list", value)}
		}
		items := property.In("items")
		converted := make([]any, len(list))
		var errors []Error
		for i, member := range list {
			made, wrong := convert(append(loc[:len(loc):len(loc)], strconv.Itoa(i)), items, member)
			converted[i] = made
			errors = append(errors, wrong...)
		}
		return converted, errors
	}
	return value, nil
}
