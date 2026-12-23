package pynum

import (
	"cmp"
	"math"
	"math/big"
	"slices"
)

// The functions of Python's statistics module. Each one panics on fewer values than it needs, where Python raises
// StatisticsError: a caller asks how many there are first.

// FMean is Python's statistics.fmean(values).
func FMean(values []float64) float64 {
	needs(values, 1, "FMean")
	return FSum(values) / float64(len(values))
}

// Mean is Python's statistics.mean(values) for floats: the exact mean, rounded once.
func Mean(values []float64) float64 {
	needs(values, 1, "Mean")
	if special, found := notFinite(values); found {
		return special / float64(len(values))
	}
	sum, _, exponent := exactSums(values, false)
	return ratio(sum, big.NewInt(int64(len(values))), exponent)
}

// Median is Python's statistics.median(values): the middle one, or halfway between the middle two. 0.0 and -0.0 are
// equal, and Python leaves equals in the order they came: the one in the middle shows its sign.
func Median(values []float64) float64 {
	needs(values, 1, "Median")
	sorted := slices.Clone(values)
	slices.SortStableFunc(sorted, cmp.Compare[float64])
	return MedianSorted(sorted)
}

// MedianSorted is Median of values already in order.
func MedianSorted(sorted []float64) float64 {
	needs(sorted, 1, "MedianSorted")
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

// PStdev is Python's statistics.pstdev(values): the standard deviation of the whole population. NaN when a value is
// not finite, where Python raises ValueError.
func PStdev(values []float64) float64 {
	needs(values, 1, "PStdev")
	return deviation(values, len(values))
}

// Stdev is Python's statistics.stdev(values): the standard deviation of a sample. NaN when a value is not finite.
func Stdev(values []float64) float64 {
	needs(values, 2, "Stdev")
	return deviation(values, len(values)-1)
}

func needs(values []float64, least int, name string) {
	if len(values) < least {
		panic("pynum: " + name + " of too few values")
	}
}

// notFinite gives the sum of the values that are infinite or NaN, when there is one.
func notFinite(values []float64) (sum float64, found bool) {
	for _, x := range values {
		if math.IsInf(x, 0) || math.IsNaN(x) {
			sum += x
			found = true
		}
	}
	return sum, found
}

// deviation is the square root of the squares' exact mean over divisor, rounded once.
func deviation(values []float64, divisor int) float64 {
	if _, found := notFinite(values); found {
		return math.NaN()
	}
	sum, squares, exponent := exactSums(values, true)
	n := big.NewInt(int64(len(values)))
	// n*sum(x²) - sum(x)², over n*divisor, times 2^(2*exponent).
	squares.Mul(squares, n)
	squares.Sub(squares, sum.Mul(sum, sum))
	return sqrtRatio(squares, n.Mul(n, big.NewInt(int64(divisor))), 2*exponent)
}

// exactSums gives the sum of the values, and of their squares when asked, as whole numbers of 2^exponent (of
// 2^(2*exponent) for the squares).
func exactSums(values []float64, withSquares bool) (sum, squares *big.Int, exponent int) {
	exponent = math.MaxInt
	for _, x := range values {
		if x != 0 {
			_, e := math.Frexp(x)
			exponent = min(exponent, e-53)
		}
	}
	sum, squares = new(big.Int), new(big.Int)
	if exponent == math.MaxInt {
		return sum, squares, 0
	}
	term := new(big.Int)
	for _, x := range values {
		if x == 0 {
			continue
		}
		fraction, e := math.Frexp(x)
		term.SetInt64(int64(math.Ldexp(fraction, 53)))
		term.Lsh(term, uint(e-53-exponent))
		sum.Add(sum, term)
		if withSquares {
			squares.Add(squares, term.Mul(term, term))
		}
	}
	return sum, squares, exponent
}

// ratio is numerator/denominator * 2^exponent as the nearest double.
func ratio(numerator, denominator *big.Int, exponent int) float64 {
	scaled := new(big.Int)
	if exponent >= 0 {
		numerator = scaled.Lsh(numerator, uint(exponent))
	} else {
		denominator = scaled.Lsh(denominator, uint(-exponent))
	}
	x, _ := new(big.Rat).SetFrac(numerator, denominator).Float64()
	return x
}

// sqrtRatio is the square root of numerator/denominator * 2^exponent as the nearest double.
func sqrtRatio(numerator, denominator *big.Int, exponent int) float64 {
	if numerator.Sign() == 0 {
		return 0
	}
	n, m := new(big.Int).Set(numerator), new(big.Int).Set(denominator)
	if exponent >= 0 {
		n.Lsh(n, uint(exponent))
	} else {
		m.Lsh(m, uint(-exponent))
	}
	// Two bits more than a double holds, the last one set when anything is left under it: rounding that once more is
	// rounding the root itself.
	const width = 2*53 + 3
	q := int(FloorDivInt(int64(n.BitLen()-m.BitLen()-width), 2))
	if q >= 0 {
		m.Lsh(m, uint(2*q))
	} else {
		n.Lsh(n, uint(-2*q))
	}
	root := new(big.Int).Sqrt(new(big.Int).Quo(n, m))
	if check := new(big.Int).Mul(root, root); check.Mul(check, m).Cmp(n) != 0 {
		root.SetBit(root, 0, 1)
	}
	return ratio(root, big.NewInt(1), q)
}

// NormalCDF is Python's statistics.NormalDist().cdf(x): the chance that a standard normal draw is x at most.
func NormalCDF(x float64) float64 {
	return float64(0.5 * Erfc((0-x)/math.Sqrt2))
}

// NormalInvCDF is Python's statistics.NormalDist().inv_cdf(p), for p between 0 and 1, both left out: Python raises
// StatisticsError for the others, which give NaN here. Wichura's algorithm AS241.
func NormalInvCDF(p float64) float64 {
	if !(p > 0 && p < 1) {
		return math.NaN()
	}
	q := p - 0.5
	if math.Abs(q) <= 0.425 {
		r := 0.180625 - float64(q*q)
		return float64(polynomial(r, &centralTop)*q) / polynomial(r, &centralBottom)
	}
	r := p
	if q > 0 {
		r = 1 - p
	}
	r = math.Sqrt(-Log(r))
	var x float64
	if r <= 5 {
		r -= 1.6
		x = polynomial(r, &nearTop) / polynomial(r, &nearBottom)
	} else {
		r -= 5
		x = polynomial(r, &farTop) / polynomial(r, &farBottom)
	}
	if q < 0 {
		return -x
	}
	return x
}

// polynomial is c[0]*r^7 + ... + c[7], by Horner's rule.
func polynomial(r float64, c *[8]float64) float64 {
	value := c[0]
	for _, next := range c[1:] {
		value = float64(value*r) + next
	}
	return value
}

var (
	centralTop = [8]float64{
		2.5090809287301226727e+3, 3.3430575583588128105e+4, 6.7265770927008700853e+4, 4.5921953931549871457e+4,
		1.3731693765509461125e+4, 1.9715909503065514427e+3, 1.3314166789178437745e+2, 3.3871328727963666080e+0,
	}
	centralBottom = [8]float64{
		5.2264952788528545610e+3, 2.8729085735721942674e+4, 3.9307895800092710610e+4, 2.1213794301586595867e+4,
		5.3941960214247511077e+3, 6.8718700749205790830e+2, 4.2313330701600911252e+1, 1.0,
	}
	nearTop = [8]float64{
		7.74545014278341407640e-4, 2.27238449892691845833e-2, 2.41780725177450611770e-1, 1.27045825245236838258e+0,
		3.64784832476320460504e+0, 5.76949722146069140550e+0, 4.63033784615654529590e+0, 1.42343711074968357734e+0,
	}
	nearBottom = [8]float64{
		1.05075007164441684324e-9, 5.47593808499534494600e-4, 1.51986665636164571966e-2, 1.48103976427480074590e-1,
		6.89767334985100004550e-1, 1.67638483018380384940e+0, 2.05319162663775882187e+0, 1.0,
	}
	farTop = [8]float64{
		2.01033439929228813265e-7, 2.71155556874348757815e-5, 1.24266094738807843860e-3, 2.65321895265761230930e-2,
		2.96560571828504891230e-1, 1.78482653991729133580e+0, 5.46378491116411436990e+0, 6.65790464350110377720e+0,
	}
	farBottom = [8]float64{
		2.04426310338993978564e-15, 1.42151175831644588870e-7, 1.84631831751005468180e-5, 7.86869131145613259100e-4,
		1.48753612908506148525e-2, 1.36929880922735805310e-1, 5.99832206555887937690e-1, 1.0,
	}
)
