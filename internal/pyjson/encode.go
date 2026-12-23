// Package pyjson reads and writes JSON as Python's json module does, byte for byte.
//
// Much of what WATA keeps is JSON text that something else is held to: a kept answer is named by the hash of its
// request, a configuration by the hash of its settings, a file by its revision. So the text itself is the contract: the
// order of the keys, the spaces, the escapes, the digits of a number and its kind (7 is not 7.0).
//
// Go's structs are written by building an Object from them: what goes in a file is then said in one place, in order.
package pyjson

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pynum"
)

// Style is how a document is written. The zero value is json.dumps(value).
type Style struct {
	Indent   int  // indent=2: each member on a line of its own
	Compact  bool // separators=(",", ":"): no space after a comma or a colon
	Unicode  bool // ensure_ascii=False: é stays é
	SortKeys bool // sort_keys=True
	Finite   bool // allow_nan=False: NaN and the infinities are refused
	// Default gives what to write in place of a value JSON has no word for, a moment for instance (default=).
	Default func(value any) (any, error)
}

// Raw is a value whose text is written already, in the style of the document it goes in: a list of many bars, say, that no
// []any needs to be made for.
type Raw []byte

// Marshal writes a value as json.dumps does. Besides what Unmarshal gives, it takes an int, a pynum.Number, a Raw, and slices
// of strings, of floats, of whole numbers and of objects. A nil slice is [], a nil *Object is null.
func Marshal(value any, style Style) ([]byte, error) { return Append(nil, value, style) }

// MustMarshal is Marshal of a value the code made itself, which cannot fail but by a mistake of the code: it panics.
func MustMarshal(value any, style Style) []byte {
	text, err := Marshal(value, style)
	if err != nil {
		panic(err)
	}
	return text
}

// Append adds the text of value to dst.
func Append(dst []byte, value any, style Style) ([]byte, error) {
	e := encoder{style: style, out: dst}
	if err := e.value(value, 0); err != nil {
		return dst, err
	}
	return e.out, nil
}

type encoder struct {
	style Style
	out   []byte
}

func (e *encoder) value(value any, depth int) error {
	if depth > deepest {
		return errors.New("maximum recursion depth exceeded while encoding a JSON object")
	}
	switch v := value.(type) {
	case nil:
		e.out = append(e.out, "null"...)
	case bool:
		e.out = strconv.AppendBool(e.out, v)
	case string:
		e.out = AppendString(e.out, v, e.style.Unicode)
	case int:
		e.out = strconv.AppendInt(e.out, int64(v), 10)
	case int64:
		e.out = strconv.AppendInt(e.out, v, 10)
	case *big.Int:
		e.out = v.Append(e.out, 10)
	case float64:
		return e.float(v)
	case pynum.Number:
		if v.IsWhole() {
			e.out = append(e.out, v.String()...)
			return nil
		}
		return e.float(v.Float())
	case Raw:
		e.out = append(e.out, v...)
	case *Object:
		return e.object(v, depth)
	case []any:
		return list(e, v, depth)
	case []string:
		return list(e, v, depth)
	case []float64:
		return list(e, v, depth)
	case []int:
		return list(e, v, depth)
	case []int64:
		return list(e, v, depth)
	case []*Object:
		return list(e, v, depth)
	default:
		if e.style.Default == nil {
			return fmt.Errorf("a %T is not JSON serializable", value)
		}
		instead, err := e.style.Default(value)
		if err != nil {
			return err
		}
		return e.value(instead, depth+1)
	}
	return nil
}

func (e *encoder) float(x float64) error {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		if e.style.Finite {
			return errors.New("Out of range float values are not JSON compliant: " + pynum.Repr(x))
		}
		switch {
		case math.IsNaN(x):
			e.out = append(e.out, "NaN"...)
		case x > 0:
			e.out = append(e.out, "Infinity"...)
		default:
			e.out = append(e.out, "-Infinity"...)
		}
		return nil
	}
	e.out = pynum.AppendRepr(e.out, x)
	return nil
}

