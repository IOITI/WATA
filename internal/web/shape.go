package web

import (
	"fmt"
	"mime/multipart"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// A route's struct says where each of its fields is found:
//
//	path:"name"    in the path
//	query:"name"   in the query; a slice takes it as many times as it is given
//	body:"json"    the body: a struct, or a *pyjson.Object for one of any shape
//	form:"name"    in a form, for a *multipart.FileHeader
//
// and a struct of the body names its own fields with json:"name". A field that is a pointer need not be there, and takes
// a null; so need not one with a default:"…". The others must be. What a field takes is its type's: a string, an int64, a
// float64, a bool, a pytime.Date, a slice, a struct, a *pyjson.Object, whose values may be held to one kind by
// values:"string" or values:"integer", or an any, for a bool, a number or a text. A field of type Given is told which of
// the others were there. The fields of a struct embedded without a tag are the route's own, as those of a period of days
// that several take.
//
// The bounds are pydantic's: min_length and max_length (of a text or of a slice), ge, gt, le, pattern, oneof (words, with
// spaces between).
type kind int

const (
	aText kind = iota
	aWhole
	aNumber
	aFlag
	aDay
	aPlain // a bool, a number or a text
	aList
	anObject
	aRecord
	aFile
)

// Given names the fields of a body that were there, whatever their value.
type Given map[string]bool

type shape struct {
	kind   kind
	null   bool // a null is taken, and nothing at all
	bounds bounds
	of     *shape  // the items of a list, the values of an object; nil for values of any kind
	fields []field // of a record
	given  int     // the place of its Given, -1 without
	typed  reflect.Type
}

type bounds struct {
	least, most *int // characters of a text, items of a list
	ge, gt, le  *float64
	pattern     *regexp.Regexp
	oneOf       []string
}

type field struct {
	in       string // path, query, body, form; json in a record
	name     string
	place    []int // as reflect.Value.FieldByIndex takes it
	shape    *shape
	required bool
	fallback reflect.Value
	empty    bool // the fallback is not described
}

var (
	dayType    = reflect.TypeFor[pytime.Date]()
	objectType = reflect.TypeFor[*pyjson.Object]()
	fileType   = reflect.TypeFor[*multipart.FileHeader]()
	givenType  = reflect.TypeFor[Given]()
	plainType  = reflect.TypeFor[any]()
)

// shapeOf reads a route's struct. A tag that means nothing is a mistake of the code, and stops it at its start.
func shapeOf[In any](path string) *shape {
	return recordOf(reflect.TypeFor[In](), path)
}

func recordOf(typed reflect.Type, path string) *shape {
	if typed.Kind() != reflect.Struct {
		panic(fmt.Sprintf("web: %s takes a %s, not a struct", path, typed))
	}
	record := &shape{kind: aRecord, given: -1, typed: typed}
	for i := range typed.NumField() {
		one := typed.Field(i)
		if one.Type == givenType {
			record.given = i
			continue
		}
		read := field{place: []int{i}}
		for _, in := range []string{"path", "query", "body", "form", "json"} {
			if name, is := one.Tag.Lookup(in); is {
				read.in, read.name = in, name
			}
		}
		if read.in == "" && one.Anonymous {
			for _, shared := range recordOf(one.Type, path).fields {
				shared.place = append([]int{i}, shared.place...)
				record.fields = append(record.fields, shared)
			}
			continue
		}
		if read.in == "" {
			panic(fmt.Sprintf("web: %s: nothing says where %s.%s is", path, typed, one.Name))
		}
		read.shape = shapeOfField(one.Type, one.Tag, path)
		text, has := one.Tag.Lookup("default")
		_, read.empty = one.Tag.Lookup("empty")
		read.required = !read.shape.null && !has && !read.empty
		if has || read.empty {
			read.fallback = fallback(read.shape, one.Type, text, path)
		}
		record.fields = append(record.fields, read)
	}
	return record
}

func shapeOfField(typed reflect.Type, tag reflect.StructTag, path string) *shape {
	s := &shape{given: -1, typed: typed, bounds: boundsOf(tag, path)}
	if typed.Kind() == reflect.Pointer && typed != objectType && typed != fileType {
		inner := shapeOfField(typed.Elem(), tag, path)
		inner.null = true
		return inner
	}
	switch {
	case typed == dayType:
		s.kind = aDay
	case typed == plainType:
		s.kind = aPlain
	case typed == fileType:
		s.kind = aFile
	case typed == objectType:
		s.kind = anObject
		_, s.null = tag.Lookup("optional")
		switch values := tag.Get("values"); values {
		case "":
		case "string":
			s.of = &shape{kind: aText, given: -1}
		case "integer":
			s.of = &shape{kind: aWhole, given: -1}
		default:
			panic(fmt.Sprintf("web: %s: an object holds no %s", path, values))
		}
	case typed.Kind() == reflect.String:
		s.kind = aText
	case typed.Kind() == reflect.Int64:
		s.kind = aWhole
	case typed.Kind() == reflect.Float64:
		s.kind = aNumber
	case typed.Kind() == reflect.Bool:
		s.kind = aFlag
	case typed.Kind() == reflect.Slice:
		s.kind = aList
		s.of = shapeOfField(typed.Elem(), "", path)
	case typed.Kind() == reflect.Struct:
		record := recordOf(typed, path)
		s.kind, s.fields, s.given = aRecord, record.fields, record.given
	default:
		panic(fmt.Sprintf("web: %s cannot read a %s", path, typed))
	}
	return s
}

func boundsOf(tag reflect.StructTag, path string) bounds {
	var b bounds
	number := func(name string) *float64 {
		text, is := tag.Lookup(name)
		if !is {
			return nil
		}
		x, err := strconv.ParseFloat(text, 64)
		if err != nil {
			panic(fmt.Sprintf("web: %s: %s is no bound", path, text))
		}
		return &x
	}
	length := func(name string) *int {
		x := number(name)
		if x == nil {
			return nil
		}
		whole := int(*x)
		return &whole
	}
	b.least, b.most = length("min_length"), length("max_length")
	b.ge, b.gt, b.le = number("ge"), number("gt"), number("le")
	if text, is := tag.Lookup("pattern"); is {
		b.pattern = regexp.MustCompile(text)
	}
	b.oneOf = strings.Fields(tag.Get("oneof"))
	return b
}

// fallback is the value of a field that is not there.
func fallback(s *shape, typed reflect.Type, text, path string) reflect.Value {
	into := reflect.New(typed).Elem()
	if s.kind == aList || s.kind == anObject {
		if s.kind == aList {
			into.Set(reflect.MakeSlice(typed, 0, 0))
		} else {
			into.Set(reflect.ValueOf(&pyjson.Object{}))
		}
		return into
	}
	var wrong faults
	s.read(text, into, nil, &wrong)
	if len(wrong) > 0 {
		panic(fmt.Sprintf("web: %s: %q is no value of a %s", path, text, typed))
	}
	return into
}
