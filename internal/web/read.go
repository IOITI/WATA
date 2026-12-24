package web

import (
	"errors"
	"io"
	"math"
	"math/big"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// formMemory is how much of a form is kept in memory; the rest of its files goes to the disk meanwhile.
const formMemory = 8 << 20

// faults are what is wrong with a request, each part said as pydantic says it.
type faults []*pyjson.Object

// place is where a value is in a request.
type place struct {
	within *place
	key    any
}

func (p *place) in(key any) *place { return &place{p, key} }

func (p *place) path() []any {
	var path []any
	for ; p != nil; p = p.within {
		path = append(path, p.key)
	}
	slices.Reverse(path)
	return path
}

func (f *faults) add(kind string, at *place, said string, input any, more ...any) {
	fault := pyjson.Obj("type", kind, "loc", at.path(), "msg", said, "input", input)
	if len(more) > 0 {
		fault.Set("ctx", pyjson.Obj(more...))
	}
	*f = append(*f, fault)
}

func (f *faults) missing(at *place, input any) { f.add("missing", at, "Field required", input) }

// asError is the refusal of a request with faults.
func (f faults) asError() error {
	if len(f) == 0 {
		return nil
	}
	return &Refusal{Status: http.StatusUnprocessableEntity, Detail: []*pyjson.Object(f)}
}

// request fills a route's struct from a request: its path, its query, then its body.
func (s *shape) request(r *http.Request, named map[string]string, in any) error {
	into := reflect.ValueOf(in).Elem()
	var body any
	for i := range s.fields {
		if s.fields[i].in == "body" {
			var err error
			if body, err = bodyOf(r); err != nil {
				return err
			}
		}
	}
	var wrong faults
	query := queryOf(r.URL.RawQuery)
	for _, in := range []string{"path", "query", "body", "form"} {
		for i := range s.fields {
			one := &s.fields[i]
			if one.in != in {
				continue
			}
			at := (*place)(nil).in(in)
			to := into.FieldByIndex(one.place)
			switch in {
			case "path":
				one.take(named[one.name], true, to, at.in(one.name), nil, &wrong)
			case "query":
				value, there := asked(query, one)
				one.take(value, there, to, at.in(one.name), nil, &wrong)
			case "body":
				one.take(body, body != nil, to, at, nil, &wrong)
			case "form":
				readFile(r, one, to, (*place)(nil).in("body").in(one.name), &wrong)
			}
		}
	}
	return wrong.asError()
}

// queryOf reads a query as Starlette does. A % that escapes nothing is a %, and what is no letter of ASCII is as many
// letters as it has bytes: an address is one of Latin-1 until its escapes are read.
func queryOf(raw string) url.Values {
	values := url.Values{}
	for pair := range strings.SplitSeq(raw, "&") {
		if pair == "" {
			continue
		}
		name, value, _ := strings.Cut(strings.ReplaceAll(latin1(pair), "+", " "), "=")
		values.Add(pytext.Unquote(name), pytext.Unquote(value))
	}
	return values
}

// Header is a header as Python's services read it: the first of its name, each of its bytes a letter of Latin-1.
func Header(r *http.Request, name string) (value string, sent bool) {
	if sent := r.Header.Values(name); len(sent) > 0 {
		return latin1(sent[0]), true
	}
	return "", false
}

func latin1(raw string) string {
	letters := make([]rune, len(raw))
	for i := range len(raw) {
		letters[i] = rune(raw[i])
	}
	return string(letters)
}

// asked is what a query gives a field: the last of its values, or all of them for a list.
func asked(query url.Values, one *field) (value any, there bool) {
	values := query[one.name]
	if len(values) == 0 {
		return nil, false
	}
	if one.shape.kind != aList {
		return values[len(values)-1], true
	}
	all := make([]any, len(values))
	for i, text := range values {
		all[i] = text
	}
	return all, true
}

// take gives a field what the request has for it, or what it is without.
func (one *field) take(value any, there bool, into reflect.Value, at *place, within any, wrong *faults) {
	switch {
	case there:
		one.shape.read(value, into, at, wrong)
	case one.required:
		wrong.missing(at, within)
	case one.fallback.IsValid():
		into.Set(one.fallback)
	}
}

// bodyOf is the JSON a request brings, nil without any. A body that is said to be anything else is kept as its text.
func bodyOf(r *http.Request) (any, error) {
	data, err := io.ReadAll(r.Body)
	if long, is := errors.AsType[*http.MaxBytesError](err); is {
		return nil, Refuse(http.StatusRequestEntityTooLarge, "Too much was sent: "+strconv.FormatInt(long.Limit, 10)+" bytes at most")
	}
	if err != nil {
		return nil, Refuse(http.StatusBadRequest, "There was an error parsing the body")
	}
	if len(data) == 0 {
		return nil, nil
	}
	if !saysJSON(r.Header.Get("Content-Type")) {
		return string(data), nil
	}
	value, err := pyjson.Unmarshal(data)
	if wrong, is := errors.AsType[*pyjson.SyntaxError](err); is {
		var f faults
		f.add("json_invalid", (*place)(nil).in("body").in(wrong.Char), "JSON decode error", &pyjson.Object{}, "error", wrong.Message)
		return nil, f.asError()
	}
	if err != nil {
		return nil, Refuse(http.StatusBadRequest, "There was an error parsing the body")
	}
	return value, nil
}

func saysJSON(said string) bool {
	kind, _, _ := mime.ParseMediaType(said)
	sub, is := strings.CutPrefix(kind, "application/")
	return is && (sub == "json" || strings.HasSuffix(sub, "+json"))
}

func readFile(r *http.Request, one *field, into reflect.Value, at *place, wrong *faults) {
	// What is no form has no file in it: nothing else is made of that.
	_ = r.ParseMultipartForm(formMemory)
	if r.MultipartForm != nil {
		if files := r.MultipartForm.File[one.name]; len(files) > 0 {
			into.Set(reflect.ValueOf(files[len(files)-1]))
			return
		}
	}
	if given := r.PostForm[one.name]; len(given) > 0 && given[len(given)-1] != "" {
		wrong.add("value_error", at, "Value error, Expected UploadFile, received: <class 'str'>", given[len(given)-1], "error", &pyjson.Object{})
		return
	}
	wrong.missing(at, nil)
}

// ── values ──

// read puts a value into a field of its type, or says what is wrong with it.
func (s *shape) read(value any, into reflect.Value, at *place, wrong *faults) {
	if s.null {
		if value == nil {
			return
		}
		if into.Kind() == reflect.Pointer && into.Type() != objectType {
			made := reflect.New(into.Type().Elem())
			before := len(*wrong)
			if s.fill(value, made.Elem(), at, wrong); len(*wrong) == before {
				into.Set(made)
			}
			return
		}
	}
	s.fill(value, into, at, wrong)
}

func (s *shape) fill(value any, into reflect.Value, at *place, wrong *faults) {
	switch s.kind {
	case aText:
		if text, ok := s.text(value, at, wrong); ok {
			into.SetString(text)
		}
	case aWhole:
		if whole, ok := s.whole(value, at, wrong); ok {
			into.SetInt(whole)
		}
	case aNumber:
		if x, ok := s.number(value, at, wrong); ok {
			into.SetFloat(x)
		}
	case aFlag:
		if flag, ok := flag(value, at, wrong); ok {
			into.SetBool(flag)
		}
	case aDay:
		if day, ok := day(value, at, wrong); ok {
			into.Set(reflect.ValueOf(day))
		}
	case aPlain:
		if plain(value, at, wrong) {
			into.Set(reflect.ValueOf(value))
		}
	case aList:
		s.list(value, into, at, wrong)
	case anObject:
		if object := s.object(value, at, wrong); object != nil {
			into.Set(reflect.ValueOf(object))
		}
	case aRecord:
		s.record(value, into, at, wrong)
	}
}

func (s *shape) record(value any, into reflect.Value, at *place, wrong *faults) {
	object, is := value.(*pyjson.Object)
	if !is {
		wrong.add("model_attributes_type", at, "Input should be a valid dictionary or object to extract fields from", value)
		return
	}
	for i := range s.fields {
		one := &s.fields[i]
		one.take(object.Get(one.name), object.Has(one.name), into.FieldByIndex(one.place), at.in(one.name), object, wrong)
	}
	if s.given >= 0 {
		given := Given{}
		for i := range s.fields {
			if object.Has(s.fields[i].name) {
				given[s.fields[i].name] = true
			}
		}
		into.Field(s.given).Set(reflect.ValueOf(given))
	}
}

func (s *shape) list(value any, into reflect.Value, at *place, wrong *faults) {
	items, is := value.([]any)
	if !is {
		wrong.add("list_type", at, "Input should be a valid list", value)
		return
	}
	if most := s.bounds.most; most != nil && len(items) > *most {
		wrong.add("too_long", at, "List should have at most "+counted(*most, "item")+" after validation, not "+strconv.Itoa(len(items)), value,
			"field_type", "List", "max_length", *most, "actual_length", len(items))
		return
	}
	made := reflect.MakeSlice(into.Type(), len(items), len(items))
	before := len(*wrong)
	for i, item := range items {
		s.of.read(item, made.Index(i), at.in(i), wrong)
	}
	if len(*wrong) > before {
		return
	}
	if least := s.bounds.least; least != nil && len(items) < *least {
		wrong.add("too_short", at, "List should have at least "+counted(*least, "item")+" after validation, not "+strconv.Itoa(len(items)), value,
			"field_type", "List", "min_length", *least, "actual_length", len(items))
		return
	}
	into.Set(made)
}

func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

func (s *shape) object(value any, at *place, wrong *faults) *pyjson.Object {
	object, is := value.(*pyjson.Object)
	if !is {
		wrong.add("dict_type", at, "Input should be a valid dictionary", value)
		return nil
	}
	if s.of == nil {
		return object
	}
	read, before := &pyjson.Object{}, len(*wrong)
	for key, one := range object.All() {
		if s.of.kind == aText {
			text, _ := s.of.text(one, at.in(key), wrong)
			read.Set(key, text)
		} else {
			whole, _ := s.of.whole(one, at.in(key), wrong)
			read.Set(key, whole)
		}
	}
	if len(*wrong) > before {
		return nil
	}
	return read
}

func (s *shape) text(value any, at *place, wrong *faults) (string, bool) {
	text, is := value.(string)
	if len(s.bounds.oneOf) > 0 {
		if !is || !slices.Contains(s.bounds.oneOf, text) {
			expected := either(s.bounds.oneOf)
			wrong.add("literal_error", at, "Input should be "+expected, value, "expected", expected)
			return "", false
		}
		return text, true
	}
	if !is {
		wrong.add("string_type", at, "Input should be a valid string", value)
		return "", false
	}
	if least := s.bounds.least; least != nil && pytext.Len(text) < *least {
		wrong.add("string_too_short", at, "String should have at least "+counted(*least, "character"), value, "min_length", *least)
		return "", false
	}
	if most := s.bounds.most; most != nil && len(text) > *most && pytext.Len(text) > *most {
		wrong.add("string_too_long", at, "String should have at most "+counted(*most, "character"), value, "max_length", *most)
		return "", false
	}
	if pattern := s.bounds.pattern; pattern != nil && !pattern.MatchString(text) {
		wrong.add("string_pattern_mismatch", at, "String should match pattern '"+pattern.String()+"'", value, "pattern", pattern.String())
		return "", false
	}
	return text, true
}

// either is 'a', 'b' or 'c'.
func either(words []string) string {
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = pytext.Repr(word)
	}
	last := len(quoted) - 1
	if last == 0 {
		return quoted[0]
	}
	return strings.Join(quoted[:last], ", ") + " or " + quoted[last]
}

