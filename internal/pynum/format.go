package pynum

import (
	"math"
	"strconv"
	"strings"
)

// Repr is Python's repr(x), which is str(x) too: the fewest digits that read back as x, with an exponent under 1e-4
// and from 1e16 on, and never without a decimal point or an exponent.
func Repr(x float64) string { return string(AppendRepr(nil, x)) }

// AppendRepr adds Repr(x) to dst.
func AppendRepr(dst []byte, x float64) []byte {
	if word := notANumber(x); word != "" {
		return append(dst, word...)
	}
	if size := math.Abs(x); size != 0 && (size < 1e-4 || size >= 1e16) {
		return strconv.AppendFloat(dst, x, 'e', -1, 64)
	}
	start := len(dst)
	dst = strconv.AppendFloat(dst, x, 'f', -1, 64)
	for _, c := range dst[start:] {
		if c == '.' {
			return dst
		}
	}
	return append(dst, ".0"...)
}

// notANumber is how Python writes an infinity or NaN, and nothing for a finite number.
func notANumber(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	return ""
}

// Fixed is Python's f"{x:.2f}", for 2 digits.
func Fixed(x float64, digits int) string {
	if word := notANumber(x); word != "" {
		return word
	}
	return strconv.FormatFloat(x, 'f', digits, 64)
}

// Signed is Python's f"{x:+.2f}", for 2 digits: a plus before what is not negative.
func Signed(x float64, digits int) string { return withPlus(Fixed(x, digits)) }

func withPlus(text string) string {
	if strings.HasPrefix(text, "-") {
		return text
	}
	return "+" + text
}

// Grouped is Python's f"{x:,.2f}", for 2 digits: thousands apart.
func Grouped(x float64, digits int) string { return grouped(Fixed(x, digits)) }

// GroupedInt is Python's f"{n:,}".
func GroupedInt(n int64) string { return grouped(strconv.FormatInt(n, 10)) }

// grouped puts a comma between the thousands of a number written without an exponent.
func grouped(text string) string {
	start := 0
	if strings.HasPrefix(text, "-") {
		start = 1
	}
	end := start
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	if end-start <= 3 {
		return text
	}
	var b strings.Builder
	b.WriteString(text[:start])
	for i := start; i < end; i++ {
		if i > start && (end-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(text[i])
	}
	b.WriteString(text[end:])
	return b.String()
}

// General is Python's f"{x:.6g}", for 6 digits, which is also f"{x:g}": that many figures at most, the zeros at the
// end left out, with an exponent when that is shorter.
func General(x float64, digits int) string {
	if word := notANumber(x); word != "" {
		return word
	}
	return strconv.FormatFloat(x, 'g', max(digits, 1), 64)
}

// Percent is Python's f"{x:.0%}", for 0 digits: x a hundred times over, with its sign.
func Percent(x float64, digits int) string { return Fixed(float64(x*100), digits) + "%" }
