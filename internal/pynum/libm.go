package pynum

import "math"

// Log, Exp, Pow, Log10 and Erfc are the C library's, on the machine WATA's Python runs on: glibc 2.41 on an x86-64
// processor that has fused multiply-add. Go's own math.Log, math.Exp, math.Pow and math.Erfc are other algorithms,
// and give another last digit now and then.
//
// Log, Exp and Pow follow ARM's optimized-routines, which glibc took (sysdeps/ieee754/dbl-64/e_log.c, e_exp.c,
// e_pow.c). glibc builds them a second time for processors with fused multiply-add, where the compiler fuses each
// product that is only added to something in the same stretch of code: those are the math.FMA below, and every other
// operation is rounded on its own. Log10 and Erfc (e_log10.c, s_erf.c, from Sun's fdlibm) are built once, with
// nothing fused.
//
// Go may fuse x*y + z by itself on an ARM processor: a product that must be rounded on its own is written float64(x*y).
//
// Copyright (c) 2018-2020, Arm Limited (Log, Exp, Pow). SPDX-License-Identifier: MIT
//
// Copyright (C) 1993 by Sun Microsystems, Inc. All rights reserved (Log10, Erfc). Developed at SunPro, a Sun
// Microsystems, Inc. business. Permission to use, copy, modify, and distribute this software is freely granted,
// provided that this notice is preserved.

const (
	signBit      = 1 << 63
	exponentBits = 0x7ff << 52
)

// Log is Python's math.log(x) for x > 0. Python raises ValueError for the others: 0 gives -Inf here, a negative NaN.
func Log(x float64) float64 {
	const (
		low  = 0x3fee000000000000 // 1 - 1/16
		high = 0x3ff1090000000000 // 1 + 0x1.09p-4
		off  = 0x3fe6000000000000
	)
	bits := math.Float64bits(x)
	if bits-low < high-low {
		if x == 1 {
			return 0
		}
		r := x - 1
		r2 := float64(r * r)
		r3 := float64(r * r2)
		b := &logPoly1
		p := math.FMA(r3, b[10], math.FMA(r2, b[9], math.FMA(r, b[8], b[7])))
		p = math.FMA(r3, p, math.FMA(r2, b[6], math.FMA(r, b[5], b[4])))
		p = math.FMA(r3, p, math.FMA(r2, b[3], math.FMA(r, b[2], b[1])))
		w := float64(r * 0x1p27)
		rHi := r + w - w
		rLo := r - rHi
		w = float64(float64(rHi*rHi) * b[0])
		hi := r + w
		lo := r - hi + w
		lo = math.FMA(float64(b[0]*rLo), rHi+r, lo)
		return math.FMA(r3, p, lo) + hi
	}
	if top := bits >> 52; top-0x001 >= 0x7ff-0x001 {
		switch {
		case bits<<1 == 0:
			return math.Inf(-1)
		case bits == exponentBits:
			return x
		case bits&signBit != 0 || bits&exponentBits == exponentBits:
			return math.NaN()
		}
		// Under the smallest normal number: scaled up, its exponent taken back.
		bits = math.Float64bits(x*0x1p52) - 52<<52
	}
	// x = 2^k z, z in the table's step i.
	t := bits - off
	i := t >> (52 - 7) % 128
	k := float64(int64(t) >> 52)
	z := math.Float64frombits(bits - t&(0xfff<<52))
	step := &logTable[i]
	r := math.FMA(z, step.invC, -1)
	w := math.FMA(k, logLn2Hi, step.logC)
	hi := w + r
	lo := math.FMA(k, logLn2Lo, w-hi+r)
	r2 := float64(r * r)
	a := &logPoly
	p := math.FMA(r2, math.FMA(r, a[4], a[3]), math.FMA(r, a[2], a[1]))
	return math.FMA(float64(r*r2), p, math.FMA(r2, a[0], lo)) + hi
}

// top12 is the sign and the exponent of x.
func top12(x float64) uint32 { return uint32(math.Float64bits(x) >> 52) }

const (
	top12Tiny  = 0x3c9 // 2^-54
	top12Large = 0x408 // 512
	top12Huge  = 0x409 // 1024
)

// Exp is Python's math.exp(x), +Inf where Python raises OverflowError.
func Exp(x float64) float64 {
	top := top12(x) & 0x7ff
	if top-top12Tiny >= top12Large-top12Tiny {
		if top-top12Tiny >= 0x80000000 {
			return 1 + x
		}
		if top >= top12Huge {
			switch {
			case math.IsInf(x, -1):
				return 0
			case top >= 0x7ff:
				return 1 + x
			case math.Signbit(x):
				return 0
			}
			return math.Inf(1)
		}
		top = 0
	}
	r, step := expReduced(x)
	return expOf(r, step, 0, top == 0)
}

