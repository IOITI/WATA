package pyjson

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SyntaxError is Python's json.JSONDecodeError, in its words. Its places are counted in characters, not in bytes.
type SyntaxError struct {
	Message            string
	Line, Column, Char int
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("%s: line %d column %d (char %d)", e.Message, e.Line, e.Column, e.Char)
}

// Kind is its name in Python, which WATA's messages say before its words.
func (e *SyntaxError) Kind() string { return "JSONDecodeError" }

// ErrTooDeep is the refusal of a document whose arrays and objects hold one another too far down, where Python raises
// RecursionError.
var ErrTooDeep = errors.New("maximum recursion depth exceeded while decoding a JSON document")

const deepest = 10_000

// Unmarshal reads one JSON document as json.loads does, NaN and Infinity included. What it gives is nil, a bool, a
// string, an int64 (a *big.Int past it), a float64, a []any or an *Object: 7 and 7.0 stay two kinds of number, as they
// are in Python. The text must be UTF-8, with or without its mark at the start.
func Unmarshal(data []byte) (any, error) {
	return UnmarshalString(strings.TrimPrefix(string(data), "\ufeff"))
}

// UnmarshalString is Unmarshal of a text, whose UTF-8 mark is refused, as Python refuses it.
func UnmarshalString(text string) (any, error) {
	if !utf8.ValidString(text) {
		return nil, errors.New("the document is not UTF-8")
	}
	d := decoder{text: text}
	if strings.HasPrefix(text, "\ufeff") {
		return nil, d.wrong("Unexpected UTF-8 BOM (decode using utf-8-sig)", 0)
	}
	value, end, err := d.value(d.blank(0), 0)
	if err != nil {
		return nil, err
	}
	if end = d.blank(end); end != len(text) {
		return nil, d.wrong("Extra data", end)
	}
	return value, nil
}

// decoder reads a document as CPython's _json.c does, whose errors name the places it stops at.
type decoder struct {
	text string
	keys map[string]string // each key once, however many objects have it
}

func (d *decoder) wrong(message string, at int) error {
	before := d.text[:at]
	line := strings.LastIndexByte(before, '\n')
	return &SyntaxError{
		Message: message,
		Line:    strings.Count(before, "\n") + 1,
		Column:  utf8.RuneCountInString(before[line+1:]) + 1,
		Char:    utf8.RuneCountInString(before),
	}
}

func (d *decoder) blank(at int) int {
	for at < len(d.text) {
		switch d.text[at] {
		case ' ', '\t', '\n', '\r':
			at++
		default:
			return at
		}
	}
	return at
}

func (d *decoder) is(at int, c byte) bool { return at < len(d.text) && d.text[at] == c }

func (d *decoder) value(at, depth int) (any, int, error) {
	if at >= len(d.text) {
		return nil, 0, d.wrong("Expecting value", at)
	}
	if depth > deepest {
		return nil, 0, ErrTooDeep
	}
	switch d.text[at] {
	case '"':
		text, end, err := d.string(at + 1)
		return text, end, err
	case '{':
		return d.object(at+1, depth+1)
	case '[':
		return d.array(at+1, depth+1)
	}
	for _, word := range words {
		if strings.HasPrefix(d.text[at:], word.text) {
			return word.value, at + len(word.text), nil
		}
	}
	return d.number(at)
}

var words = []struct {
	text  string
	value any
}{
	{"null", nil}, {"true", true}, {"false", false},
	{"NaN", math.NaN()}, {"Infinity", math.Inf(1)}, {"-Infinity", math.Inf(-1)},
}

func (d *decoder) object(at, depth int) (any, int, error) {
	o := &Object{}
	at = d.blank(at)
	if d.is(at, '}') {
		return o, at + 1, nil
	}
	for {
		if !d.is(at, '"') {
			return nil, 0, d.wrong("Expecting property name enclosed in double quotes", at)
		}
		key, end, err := d.string(at + 1)
		if err != nil {
			return nil, 0, err
		}
		if at = d.blank(end); !d.is(at, ':') {
			return nil, 0, d.wrong("Expecting ':' delimiter", at)
		}
		value, end, err := d.value(d.blank(at+1), depth)
		if err != nil {
			return nil, 0, err
		}
		o.Set(d.once(key), value)
		if at = d.blank(end); d.is(at, '}') {
			return o, at + 1, nil
		}
		if !d.is(at, ',') {
			return nil, 0, d.wrong("Expecting ',' delimiter", at)
		}
		comma := at
		if at = d.blank(at + 1); d.is(at, '}') {
			return nil, 0, d.wrong("Illegal trailing comma before end of object", comma)
		}
	}
}

// once gives the one copy of a key: a list of a thousand trades names their fields a thousand times.
func (d *decoder) once(key string) string {
	if kept, there := d.keys[key]; there {
		return kept
	}
	if d.keys == nil {
		d.keys = make(map[string]string)
	}
	key = strings.Clone(key)
	d.keys[key] = key
	return key
}

