package pynum

import "strconv"

// Number is a number as Python has it, whole or not: config.json's -15 is said "-15" in the reason of a sale, and its
// -15.0 "-15.0". What is computed takes it as a float64. The zero value is the whole number 0.
type Number struct {
	value float64
	real  bool
}

// Whole is a whole number, Python's int. Past 2**53 it is the nearest double.
func Whole(n int64) Number { return Number{value: float64(n)} }

// Real is a number with a decimal point, Python's float.
func Real(x float64) Number { return Number{x, true} }

// Float is the number, to compute with.
func (n Number) Float() float64 { return n.value }

// IsWhole says whether it was written without a decimal point.
func (n Number) IsWhole() bool { return !n.real }

// String is Python's str(n), and its f"{n}".
func (n Number) String() string {
	if n.real {
		return Repr(n.value)
	}
	return strconv.FormatFloat(n.value, 'f', 0, 64)
}
