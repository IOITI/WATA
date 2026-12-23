package pynum

import "math"

// Accumulator adds floats as Python's sum() does since 3.12: with what each addition loses kept beside the total
// (Neumaier's compensated sum). Its zero value is an empty sum.
type Accumulator struct{ total, lost float64 }

// Add adds x.
func (a *Accumulator) Add(x float64) {
	t := a.total + x
	if math.Abs(a.total) >= math.Abs(x) {
		a.lost += a.total - t + x
	} else {
		a.lost += x - t + a.total
	}
	a.total = t
}

// Sum is the total so far.
func (a *Accumulator) Sum() float64 {
	if a.lost != 0 && !math.IsInf(a.lost, 0) && !math.IsNaN(a.lost) {
		return a.total + a.lost
	}
	return a.total
}

// Sum is Python's sum(values). Python's sum of nothing is the whole number 0, which it writes "0": this one is 0.0.
func Sum(values []float64) float64 {
	var a Accumulator
	for _, x := range values {
		a.Add(x)
	}
	return a.Sum()
}

// FSum is Python's math.fsum(values): the exact sum, rounded once. A sum that passes the largest double on its way
// gives NaN, as infinities of both signs do; Python raises there.
func FSum(values []float64) float64 {
	// Shewchuk's partials: numbers of growing size that do not overlap, whose exact sum is that of what was added.
	partials := make([]float64, 0, 32)
	var special, infinite float64
	for _, x := range values {
		added := x
		kept := 0
		for _, y := range partials {
			if math.Abs(x) < math.Abs(y) {
				x, y = y, x
			}
			hi := x + y
			lo := y - (hi - x)
			if lo != 0 {
				partials[kept] = lo
				kept++
			}
			x = hi
		}
		partials = partials[:kept]
		switch {
		case x == 0:
		case !math.IsInf(x, 0) && !math.IsNaN(x):
			partials = append(partials, x)
		case !math.IsInf(added, 0) && !math.IsNaN(added):
			return math.NaN()
		default:
			if math.IsInf(added, 0) {
				infinite += added
			}
			special += added
			partials = partials[:0]
		}
	}
	if special != 0 { // true of NaN too
		if math.IsNaN(infinite) {
			return math.NaN()
		}
		return special
	}
	n := len(partials)
	if n == 0 {
		return 0
	}
	n--
	hi, lo := partials[n], 0.0
	for n > 0 {
		x := hi
		n--
		y := partials[n]
		hi = x + y
		lo = y - (hi - x)
		if lo != 0 {
			break
		}
	}
	// A tie is one only if nothing smaller is left under it.
	if n > 0 && (lo < 0 && partials[n-1] < 0 || lo > 0 && partials[n-1] > 0) {
		y := lo + lo
		if x := hi + y; y == x-hi {
			hi = x
		}
	}
	return hi
}
