package verdict

import (
	"math"

	"github.com/IOITI/wata/internal/pyjson"
)

// A run comes as the JSON its files hold, written by either language: what is not of the shape expected reads as
// Python's "x or {}" reads nothing.

func object(value any) *pyjson.Object {
	if found, is := value.(*pyjson.Object); is && found != nil {
		return found
	}
	return pyjson.Obj()
}

func list(value any) []any {
	found, _ := value.([]any)
	return found
}

// number is the value when it is a finite number and no bool.
func number(value any) (float64, bool) {
	x, is := pyjson.Number(value)
	return x, is && !math.IsNaN(x) && !math.IsInf(x, 0)
}

// real is the value as Python compares it, true and false being 1 and 0; 0 for what is no number.
func real(value any) float64 {
	x, _ := pyjson.Real(value)
	return x
}

// or is Python's "value or other".
func or(value, other any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return other
}

func optional(value float64, ok bool) any {
	if !ok {
		return nil
	}
	return value
}