// next goes from one member to the one after it, or to the first one.
func (e *encoder) next(first bool, depth int) {
	if !first {
		e.out = append(e.out, ',')
		if !e.style.Compact && e.style.Indent == 0 {
			e.out = append(e.out, ' ')
		}
	}
	e.line(depth)
}

func (e *encoder) line(depth int) {
	if e.style.Indent > 0 {
		e.out = append(e.out, '\n')
		for range e.style.Indent * depth {
			e.out = append(e.out, ' ')
		}
	}
}

func list[T any](e *encoder, values []T, depth int) error {
	if len(values) == 0 {
		e.out = append(e.out, "[]"...)
		return nil
	}
	e.out = append(e.out, '[')
	for i, value := range values {
		e.next(i == 0, depth+1)
		if err := e.value(value, depth+1); err != nil {
			return err
		}
	}
	e.line(depth)
	e.out = append(e.out, ']')
	return nil
}

func (e *encoder) object(o *Object, depth int) error {
	if o == nil {
		e.out = append(e.out, "null"...)
		return nil
	}
	if len(o.members) == 0 {
		e.out = append(e.out, "{}"...)
		return nil
	}
	members := o.members
	if e.style.SortKeys {
		members = slices.Clone(members)
		slices.SortFunc(members, func(a, b member) int { return compare(a.key, b.key) })
	}
	e.out = append(e.out, '{')
	for i := range members {
		e.next(i == 0, depth+1)
		e.out = AppendString(e.out, members[i].key, e.style.Unicode)
		e.out = append(e.out, ':')
		if !e.style.Compact {
			e.out = append(e.out, ' ')
		}
		if err := e.value(members[i].value, depth+1); err != nil {
			return err
		}
	}
	e.line(depth)
	e.out = append(e.out, '}')
	return nil
}

// compare orders texts as Python does, by their characters' numbers, which is the order of their UTF-8.
func compare(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

const hexadecimals = "0123456789abcdef"

// AppendString adds a text to dst, quoted and escaped: every character past ASCII too, unless it may be left as it is.
func AppendString(dst []byte, text string, unicode bool) []byte {
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(text); {
		c := text[i]
		if c >= ' ' && c < 0x7f && c != '"' && c != '\\' || c >= 0x7f && unicode {
			i++
			continue
		}
		dst = append(dst, text[start:i]...)
		if c < 0x80 {
			dst = appendEscape(dst, c)
			i++
		} else {
			var r rune
			var size int
			if r, size = utf8.DecodeRuneInString(text[i:]); r == utf8.RuneError && size == 1 {
				r, size = half(text[i:])
			}
			if r >= 0x10000 {
				r -= 0x10000
				dst = appendUnicode(dst, 0xd800+r>>10)
				r = 0xdc00 + r&0x3ff
			}
			dst = appendUnicode(dst, r)
			i += size
		}
		start = i
	}
	dst = append(dst, text[start:]...)
	return append(dst, '"')
}

func appendEscape(dst []byte, c byte) []byte {
	switch c {
	case '"', '\\':
		return append(dst, '\\', c)
	case '\n':
		return append(dst, `\n`...)
	case '\r':
		return append(dst, `\r`...)
	case '\t':
		return append(dst, `\t`...)
	case '\f':
		return append(dst, `\f`...)
	case '\b':
		return append(dst, `\b`...)
	}
	return appendUnicode(dst, rune(c))
}

func appendUnicode(dst []byte, r rune) []byte {
	return append(dst, '\\', 'u', hexadecimals[r>>12&15], hexadecimals[r>>8&15], hexadecimals[r>>4&15], hexadecimals[r&15])
}

// half reads half of a pair, kept as Unmarshal keeps it. Bytes that are no text at all read as U+FFFD.
func half(text string) (rune, int) {
	if len(text) >= 3 && text[0] == 0xed && text[1] >= 0xa0 && text[1] < 0xc0 && text[2]&0xc0 == 0x80 {
		return 0xd000 | rune(text[1]&0x3f)<<6 | rune(text[2]&0x3f), 3
	}
	return utf8.RuneError, 1
}