func (s *shape) whole(value any, at *place, wrong *faults) (int64, bool) {
	var x int64
	switch value := value.(type) {
	case int64:
		x = value
	case *big.Int:
		// Past what the machine counts in: as far as it goes, once held to the bounds as it is.
		if x = math.MaxInt64; value.Sign() < 0 {
			x = math.MinInt64
		}
	case bool:
		if value {
			x = 1
		}
	case float64:
		switch {
		case math.IsInf(value, 0) || math.IsNaN(value):
			wrong.add("finite_number", at, "Input should be a finite number", value)
			return 0, false
		case value != math.Trunc(value):
			wrong.add("int_from_float", at, "Input should be a valid integer, got a number with a fractional part", value)
			return 0, false
		case math.Abs(value) >= 1<<63:
			wrong.add("int_parsing_size", at, "Unable to parse input string as an integer, exceeded maximum size", value)
			return 0, false
		}
		x = int64(value)
	case string:
		read, ok := wholeOf(value)
		if !ok {
			wrong.add("int_parsing", at, "Input should be a valid integer, unable to parse string as an integer", value)
			return 0, false
		}
		x = read
	default:
		wrong.add("int_type", at, "Input should be a valid integer", value)
		return 0, false
	}
	return x, s.within(float64(x), value, at, wrong)
}

