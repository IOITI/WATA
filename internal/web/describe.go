package web

import (
	"strconv"

	"github.com/IOITI/wata/internal/pyjson"
)

// Described is what each route takes, as FastAPI's OpenAPI document says it: how the tests hold the routes of a service
// to the Python's. Routes mounted as a whole are not in it.
func (s *Server) Described() []*pyjson.Object {
	var all []*pyjson.Object
	for _, one := range s.routes {
		if one.takes == nil {
			continue
		}
		takes, body := []*pyjson.Object{}, any(nil)
		for _, in := range []string{"path", "query"} {
			for i := range one.takes.fields {
				if field := &one.takes.fields[i]; field.in == in {
					takes = append(takes, pyjson.Obj("in", in, "name", field.name, "required", field.required, "schema", field.described()))
				}
			}
		}
		for i := range one.takes.fields {
			switch field := &one.takes.fields[i]; field.in {
			case "body":
				body = pyjson.Obj("required", field.required, "type", "application/json", "schema", field.described())
			case "form":
				file := pyjson.Obj("type", "string", "contentMediaType", "application/octet-stream")
				body = pyjson.Obj("required", true, "type", "multipart/form-data", "schema", pyjson.Obj(
					"type", "object", "required", []string{field.name}, "properties", pyjson.Obj(field.name, file),
				))
			}
		}
		all = append(all, pyjson.Obj("method", one.method, "path", one.path, "status", one.status, "takes", takes, "body", body))
	}
	return all
}

func (one *field) described() *pyjson.Object {
	said := one.shape.described()
	if one.shape.null {
		said = pyjson.Obj("anyOf", []*pyjson.Object{said, pyjson.Obj("type", "null")})
	}
	if one.fallback.IsValid() && !one.empty {
		said.Set("default", one.fallback.Interface())
		if one.shape.kind == aList {
			said.Set("default", []string{})
		}
	}
	return said
}

func (s *shape) described() *pyjson.Object {
	var said *pyjson.Object
	switch s.kind {
	case aText:
		said = pyjson.Obj("type", "string")
	case aWhole:
		said = pyjson.Obj("type", "integer")
	case aNumber:
		said = pyjson.Obj("type", "number")
	case aFlag:
		said = pyjson.Obj("type", "boolean")
	case aDay:
		said = pyjson.Obj("type", "string", "format", "date")
	case aPlain:
		var kinds []*pyjson.Object
		for _, name := range []string{"boolean", "integer", "number", "string"} {
			kinds = append(kinds, pyjson.Obj("type", name))
		}
		return pyjson.Obj("anyOf", kinds)
	case aList:
		said = pyjson.Obj("type", "array", "items", s.of.described())
	case anObject:
		said = pyjson.Obj("type", "object", "additionalProperties", true)
		if s.of != nil {
			said.Set("additionalProperties", s.of.described())
		}
	case aRecord:
		return s.members()
	}
	s.bounds.addTo(said, s.kind == aList)
	return said
}

func (s *shape) members() *pyjson.Object {
	properties := &pyjson.Object{}
	var required []string
	for i := range s.fields {
		one := &s.fields[i]
		properties.Set(one.name, one.described())
		if one.required {
			required = append(required, one.name)
		}
	}
	said := pyjson.Obj("type", "object", "properties", properties)
	if len(required) > 0 {
		said.Set("required", required)
	}
	return said
}

func (b *bounds) addTo(said *pyjson.Object, list bool) {
	least, most := "minLength", "maxLength"
	if list {
		least, most = "minItems", "maxItems"
	}
	if b.least != nil {
		said.Set(least, *b.least)
	}
	if b.most != nil {
		said.Set(most, *b.most)
	}
	for _, one := range []struct {
		name string
		at   *float64
	}{{"minimum", b.ge}, {"exclusiveMinimum", b.gt}, {"maximum", b.le}} {
		if one.at == nil {
			continue
		}
		if whole, err := strconv.ParseInt(strconv.FormatFloat(*one.at, 'f', -1, 64), 10, 64); err == nil {
			said.Set(one.name, whole)
		} else {
			said.Set(one.name, *one.at)
		}
	}
	if b.pattern != nil {
		said.Set("pattern", b.pattern.String())
	}
	switch len(b.oneOf) {
	case 0:
	case 1:
		said.Set("const", b.oneOf[0])
	default:
		said.Set("enum", b.oneOf)
	}
}