// expReduced writes x as step*ln2/128 + r.
func expReduced(x float64) (r float64, step uint64) {
	k := math.FMA(expInvLn2N, x, expShift)
	step = math.Float64bits(k)
	k -= expShift
	return math.FMA(k, expNegLn2LoN, math.FMA(k, expNegLn2HiN, x)), step
}

// expOf is 2^(step/128) * exp(r), negative when sign is powNegative. far says that its exponent may be out of a
// double's range.
func expOf(r float64, step, sign uint64, far bool) float64 {
	i := 2 * (step % 128)
	tail := math.Float64frombits(expTable[i])
	scale := expTable[i+1] + (step+sign)<<(52-7)
	r2 := float64(r * r)
	c := &expPoly
	more := math.FMA(r2, math.FMA(r, c[1], c[0]), tail+r)
	more = math.FMA(float64(r2*r2), math.FMA(r, c[3], c[2]), more)
	if far {
		return expFar(more, scale, step)
	}
	s := math.Float64frombits(scale)
	return math.FMA(s, more, s)
}

// expFar is s + s*more where s, or the result, is out of a double's range.
func expFar(more float64, scale, step uint64) float64 {
	if step&0x80000000 == 0 {
		s := math.Float64frombits(scale - 1009<<52)
		return float64(0x1p1009 * math.FMA(s, more, s))
	}
	scale += 1022 << 52
	s := math.Float64frombits(scale)
	// Not fused: the product serves twice, the second time past a branch, and the compiler then leaves it alone.
	product := float64(s * more)
	y := s + product
	if math.Abs(y) < 1 {
		// Rounded once to the few digits a subnormal number has.
		one := 1.0
		if y < 0 {
			one = -1
		}
		lo := s - y + product
		hi := one + y
		lo = one - hi + y + lo
		y = hi + lo - one
		if y == 0 {
			y = math.Float64frombits(scale & signBit)
		}
	}
	return float64(0x1p-1022 * y)
}

// powNegative makes expOf's result negative: added to the step, it reaches the sign's bit.
const powNegative = 0x800 << 7

// Pow is the C library's pow(x, y), which Python's x ** y is for floats: a negative x with a y that is no whole
// number gives NaN here and a complex number there, and 0 to a negative power +Inf here, ZeroDivisionError there.
func Pow(x, y float64) float64 {
	xBits, yBits := math.Float64bits(x), math.Float64bits(y)
	sign := uint64(0)
	xTop, yTop := top12(x), top12(y)
	if xTop-0x001 >= 0x7ff-0x001 || yTop&0x7ff-0x3be >= 0x43e-0x3be {
		if isZeroInfNaN(yBits) || isZeroInfNaN(xBits) {
			// Go's own answers to these are C's.
			return math.Pow(x, y)
		}
		if xBits&signBit != 0 {
			switch wholeness(yBits) {
			case notWhole:
				return math.NaN()
			case odd:
				sign = powNegative
			}
			xBits &^= signBit
			xTop &= 0x7ff
		}
		if yTop&0x7ff-0x3be >= 0x43e-0x3be {
			one := math.Float64bits(1)
			switch {
			case xBits == one:
				return 1
			case yTop&0x7ff < 0x3be: // y so small that x^y is 1 + y*log(x)
				if xBits > one {
					return 1 + y
				}
				return 1 - y
			case (xBits > one) == (yTop < 0x800):
				return math.Inf(1)
			}
			return 0
		}
		if xTop == 0 {
			xBits = math.Float64bits(x*0x1p52)&^signBit - 52<<52
		}
	}
	hi, lo := powLog(xBits)
	eHi := float64(y * hi)
	eLo := math.FMA(y, lo, math.FMA(y, hi, -eHi))

	top := top12(eHi) & 0x7ff
	if top-top12Tiny >= top12Large-top12Tiny {
		if top-top12Tiny >= 0x80000000 {
			if sign != 0 {
				return -(1 + eHi)
			}
			return 1 + eHi
		}
		if top >= top12Huge {
			result := 0.0
			if !math.Signbit(eHi) {
				result = math.Inf(1)
			}
			if sign != 0 {
				result = -result
			}
			return result
		}
		top = 0
	}
	r, step := expReduced(eHi)
	return expOf(r+eLo, step, sign, top == 0)
}