// within holds a number to its bounds, which are said as they were given.
func (s *shape) within(x float64, value any, at *place, wrong *faults) bool {
	for _, bound := range []struct {
		kind, said, name string
		at               *float64
		holds            func(x, bound float64) bool
	}{
		{"less_than_equal", "less than or equal to ", "le", s.bounds.le, func(x, bound float64) bool { return x <= bound }},
		{"greater_than_equal", "greater than or equal to ", "ge", s.bounds.ge, func(x, bound float64) bool { return x >= bound }},
		{"greater_than", "greater than ", "gt", s.bounds.gt, func(x, bound float64) bool { return x > bound }},
	} {
		if bound.at == nil || bound.holds(x, *bound.at) {
			continue
		}
		var named any = *bound.at
		if s.kind == aWhole {
			named = int64(*bound.at)
		}
		wrong.add(bound.kind, at, "Input should be "+bound.said+strconv.FormatFloat(*bound.at, 'f', -1, 64), value, bound.name, named)
		return false
	}
	return true
}

// wholeOf reads a whole number written in any of the ways pydantic takes: blanks around it, a sign, noughts before it,
// low lines between its figures, a point and noughts after it.
func wholeOf(text string) (int64, bool) {
	text = strings.TrimSpace(text)
	digits, negative := text, false
	if rest, is := strings.CutPrefix(text, "-"); is {
		digits, negative = rest, true
	} else if rest, is := strings.CutPrefix(text, "+"); is {
		digits = rest
	}
	if before, after, pointed := strings.Cut(digits, "."); pointed {
		if strings.Trim(after, "0") != "" || after == "" {
			return 0, false
		}
		digits = before
	}
	digits, ok := unspaced(digits)
	if !ok || digits == "" {
		return 0, false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	if negative {
		digits = "-" + digits
	}
	x, err := strconv.ParseInt(digits, 10, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	return x, true
}

// unspaced takes away the low lines between figures; false when one is anywhere else.
func unspaced(digits string) (string, bool) {
	if !strings.Contains(digits, "_") {
		return digits, true
	}
	if strings.HasPrefix(digits, "_") || strings.HasSuffix(digits, "_") || strings.Contains(digits, "__") {
		return "", false
	}
	return strings.ReplaceAll(digits, "_", ""), true
}

func (s *shape) number(value any, at *place, wrong *faults) (float64, bool) {
	var x float64
	switch value := value.(type) {
	case int64:
		x = float64(value)
	case *big.Int:
		x, _ = new(big.Float).SetInt(value).Float64()
	case float64:
		x = value
	case bool:
		if value {
			x = 1
		}
	case string:
		digits, ok := unspaced(strings.TrimSpace(value))
		read, err := strconv.ParseFloat(digits, 64)
		if !ok || err != nil && !errors.Is(err, strconv.ErrRange) || strings.ContainsAny(digits, "xXpP") {
			wrong.add("float_parsing", at, "Input should be a valid number, unable to parse string as a number", value)
			return 0, false
		}
		x = read
	default:
		wrong.add("float_type", at, "Input should be a valid number", value)
		return 0, false
	}
	return x, s.within(x, value, at, wrong)
}

func flag(value any, at *place, wrong *faults) (is, ok bool) {
	switch value := value.(type) {
	case bool:
		return value, true
	case string:
		switch strings.ToLower(value) {
		case "0", "off", "f", "false", "n", "no":
			return false, true
		case "1", "on", "t", "true", "y", "yes":
			return true, true
		}
	case int64:
		if value == 0 || value == 1 {
			return value == 1, true
		}
	case float64:
		if value == 0 || value == 1 {
			return value == 1, true
		}
		if value != math.Trunc(value) || math.Abs(value) >= 1<<63 {
			wrong.add("bool_type", at, "Input should be a valid boolean", value)
			return false, false
		}
	default:
		wrong.add("bool_type", at, "Input should be a valid boolean", value)
		return false, false
	}
	wrong.add("bool_parsing", at, "Input should be a valid boolean, unable to interpret input", value)
	return false, false
}

// plain takes a bool, a number or a text as it is.
func plain(value any, at *place, wrong *faults) bool {
	switch value.(type) {
	case bool, int64, *big.Int, float64, string:
		return true
	}
	wrong.add("bool_type", at.in("bool"), "Input should be a valid boolean", value)
	wrong.add("int_type", at.in("int"), "Input should be a valid integer", value)
	wrong.add("float_type", at.in("float"), "Input should be a valid number", value)
	wrong.add("string_type", at.in("str"), "Input should be a valid string", value)
	return false
}
