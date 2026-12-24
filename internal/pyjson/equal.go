package pyjson

import (
	"math"
	"math/big"

	"github.com/IOITI/wata/internal/pynum"
)

// Equal is a == b of two values read from JSON, or made of what Marshal takes: 7 is 7.0 and 1 is true, and an object is
// the same whatever the order of its keys. NaN is not itself, but it is in a list or an object, as Python has it.
func Equal(a, b any) bool { return !isNaN(a) && same(a, b) }

func same(a, b any) bool {
	if text, is := a.(string); is {
		other, is := b.(string)
		return is && text == other
	}
	if x, is := exact(a); is {
		y, is := exact(b)
		return is && x.Cmp(y) == 0
	}
	if list, is := members(a); is {
		other, is := members(b)
		if !is || len(list) != len(other) {
			return false
		}
		for i := range list {
			if !same(list[i], other[i]) {
				return false
			}
		}
		return true
	}
	if object, is := a.(*Object); is && object != nil {
		other, is := b.(*Object)
		if !is || object.Len() != other.Len() {
			return false
		}
		for key, value := range object.All() {
			if !other.Has(key) || !same(value, other.Get(key)) {
				return false
			}
		}
		return true
	}
	return isNaN(a) && isNaN(b) || isNull(a) && isNull(b)
}

func isNull(value any) bool {
	object, is := value.(*Object)
	return value == nil || is && object == nil
}

func isNaN(value any) bool {
	x, is := Number(value)
	return is && math.IsNaN(x)
}

// exact is a number with every one of its figures, true and false as 1 and 0.
func exact(value any) (*big.Float, bool) {
	switch v := value.(type) {
	case bool:
		if v {
			return big.NewFloat(1), true
		}
		return new(big.Float), true
	case float64:
		if math.IsNaN(v) {
			return nil, false
		}
		return big.NewFloat(v), true
	case *big.Int:
		return new(big.Float).SetInt(v), true
	case pynum.Number:
		return exact(v.Float())
	}
	whole, is := Whole(value)
	return new(big.Float).SetInt64(whole), is
}

// members are those of a list of any kind.
func members(value any) ([]any, bool) {
	switch v := value.(type) {
	case []any:
		return v, true
	case []string:
		return anys(v), true
	case []float64:
		return anys(v), true
	case []int:
		return anys(v), true
	case []int64:
		return anys(v), true
	case []*Object:
		return anys(v), true
	}
	return nil, false
}

func anys[T any](values []T) []any {
	list := make([]any, len(values))
	for i, value := range values {
		list[i] = value
	}
	return list
}