// powLog is log(x), and what its last digit leaves out, for the bits of a positive x.
func powLog(bits uint64) (y, tail float64) {
	const off = 0x3fe6955500000000
	t := bits - off
	i := t >> (52 - 7) % 128
	k := float64(int64(t) >> 52)
	z := math.Float64frombits(bits - t&(0xfff<<52))
	step := &powTable[i]
	r := math.FMA(z, step.invC, -1)
	t1 := math.FMA(k, logLn2Hi, step.logC)
	t2 := t1 + r
	lo1 := math.FMA(k, logLn2Lo, step.logCTail)
	lo2 := t1 - t2 + r
	a := &powPoly
	ar := float64(a[0] * r)
	ar2 := float64(r * ar)
	ar3 := float64(r * ar2)
	hi := t2 + ar2
	lo3 := math.FMA(ar, r, -ar2)
	lo4 := t2 - hi + ar2
	p := math.FMA(ar2, math.FMA(r, a[6], a[5]), math.FMA(r, a[4], a[3]))
	p = math.FMA(ar2, p, math.FMA(r, a[2], a[1]))
	lo := math.FMA(ar3, p, lo1+lo2+lo3+lo4)
	y = hi + lo
	return y, hi - y + lo
}

func isZeroInfNaN(bits uint64) bool { return 2*bits-1 >= 2*exponentBits-1 }

type whole int

const (
	notWhole whole = iota
	odd
	even
)

// wholeness says whether the finite, non-zero number of these bits is a whole number, and which kind.
func wholeness(bits uint64) whole {
	e := bits >> 52 & 0x7ff
	switch {
	case e < 0x3ff:
		return notWhole
	case e > 0x3ff+52:
		return even
	case bits&(1<<(0x3ff+52-e)-1) != 0:
		return notWhole
	case bits&(1<<(0x3ff+52-e)) != 0:
		return odd
	}
	return even
}

// Log10 is Python's math.log10(x) for x > 0; as Log, it gives -Inf and NaN where Python raises ValueError.
func Log10(x float64) float64 {
	const (
		ivln10 = 4.34294481903251816668e-01
		hi     = 3.01029995663611771306e-01
		lo     = 3.69423907715893078616e-13
	)
	if !(x > 0) || math.IsInf(x, 1) {
		return Log(x)
	}
	k := 0
	if x < 0x1p-1022 {
		k = -54
		x *= 0x1p54
	}
	bits := math.Float64bits(x)
	k += int(bits>>52) - 1023
	i := 0
	if k < 0 {
		i = 1
	}
	y := float64(k + i)
	x = math.Float64frombits(bits&(1<<52-1) | uint64(0x3ff-i)<<52)
	z := float64(y*lo) + float64(ivln10*Log(x))
	return z + float64(y*hi)
}

