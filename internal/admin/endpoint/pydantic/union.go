package pydantic

import "github.com/IOITI/wata/internal/pyjson"

// field is one of a message's fields: what it is called, and what its faults are.
type field struct {
	name  string
	check func(loc []string, value any) []Error
}

// Union is what str() of the fault says when a value is none of the four messages of JSON-RPC.
func Union(value any) string {
	version := field{"jsonrpc", func(loc []string, v any) []Error {
		if v == any("2.0") {
			return nil
		}
		return []Error{wrong(loc, "literal_error", "Input should be '2.0'", v)}
	}}
	text := func(loc []string, v any) []Error {
		if _, is := v.(string); is {
			return nil
		}
		return []Error{wrong(loc, "string_type", "Input should be a valid string", v)}
	}
	object := func(optional bool) func(loc []string, v any) []Error {
		return func(loc []string, v any) []Error {
			if _, is := v.(*pyjson.Object); is || optional && v == nil {
				return nil
			}
			return []Error{wrong(loc, "dict_type", "Input should be a valid dictionary", v)}
		}
	}
	whole := func(loc []string, v any) []Error {
		if Whole(v) {
			return nil
		}
		return []Error{wrong(loc, "int_type", "Input should be a valid integer", v)}
	}
	id := func(optional bool) func(loc []string, v any) []Error {
		return func(loc []string, v any) []Error {
			if _, is := v.(string); is || Whole(v) || optional && v == nil {
				return nil
			}
			kinds := []Error{wrong(append(loc[:len(loc):len(loc)], "int"), "int_type", "Input should be a valid integer", v)}
			return append(kinds, wrong(append(loc[:len(loc):len(loc)], "str"), "string_type", "Input should be a valid string", v))
		}
	}
	failure := func(loc []string, v any) []Error {
		o, is := v.(*pyjson.Object)
		if !is {
			return []Error{wrong(loc, "model_type", "Input should be a valid dictionary or instance of ErrorData", v)}
		}
		return checked(loc, o, []field{{"code", whole}, {"message", text}}, []string{"code", "message"})
	}
	models := []struct {
		name     string
		fields   []field
		required []string
	}{
		{"JSONRPCRequest", []field{version, {"id", id(false)}, {"method", text}, {"params", object(true)}}, []string{"jsonrpc", "id", "method"}},
		{"JSONRPCNotification", []field{version, {"method", text}, {"params", object(true)}}, []string{"jsonrpc", "method"}},
		{"JSONRPCResponse", []field{version, {"id", id(false)}, {"result", object(false)}}, []string{"jsonrpc", "id", "result"}},
		{"JSONRPCError", []field{version, {"id", id(true)}, {"error", failure}}, []string{"jsonrpc", "id", "error"}},
	}
	var errors []Error
	o, is := value.(*pyjson.Object)
	for _, model := range models {
		if !is {
			errors = append(errors, wrong([]string{model.name}, "model_type", "Input should be a valid dictionary or instance of "+model.name, value))
			continue
		}
		errors = append(errors, checked([]string{model.name}, o, model.fields, model.required)...)
	}
	return Text("union[JSONRPCRequest,JSONRPCNotification,JSONRPCResponse,JSONRPCError]", errors)
}

func checked(loc []string, o *pyjson.Object, fields []field, required []string) []Error {
	var errors []Error
	for _, one := range fields {
		at := append(loc[:len(loc):len(loc)], one.name)
		if !o.Has(one.name) {
			for _, name := range required {
				if name == one.name {
					errors = append(errors, missing(at, o))
				}
			}
			continue
		}
		errors = append(errors, one.check(at, o.Get(one.name))...)
	}
	return errors
}
