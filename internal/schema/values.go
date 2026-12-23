package schema

import (
	"cmp"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// A schema that is none may hold any value anywhere: what Python makes of one that is not of the kind it goes over,
// counts or compares is an error of its own, whose name is said.

func object(value any) (*pyjson.Object, bool) {
	o, is := value.(*pyjson.Object)
	return o, is
}

func number(value any) bool {
	switch value.(type) {
	case int64, *big.Int, float64:
		return true
	}
	return false
}

// hashable is whether a value may be the key of a dict.
func hashable(value any) bool {
	switch value.(type) {
	case []any, *pyjson.Object:
		return false
	}
	return true
}

// members is value.items().
func members(value any) (*pyjson.Object, error) {
	if o, is := object(value); is {
		return o, nil
	}
	return nil, unusable("AttributeError", "%s where a schema has an object", pytext.ReprOf(value))
}

// each is what a loop goes over: the members of a list, the names of an object, the characters of a text.
func each(value any) ([]any, error) {
	switch v := value.(type) {
	case []any:
		return v, nil
	case *pyjson.Object:
		names := make([]any, 0, v.Len())
		for name := range v.Keys() {
			names = append(names, name)
		}
		return names, nil
	case string:
		var characters []any
		for v != "" {
			first := pytext.Head(v, 1)
			characters = append(characters, first)
			v = v[len(first):]
		}
		return characters, nil
	}
	return nil, unusable("TypeError", "%s where a schema has a list", pytext.ReprOf(value))
}

// listed is each, but for a text, which stands for a list of it alone.
func listed(value any) ([]any, error) {
	if _, is := value.(string); is {
		return []any{value}, nil
	}
	return each(value)
}

// count is len(value).
func count(value any) (int, error) {
	switch v := value.(type) {
	case []any:
		return len(v), nil
	case *pyjson.Object:
		return v.Len(), nil
	case string:
		return pytext.Len(v), nil
	}
	return 0, unusable("TypeError", "%s where a schema has a list", pytext.ReprOf(value))
}

// in is item in container.
func in(container, item any) (bool, error) {
	name, text := item.(string)
	switch v := container.(type) {
	case []any:
		return slices.ContainsFunc(v, func(member any) bool { return same(member, item) }), nil
	case *pyjson.Object:
		if !hashable(item) {
			break
		}
		return text && v.Has(name), nil
	case string:
		if !text {
			break
		}
		return strings.Contains(v, name), nil
	}
	return false, unusable("TypeError", "%s is looked for in %s", pytext.ReprOf(item), pytext.ReprOf(container))
}

// asNumber is a number, True being 1 and False 0 where Python counts.
func asNumber(value any) (any, bool) {
	if truth, is := value.(bool); is {
		if truth {
			return int64(1), true
		}
		return int64(0), true
	}
	return value, number(value)
}

func isNaN(value any) bool {
	x, is := value.(float64)
	return is && math.IsNaN(x)
}

// exactly is a number to its last digit, infinity included.
func exactly(value any) *big.Float {
	switch v := value.(type) {
	case int64:
		return new(big.Float).SetInt64(v)
	case *big.Int:
		return new(big.Float).SetInt(v)
	}
	return new(big.Float).SetFloat64(value.(float64))
}

// compareNumbers compares two numbers, an integer with a float to their last digit; ordered is false for a NaN.
func compareNumbers(a, b any) (c int, ordered bool) {
	if isNaN(a) || isNaN(b) {
		return 0, false
	}
	if x, is := a.(int64); is {
		if y, is := b.(int64); is {
			return cmp.Compare(x, y), true
		}
	}
	if x, is := a.(float64); is {
		if y, is := b.(float64); is {
			return cmp.Compare(x, y), true
		}
	}
	return exactly(a).Cmp(exactly(b)), true
}

// compare is Python's <, > and == at once of what may be so compared: numbers, texts, and lists of them.
func compare(a, b any) (c int, ordered bool, err error) {
	x, numbers := asNumber(a)
	if y, is := asNumber(b); is && numbers {
		c, ordered = compareNumbers(x, y)
		return c, ordered, nil
	}
	switch x := a.(type) {
	case string:
		if y, is := b.(string); is {
			return strings.Compare(x, y), true, nil
		}
	case []any:
		if y, is := b.([]any); is {
			for i := range min(len(x), len(y)) {
				if !same(x[i], y[i]) {
					return compare(x[i], y[i])
				}
			}
			return cmp.Compare(len(x), len(y)), true, nil
		}
	}
	return 0, false, unusable("TypeError", "%s is compared with %s", pytext.ReprOf(a), pytext.ReprOf(b))
}

// same is Python's a == b of two members of a list: a NaN read from JSON is one object, and so the same.
func same(a, b any) bool { return alike(a, b, true) }

// equal is what a schema calls equal: as Python, but that True is not 1.
func equal(a, b any) bool { return alike(a, b, false) }

func alike(a, b any, counting bool) bool {
	x, y := a, b
	if counting {
		x, _ = asNumber(a)
		y, _ = asNumber(b)
	}
	if number(x) && number(y) {
		c, ordered := compareNumbers(x, y)
		return ordered && c == 0 || isNaN(x) && isNaN(y)
	}
	switch x := x.(type) {
	case []any:
		y, is := y.([]any)
		return is && slices.EqualFunc(x, y, func(a, b any) bool { return alike(a, b, counting) })
	case *pyjson.Object:
		y, is := y.(*pyjson.Object)
		if !is || x.Len() != y.Len() {
			return false
		}
		for name, member := range x.All() {
			if !y.Has(name) || !alike(member, y.Get(name), counting) {
				return false
			}
		}
		return true
	case nil, bool, string:
		return x == y
	}
	return false
}

// unique is whether no two members of a list are equal. Python sorts them, and compares each with the next one alone;
// what cannot be sorted, it compares two by two. So is a list with a NaN here, which has no place in an order: Python
// sorts it all the same, and what it then says depends on where its sort left it.
func unique(list []any) bool {
	sorted, sortable := slices.Clone(list), true
	slices.SortStableFunc(sorted, func(a, b any) int {
		_, truth := a.(bool)
		_, truthToo := b.(bool)
		c, ordered, err := compare(a, b)
		sortable = sortable && !truth && !truthToo && ordered && err == nil
		return c
	})
	if sortable {
		for i := 1; i < len(sorted); i++ {
			if equal(sorted[i-1], sorted[i]) {
				return false
			}
		}
		return true
	}
	for i, member := range list {
		if slices.ContainsFunc(list[:i], func(before any) bool { return equal(before, member) }) {
			return false
		}
	}
	return true
}

// divides is whether a number is a multiple of another. A float is so to its nearest division, which may say
// otherwise than its digits: 0.3 is no multiple of 0.1.
func divides(value, by any) (bool, error) {
	of, is := asNumber(by)
	if !is {
		return false, unusable("TypeError", "a multiple of %s", pytext.ReprOf(by))
	}
	if c, ordered := compareNumbers(of, int64(0)); ordered && c == 0 {
		return false, unusable("ZeroDivisionError", "a multiple of 0")
	}
	divisor, real := of.(float64)
	if n, d := wholeNumber(value), wholeNumber(of); n != nil && d != nil {
		return new(big.Int).Rem(n, d).Sign() == 0, nil
	}
	x, err := asFloat(value)
	if err != nil {
		return false, err
	}
	if !real {
		if divisor, err = asFloat(of); err != nil {
			return false, err
		}
		return math.Mod(x, divisor) == 0, nil
	}
	quotient := x / divisor
	switch {
	case math.IsNaN(quotient):
		return false, unusable("ValueError", "cannot convert float NaN to integer")
	case math.IsInf(x, 0):
		return false, unusable("OverflowError", "cannot convert Infinity to integer ratio")
	case math.IsInf(quotient, 0):
		exact := new(big.Rat).SetFloat64(x)
		if n := wholeNumber(value); n != nil {
			exact.SetInt(n)
		}
		return exact.Quo(exact, new(big.Rat).SetFloat64(divisor)).IsInt(), nil
	}
	return math.Trunc(quotient) == quotient, nil
}

func wholeNumber(value any) *big.Int {
	switch v := value.(type) {
	case int64:
		return big.NewInt(v)
	case *big.Int:
		return v
	}
	return nil
}

func asFloat(value any) (float64, error) {
	if n := wholeNumber(value); n != nil {
		x, _ := new(big.Float).SetInt(n).Float64()
		if math.IsInf(x, 0) {
			return 0, unusable("OverflowError", "int too large to convert to float")
		}
		return x, nil
	}
	return value.(float64), nil
}