// Erfc is Python's math.erfc(x).
func Erfc(x float64) float64 {
	const erx = 0x1.b0ac16p-1 // 0.845..., what erf is near at 1
	bits := math.Float64bits(x)
	high := uint32(bits >> 32 & 0x7fffffff)
	negative := math.Signbit(x)
	switch {
	case high >= 0x7ff00000: // NaN stays NaN, the infinities give 0 and 2
		if negative {
			return 2 + 1/x
		}
		return 1 / x

	case high < 0x3feb0000: // |x| < 0.84375
		if high < 0x3c700000 { // |x| < 2^-56
			return 1 - x
		}
		z := float64(x * x)
		z2 := float64(z * z)
		z4 := float64(z2 * z2)
		r := horner2(z, erfcPP[0], erfcPP[1]) + float64(z2*horner2(z, erfcPP[2], erfcPP[3])) + float64(z4*erfcPP[4])
		s := horner2(z, 1, erfcQQ[1]) + float64(z2*horner2(z, erfcQQ[2], erfcQQ[3])) +
			float64(z4*horner2(z, erfcQQ[4], erfcQQ[5]))
		y := r / s
		if negative || high < 0x3fd00000 { // x < 1/4
			return 1 - (x + float64(x*y))
		}
		r = float64(x * y)
		r += x - 0.5
		return 0.5 - r

	case high < 0x3ff40000: // 0.84375 <= |x| < 1.25
		s := math.Abs(x) - 1
		s2 := float64(s * s)
		s4 := float64(s2 * s2)
		s6 := float64(s4 * s2)
		p := horner2(s, erfcPA[0], erfcPA[1]) + float64(s2*horner2(s, erfcPA[2], erfcPA[3])) +
			float64(s4*horner2(s, erfcPA[4], erfcPA[5])) + float64(s6*erfcPA[6])
		q := horner2(s, 1, erfcQA[1]) + float64(s2*horner2(s, erfcQA[2], erfcQA[3])) +
			float64(s4*horner2(s, erfcQA[4], erfcQA[5])) + float64(s6*erfcQA[6])
		if negative {
			return 1 + (erx + p/q)
		}
		return 1 - erx - p/q

	case high < 0x403c0000: // |x| < 28
		a := math.Abs(x)
		s := 1 / float64(a*a)
		s2 := float64(s * s)
		s4 := float64(s2 * s2)
		s6 := float64(s4 * s2)
		var p, q float64
		if high < 0x4006db6d { // |x| < 1/0.35
			s8 := float64(s4 * s4)
			p = horner2(s, erfcRA[0], erfcRA[1]) + float64(s2*horner2(s, erfcRA[2], erfcRA[3])) +
				float64(s4*horner2(s, erfcRA[4], erfcRA[5])) + float64(s6*horner2(s, erfcRA[6], erfcRA[7]))
			q = horner2(s, 1, erfcSA[1]) + float64(s2*horner2(s, erfcSA[2], erfcSA[3])) +
				float64(s4*horner2(s, erfcSA[4], erfcSA[5])) + float64(s6*horner2(s, erfcSA[6], erfcSA[7])) +
				float64(s8*erfcSA[8])
		} else {
			if negative && high >= 0x40180000 { // x < -6
				return 2
			}
			p = horner2(s, erfcRB[0], erfcRB[1]) + float64(s2*horner2(s, erfcRB[2], erfcRB[3])) +
				float64(s4*horner2(s, erfcRB[4], erfcRB[5])) + float64(s6*erfcRB[6])
			q = horner2(s, 1, erfcSB[1]) + float64(s2*horner2(s, erfcSB[2], erfcSB[3])) +
				float64(s4*horner2(s, erfcSB[4], erfcSB[5])) + float64(s6*horner2(s, erfcSB[6], erfcSB[7]))
		}
		z := math.Float64frombits(math.Float64bits(a) &^ 0xffffffff)
		r := float64(Exp(float64(-z*z)-0.5625) * Exp(float64((z-a)*(z+a))+p/q))
		if negative {
			return 2 - r/a
		}
		return r / a
	}
	if negative {
		return 2
	}
	return 0
}

// horner2 is a + s*b, the product rounded on its own.
func horner2(s, a, b float64) float64 { return a + float64(s*b) }

// The coefficients of fdlibm's erf and erfc, by range of |x|. The denominators' first, 1, is written where it is used.
var (
	erfcPP = [...]float64{
		1.28379167095512558561e-01, -3.25042107247001499370e-01, -2.84817495755985104766e-02,
		-5.77027029648944159157e-03, -2.37630166566501626084e-05,
	}
	erfcQQ = [...]float64{
		0, 3.97917223959155352819e-01, 6.50222499887672944485e-02, 5.08130628187576562776e-03,
		1.32494738004321644526e-04, -3.96022827877536812320e-06,
	}
	erfcPA = [...]float64{
		-2.36211856075265944077e-03, 4.14856118683748331666e-01, -3.72207876035701323847e-01,
		3.18346619901161753674e-01, -1.10894694282396677476e-01, 3.54783043256182359371e-02,
		-2.16637559486879084300e-03,
	}
	erfcQA = [...]float64{
		0, 1.06420880400844228286e-01, 5.40397917702171048937e-01, 7.18286544141962662868e-02,
		1.26171219808761642112e-01, 1.36370839120290507362e-02, 1.19844998467991074170e-02,
	}
	erfcRA = [...]float64{
		-9.86494403484714822705e-03, -6.93858572707181764372e-01, -1.05586262253232909814e+01,
		-6.23753324503260060396e+01, -1.62396669462573470355e+02, -1.84605092906711035994e+02,
		-8.12874355063065934246e+01, -9.81432934416914548592e+00,
	}
	erfcSA = [...]float64{
		0, 1.96512716674392571292e+01, 1.37657754143519042600e+02, 4.34565877475229228821e+02,
		6.45387271733267880336e+02, 4.29008140027567833386e+02, 1.08635005541779435134e+02,
		6.57024977031928170135e+00, -6.04244152148580987438e-02,
	}
	erfcRB = [...]float64{
		-9.86494292470009928597e-03, -7.99283237680523006574e-01, -1.77579549177547519889e+01,
		-1.60636384855821916062e+02, -6.37566443368389627722e+02, -1.02509513161107724954e+03,
		-4.83519191608651397019e+02,
	}
	erfcSB = [...]float64{
		0, 3.03380607434824582924e+01, 3.25792512996573918826e+02, 1.53672958608443695994e+03,
		3.19985821950859553908e+03, 2.55305040643316442583e+03, 4.74528541206955367215e+02,
		-2.24409524465858183362e+01,
	}
)
