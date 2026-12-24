package claude

import (
	_ "embed"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
)

// shape.json is the fields of each model of Python's SDK that an answer is made of, in the order it writes them: an
// answer is kept and sent back as Python writes it, or the conversation loses its thinking. Each field is
// [name, type]: nil for any value, "float", a model's name, ["list", type], ["dict", type], or
// ["union", discriminator, {value: type}, type of any other value].
//
//go:embed shape.json
var shapeJSON []byte

// shape is the models of the SDK, read once from shape.json.
type shape map[string][]field

type field struct {
	name string
	of   any
}

func readShape() (shape, error) {
	read, err := pyjson.Unmarshal(shapeJSON)
	if err != nil {
		return nil, err
	}
	models, _ := read.(*pyjson.Object)
	made := shape{}
	for name, value := range models.All() {
		listed, _ := value.([]any)
		fields := make([]field, 0, len(listed))
		for _, one := range listed {
			pair, _ := one.([]any)
			named, _ := pair[0].(string)
			fields = append(fields, field{named, pair[1]})
		}
		made[name] = fields
	}
	return made, nil
}

// answer is model_dump(mode="json", by_alias=True, exclude_none=True) of the SDK's model of a value.
func (s shape) answer(of any, value any) any {
	switch t := of.(type) {
	case string:
		if t == "float" {
			if whole, is := pyjson.Whole(value); is {
				return float64(whole)
			}
			return plain(value)
		}
		switch v := value.(type) {
		case *pyjson.Object:
			return s.model(t, v)
		case []any:
			made := make([]any, len(v))
			for i, item := range v {
				made[i] = s.answer(t, item)
			}
			return made
		}
	case []any:
		switch t[0] {
		case "list":
			if v, is := value.([]any); is {
				made := make([]any, len(v))
				for i, item := range v {
					made[i] = s.answer(t[1], item)
				}
				return made
			}
		case "dict":
			if v, is := value.(*pyjson.Object); is {
				made := &pyjson.Object{}
				for name, item := range v.All() {
					made.Set(name, s.answer(t[1], item))
				}
				return made
			}
		case "union":
			if v, is := value.(*pyjson.Object); is {
				discriminator, _ := t[1].(string)
				variants, _ := t[2].(*pyjson.Object)
				if kind, is := v.Get(discriminator).(string); is && variants.Has(kind) {
					return s.answer(variants.Get(kind), v)
				}
			}
			return s.answer(t[3], value)
		}
	}
	return plain(value)
}

// model is one of the SDK's: its own fields first, in its order, then what it does not know; what is None is left out.
func (s shape) model(name string, value *pyjson.Object) *pyjson.Object {
	made := &pyjson.Object{}
	var names []string
	for _, one := range s[name] {
		names = append(names, one.name)
		if held := value.Get(one.name); held != nil {
			made.Set(one.name, s.answer(one.of, held))
		}
	}
	for extra, held := range value.All() {
		if held != nil && !slices.Contains(names, extra) {
			made.Set(extra, plain(held))
		}
	}
	return made
}

// plain is a value the SDK has no model of: kept with its None, a number JSON cannot say written null.
func plain(value any) any {
	switch v := value.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}
	case *pyjson.Object:
		made := &pyjson.Object{}
		for name, item := range v.All() {
			made.Set(name, plain(item))
		}
		return made
	case []any:
		made := make([]any, len(v))
		for i, item := range v {
			made[i] = plain(item)
		}
		return made
	}
	return value
}