func (d *decoder) array(at, depth int) (any, int, error) {
	list := []any{}
	at = d.blank(at)
	if d.is(at, ']') {
		return list, at + 1, nil
	}
	for {
		value, end, err := d.value(at, depth)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, value)
		if at = d.blank(end); d.is(at, ']') {
			return list, at + 1, nil
		}
		if !d.is(at, ',') {
			return nil, 0, d.wrong("Expecting ',' delimiter", at)
		}
		comma := at
		if at = d.blank(at + 1); d.is(at, ']') {
			return nil, 0, d.wrong("Illegal trailing comma before end of array", comma)
		}
	}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (d *decoder) number(start int) (any, int, error) {
	at := start
	if d.is(at, '-') {
		at++
	}
	digits := func() {
		for at < len(d.text) && isDigit(d.text[at]) {
			at++
		}
	}
	switch {
	case at >= len(d.text) || !isDigit(d.text[at]):
		return nil, 0, d.wrong("Expecting value", start)
	case d.text[at] == '0':
		at++
	default:
		digits()
	}
	whole := true
	if d.is(at, '.') && at+1 < len(d.text) && isDigit(d.text[at+1]) {
		whole = false
		at++
		digits()
	}
	if d.is(at, 'e') || d.is(at, 'E') {
		before := at
		at++
		if d.is(at, '-') || d.is(at, '+') {
			at++
		}
		if at < len(d.text) && isDigit(d.text[at]) {
			whole = false
			digits()
		} else {
			at = before
		}
	}
	text := d.text[start:at]
	if !whole {
		x, _ := strconv.ParseFloat(text, 64) // past the largest double it is an infinity, as it is in Python
		return x, at, nil
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return n, at, nil
	}
	n, _ := new(big.Int).SetString(text, 10)
	return n, at, nil
}

// string reads a text whose first character is at begin, after its quote. Half of a pair written alone (\ud800) is kept
// as the three bytes UTF-8 would give it, which Marshal writes back.
func (d *decoder) string(begin int) (string, int, error) {
	at := begin
	for at < len(d.text) && d.text[at] != '"' && d.text[at] != '\\' && d.text[at] > 0x1f {
		at++
	}
	if d.is(at, '"') {
		return d.text[begin:at], at + 1, nil
	}
	b := make([]byte, 0, at-begin+16)
	b = append(b, d.text[begin:at]...)
	for {
		if at >= len(d.text) {
			return "", 0, d.wrong("Unterminated string starting at", begin-1)
		}
		switch c := d.text[at]; {
		case c == '"':
			return string(b), at + 1, nil
		case c <= 0x1f:
			return "", 0, d.wrong("Invalid control character at", at)
		case c != '\\':
			b = append(b, c)
			at++
			continue
		}
		at++
		if at >= len(d.text) {
			return "", 0, d.wrong("Unterminated string starting at", begin-1)
		}
		if d.text[at] != 'u' {
			i := strings.IndexByte(`"\/bfnrt`, d.text[at])
			if i < 0 {
				return "", 0, d.wrong(`Invalid \escape`, at-1)
			}
			b = append(b, "\"\\/\b\f\n\r\t"[i])
			at++
			continue
		}
		r, ok := d.hexadecimal(at + 1)
		if !ok {
			return "", 0, d.wrong(`Invalid \uXXXX escape`, at)
		}
		at += 5
		if r >= 0xd800 && r < 0xdc00 && at+7 <= len(d.text) && d.text[at] == '\\' && d.text[at+1] == 'u' && d.room(at+2) {
			low, ok := d.hexadecimal(at + 2)
			if !ok {
				return "", 0, d.wrong(`Invalid \uXXXX escape`, at+1)
			}
			if low >= 0xdc00 && low < 0xe000 {
				r = 0x10000 + (r-0xd800)<<10 + (low - 0xdc00)
				at += 6
			}
		}
		if r >= 0xd800 && r < 0xe000 {
			b = append(b, 0xe0|byte(r>>12), 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
		} else {
			b = utf8.AppendRune(b, r)
		}
	}
}

// room says whether the four figures of an escape fit between at and the end.
func (d *decoder) room(at int) bool {
	for range 4 {
		if at >= len(d.text) {
			return false
		}
		_, size := utf8.DecodeRuneInString(d.text[at:])
		at += size
	}
	return true
}

func (d *decoder) hexadecimal(at int) (r rune, ok bool) {
	if !d.room(at) {
		return 0, false
	}
	for _, c := range []byte(d.text[at : at+4]) {
		r <<= 4
		switch {
		case isDigit(c):
			r |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			r |= rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			r |= rune(c-'A') + 10
		default:
			return 0, false
		}
	}
	return r, true
}
