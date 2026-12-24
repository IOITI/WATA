// Package pydantic says what is wrong with a request in the words of the library the Python validated with (pydantic 2.12,
// lax, on values decoded from JSON), and converts what it took as that library did: a tool's arguments, by the schema the
// tool shows, and a message of the protocol.
package pydantic

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Error is one thing wrong with a value.
type Error struct {
	Loc   []string // where: a field, then what is in it
	Type  string
	Said  string
	Input any
}

// Text is what str() of pydantic's ValidationError says.
func Text(title string, errors []Error) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(len(errors)) + " validation error")
	if len(errors) != 1 {
		b.WriteByte('s')
	}
	b.WriteString(" for " + title)
	for _, one := range errors {
		b.WriteString("\n" + strings.Join(one.Loc, ".") + "\n  " + one.Said + " [type=" + one.Type + ", input_value=" + cut(pytext.ReprOf(one.Input)) +
			", input_type=" + pyjson.TypeName(one.Input) + "]\n    For further information visit https://errors.pydantic.dev/2.12/v/" + one.Type)
	}
	return b.String()
}

// cut shortens a long value as pydantic does: its first twenty-five bytes and its last twenty-four, no character split.
func cut(said string) string {
	if len(said) <= 50 {
		return said
	}
	head, tail := 25, len(said)-24
	for head > 0 && !utf8.RuneStart(said[head]) {
		head--
	}
	for tail < len(said) && !utf8.RuneStart(said[tail]) {
		tail++
	}
	return said[:head] + "..." + said[tail:]
}

// Whole says whether a value is a whole number JSON wrote without a point (no bool).
func Whole(value any) bool {
	switch value.(type) {
	case int, int64, *big.Int:
		return true
	}
	return false
}

func missing(loc []string, input any) Error { return Error{loc, "missing", "Field required", input} }

func wrong(loc []string, kind, said string, input any) Error { return Error{loc, kind, said, input} }

// trimmed is a number's text without the spaces around it.
func trimmed(text string) string { return pytext.Strip(text) }

// underscored takes the underscores out of a number's text, each of which must stand between two digits.
func underscored(text string) (string, bool) {
	if !strings.Contains(text, "_") {
		return text, true
	}
	digit := func(i int) bool { return i >= 0 && i < len(text) && text[i] >= '0' && text[i] <= '9' }
	for i := range len(text) {
		if text[i] == '_' && (!digit(i-1) || !digit(i+1)) {
			return "", false
		}
	}
	return strings.ReplaceAll(text, "_", ""), true
}

func digits(text string) bool {
	for i := range len(text) {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return text != ""
}

// Int converts a value to a whole number, or says why it is none. A number past an int64 is the nearest there is.
func Int(loc []string, value any) (any, *Error) {
	refuse := func(kind, said string) (any, *Error) {
		e := wrong(loc, kind, said, value)
		return nil, &e
	}
	switch v := value.(type) {
	case bool:
		if v {
			return int64(1), nil
		}
		return int64(0), nil
	case *big.Int:
		return v, nil
	case float64:
		switch {
		case math.IsInf(v, 0) || math.IsNaN(v):
			return refuse("finite_number", "Input should be a finite number")
		case v != math.Trunc(v):
			return refuse("int_from_float", "Input should be a valid integer, got a number with a fractional part")
		case v >= math.MaxInt64 || v <= math.MinInt64:
			return refuse("int_parsing_size", "Unable to parse input string as an integer, exceeded maximum size")
		}
		return int64(v), nil
	case string:
		text, ok := underscored(trimmed(v))
		if before, after, found := strings.Cut(text, "."); found && after != "" && strings.Trim(after, "0") == "" {
			text = before
		}
		unsigned := strings.TrimPrefix(text, "+")
		if len(unsigned) == len(text) {
			unsigned = strings.TrimPrefix(text, "-")
		}
		if !ok || !digits(unsigned) {
			return refuse("int_parsing", "Input should be a valid integer, unable to parse string as an integer")
		}
		if len(unsigned) > 4300 {
			return refuse("int_parsing_size", "Unable to parse input string as an integer, exceeded maximum size")
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			long, _ := new(big.Int).SetString(strings.TrimPrefix(text, "+"), 10)
			return long, nil
		}
		return n, nil
	}
	if n, is := pyjson.Whole(value); is {
		return n, nil
	}
	return refuse("int_type", "Input should be a valid integer")
}

// Float converts a value to a number with a point, or says why it is none.
func Float(loc []string, value any) (float64, *Error) {
	refuse := func(kind, said string) (float64, *Error) {
		e := wrong(loc, kind, said, value)
		return 0, &e
	}
	if v, is := value.(string); is {
		text, ok := underscored(trimmed(v))
		unsigned := strings.ToLower(strings.TrimLeft(text, "+-"))
		named := unsigned == "inf" || unsigned == "infinity" || unsigned == "nan"
		if ok && (named || text != "" && strings.Trim(unsigned, "0123456789.e+-") == "") {
			x, err := strconv.ParseFloat(text, 64)
			if err == nil || math.IsInf(x, 0) || x == 0 && named {
				return x, nil
			}
			if named {
				return math.NaN(), nil
			}
		}
		return refuse("float_parsing", "Input should be a valid number, unable to parse string as a number")
	}
	if n, is := value.(*big.Int); is {
		x, _ := new(big.Float).SetInt(n).Float64()
		return x, nil
	}
	if x, is := pyjson.Real(value); is {
		return x, nil
	}
	return refuse("float_type", "Input should be a valid number")
}

// Bool converts a value to a yes or a no, or says why it is neither.
func Bool(loc []string, value any) (bool, *Error) {
	refuse := func(kind, said string) (bool, *Error) {
		e := wrong(loc, kind, said, value)
		return false, &e
	}
	unread := func() (bool, *Error) {
		return refuse("bool_parsing", "Input should be a valid boolean, unable to interpret input")
	}
	switch v := value.(type) {
	case bool:
		return v, nil
	case string:
		switch strings.ToLower(v) {
		case "0", "off", "f", "false", "n", "no":
			return false, nil
		case "1", "on", "t", "true", "y", "yes":
			return true, nil
		}
		return unread()
	case float64:
		if v == 0 || v == 1 {
			return v == 1, nil
		}
		if v == math.Trunc(v) && math.Abs(v) < math.MaxInt64 {
			return unread()
		}
		return refuse("bool_type", "Input should be a valid boolean")
	}
	if _, long := value.(*big.Int); long {
		return refuse("bool_type", "Input should be a valid boolean")
	}
	if n, is := pyjson.Whole(value); is {
		if n == 0 || n == 1 {
			return n == 1, nil
		}
		return unread()
	}
	return refuse("bool_type", "Input should be a valid boolean")
}
