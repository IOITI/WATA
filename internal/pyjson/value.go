package pyjson

import (
	"math"
	"math/big"

	"github.com/IOITI/wata/internal/pynum"
)

// What Python makes of a value read from JSON, where its rules are not Go's: a bool is a kind of whole number, and
// nothing at all is false.

// Truthy is bool(value): false for null, false, 0, "", [] and {}.
func Truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case int:
		return v != 0
	case int64:
		return v != 0
	case *big.Int:
		return v.Sign() != 0
	case float64:
		return v != 0
	case pynum.Number:
		return v.Float() != 0
	case *Object:
		return v.Len() > 0
	}
	list, is := members(value)
	return !is || len(list) > 0
}

// Number is the value as a float64 when it is a number, whole or not, and no bool.
func Number(value any) (float64, bool) {
	switch v := value.(type) {
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case float64:
		return v, true
	case *big.Int:
		x, _ := new(big.Float).SetInt(v).Float64()
		return x, true
	case pynum.Number:
		return v.Float(), true
	}
	return 0, false
}

// Kept is the value as a number that remembers its kind, when it is one and no bool.
func Kept(value any) (pynum.Number, bool) {
	switch v := value.(type) {
	case float64:
		return pynum.Real(v), true
	case pynum.Number:
		return v, true
	}
	n, is := Whole(value)
	return pynum.Whole(n), is
}

// Real is Number for the code that asks isinstance(value, (int, float)), which true and false pass, as 1 and 0.
func Real(value any) (float64, bool) {
	if b, is := value.(bool); is {
		if b {
			return 1, true
		}
		return 0, true
	}
	return Number(value)
}

// Whole is the value as an int64 when it is a whole number JSON wrote without a point, and no bool. One past an int64
// is the nearest there is.
func Whole(value any) (int64, bool) {
	switch v := value.(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	case *big.Int:
		if v.Sign() < 0 {
			return math.MinInt64, true
		}
		return math.MaxInt64, true
	}
	return 0, false
}

// IsInt is isinstance(value, int), which true and false pass too.
func IsInt(value any) bool {
	switch value.(type) {
	case bool, int, int64, *big.Int:
		return true
	}
	return false
}

// AsRead is the value as reading its text would give it: its whole numbers are int64, its lists hold anything.
func AsRead(value any) any {
	switch v := value.(type) {
	case int:
		return int64(v)
	case pynum.Number:
		if v.IsWhole() {
			return int64(v.Float())
		}
		return v.Float()
	case *Object:
		if v == nil {
			return nil
		}
		read := &Object{}
		for key, member := range v.All() {
			read.Set(key, AsRead(member))
		}
		return read
	}
	if list, is := members(value); is {
		read := make([]any, len(list))
		for i, member := range list {
			read[i] = AsRead(member)
		}
		return read
	}
	return value
}

// TypeName is type(value).__name__.
func TypeName(value any) string {
	switch value.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case string:
		return "str"
	case int, int64, *big.Int:
		return "int"
	case float64:
		return "float"
	case *Object:
		return "dict"
	}
	return "list"
}
