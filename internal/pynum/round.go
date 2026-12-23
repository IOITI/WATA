package pynum

import (
	"math"
	"strconv"
)

// Round is Python's round(x, digits), for digits of 0 and more: the nearest decimal to the exact value of x, a tie
// going to the even digit. round(2.675, 2) is 2.67, since 2.675 is stored a little under it.
func Round(x float64, digits int) float64 {
	if digits < 0 {
		panic("pynum: Round to tens or more is not written: WATA's Python never does it")
	}
	// Past this many digits every double is its own rounding.
	if digits > 323 || math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	if digits < len(tens) {
		if rounded, sure := roundAwayFromTies(x, tens[digits]); sure {
			return rounded
		}
	}
	var buffer [64]byte
	text := strconv.AppendFloat(buffer[:0], x, 'f', digits, 64)
	rounded, err := strconv.ParseFloat(string(text), 64)
	if err != nil {
		panic("pynum: " + err.Error()) // a number written a moment ago is always read
	}
	return rounded
}

// tens are the powers of ten a backtest rounds to, each exact.
var tens = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9}

// roundAwayFromTies rounds by two operations, a hundred times quicker than through a text, whenever that is certain to
// give the same: x*ten is off by half a unit of its last place at most, so the side of a tie it falls on is x's own
// unless it is that near one; and a whole number over a power of ten is the double nearest that decimal, both being
// exact.
func roundAwayFromTies(x, ten float64) (float64, bool) {
	scaled := x * ten
	size := math.Abs(scaled)
	if !(size < 1<<52) {
		return 0, false
	}
	below := math.Floor(size)
	if math.Abs(size-below-0.5) <= size*0x1p-52 {
		return 0, false
	}
	return math.RoundToEven(scaled) / ten, true
}

// RoundInt is Python's round(x): the nearest whole number, a tie going to the even one. x must fit in an int64.
func RoundInt(x float64) int64 { return int64(math.RoundToEven(x)) }

// FloorDiv is Python's x // y for floats.
func FloorDiv(x, y float64) float64 {
	quotient, _ := DivMod(x, y)
	return quotient
}

// Mod is Python's x % y for floats: of y's sign.
func Mod(x, y float64) float64 {
	_, remainder := DivMod(x, y)
	return remainder
}

// DivMod is Python's divmod(x, y) for floats. Python raises ZeroDivisionError for a y of 0, which gives NaN here.
func DivMod(x, y float64) (quotient, remainder float64) {
	remainder = math.Mod(x, y)
	quotient = (x - remainder) / y
	if remainder != 0 {
		if (y < 0) != (remainder < 0) {
			remainder += y
			quotient--
		}
	} else {
		remainder = math.Copysign(0, y)
	}
	if quotient != 0 {
		whole := math.Floor(quotient)
		if quotient-whole > 0.5 {
			whole++
		}
		return whole, remainder
	}
	return math.Copysign(0, x/y), remainder
}

// FloorDivInt is Python's a // b for whole numbers: rounded down, where Go's a / b goes towards zero.
func FloorDivInt(a, b int64) int64 {
	quotient := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		quotient--
	}
	return quotient
}

// ModInt is Python's a % b for whole numbers: of b's sign, where Go's is of a's.
func ModInt(a, b int64) int64 {
	remainder := a % b
	if remainder != 0 && (remainder < 0) != (b < 0) {
		remainder += b
	}
	return remainder
}
