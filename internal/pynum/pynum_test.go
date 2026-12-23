package pynum

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestRoundingIsPythons(t *testing.T) {
	type rounding struct {
		X      reference.Float `json:"x"`
		Digits int             `json:"digits"`
		Want   reference.Float `json:"want"`
	}
	reference.Each(t, "round", func(c rounding) error {
		if got := Round(float64(c.X), c.Digits); !c.Want.Is(got) {
			return reference.Different(fmt.Sprintf("round(%v, %d)", float64(c.X), c.Digits), got, c.Want)
		}
		return nil
	})
	type whole struct {
		X    reference.Float `json:"x"`
		Want int64           `json:"want"`
	}
	reference.Each(t, "round_int", func(c whole) error {
		if got := RoundInt(float64(c.X)); got != c.Want {
			return reference.Different(fmt.Sprintf("round(%v)", float64(c.X)), got, c.Want)
		}
		return nil
	})
}

// The quick way is taken for nearly every figure: it must never give another double than the text does.
func TestTheQuickRoundingIsTheExactOne(t *testing.T) {
	draw := rand.New(rand.NewPCG(1, 2))
	quick := 0
	for i := range 400_000 {
		digits := i % len(tens)
		var x float64
		switch i % 4 {
		case 0:
			x = draw.Float64()*40000 - 20000
		case 1: // a tie, or a double or two away from one
			x = (float64(draw.IntN(2_000_000)-1_000_000) + 0.5) / tens[digits]
			for range draw.IntN(3) {
				x = math.Nextafter(x, math.Inf(draw.IntN(2)*2-1))
			}
		case 2:
			x = (draw.Float64() - 0.5) * math.Pow(10, float64(draw.IntN(40)-20))
		default:
			x = math.Float64frombits(draw.Uint64())
		}
		got, sure := roundAwayFromTies(x, tens[digits])
		if !sure {
			continue
		}
		quick++
		want, err := strconv.ParseFloat(strconv.FormatFloat(x, 'f', digits, 64), 64)
		if err != nil {
			t.Fatal(err)
		}
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("round(%v, %d) is %v, not %v", x, digits, want, got)
		}
	}
	if quick < 200_000 {
		t.Errorf("only %d of the roundings were quick", quick)
	}
}

func BenchmarkRound(b *testing.B) {
	x := 12.3456789
	for b.Loop() {
		x = 12.3456789 + Round(x, 2)/1e9
	}
}

func TestANumberSaysHowItWasWritten(t *testing.T) {
	for want, n := range map[string]Number{"0": {}, "-15": Whole(-15), "-15.0": Real(-15), "1.25": Real(1.25), "1e+21": Real(1e21)} {
		if n.String() != want {
			t.Errorf("%s is said %s", want, n)
		}
	}
	if Whole(-15).Float() != Real(-15).Float() || !Whole(7).IsWhole() || Real(7).IsWhole() {
		t.Error("a number changes with the way it is written")
	}
}

func TestDivisionIsPythons(t *testing.T) {
	type division struct {
		X         reference.Float `json:"x"`
		Y         reference.Float `json:"y"`
		Quotient  reference.Float `json:"quotient"`
		Remainder reference.Float `json:"remainder"`
	}
	reference.Each(t, "divmod", func(c division) error {
		x, y := float64(c.X), float64(c.Y)
		if got := FloorDiv(x, y); !c.Quotient.Is(got) {
			return reference.Different(fmt.Sprintf("%v // %v", x, y), got, c.Quotient)
		}
		if got := Mod(x, y); !c.Remainder.Is(got) {
			return reference.Different(fmt.Sprintf("%v %% %v", x, y), got, c.Remainder)
		}
		return nil
	})
	type whole struct {
		A         int64 `json:"a"`
		B         int64 `json:"b"`
		Quotient  int64 `json:"quotient"`
		Remainder int64 `json:"remainder"`
	}
	reference.Each(t, "divmod_int", func(c whole) error {
		if got := FloorDivInt(c.A, c.B); got != c.Quotient {
			return reference.Different(fmt.Sprintf("%d // %d", c.A, c.B), got, c.Quotient)
		}
		if got := ModInt(c.A, c.B); got != c.Remainder {
			return reference.Different(fmt.Sprintf("%d %% %d", c.A, c.B), got, c.Remainder)
		}
		return nil
	})
}

func TestSumsArePythons(t *testing.T) {
	type sum struct {
		Values reference.Floats `json:"values"`
		Want   reference.Float  `json:"want"`
	}
	for name, add := range map[string]func([]float64) float64{"sum": Sum, "fsum": FSum} {
		reference.Each(t, name, func(c sum) error {
			if got := add(c.Values.Values()); !c.Want.Is(got) {
				return reference.Different(fmt.Sprintf("%s(%v)", name, c.Values), got, c.Want)
			}
			return nil
		})
	}
}

func TestStatisticsArePythons(t *testing.T) {
	type figures struct {
		Values reference.Floats `json:"values"`
		Mean   reference.Float  `json:"mean"`
		FMean  reference.Float  `json:"fmean"`
		Median reference.Float  `json:"median"`
		PStdev reference.Float  `json:"pstdev"`
		Stdev  reference.Float  `json:"stdev"`
	}
	reference.Each(t, "statistics", func(c figures) error {
		values := c.Values.Values()
		for _, one := range []struct {
			name string
			of   func([]float64) float64
			want reference.Float
		}{
			{"mean", Mean, c.Mean}, {"fmean", FMean, c.FMean}, {"median", Median, c.Median},
			{"pstdev", PStdev, c.PStdev}, {"stdev", Stdev, c.Stdev},
		} {
			if got := one.of(values); !one.want.Is(got) {
				return reference.Different(fmt.Sprintf("%s(%v)", one.name, values), got, one.want)
			}
		}
		return nil
	})
}

// Python's sort is stable, and 0.0 and -0.0 are equal: a day that lost a few thousandths of a percent is -0.0 once
// rounded, and is the median day under that name when it came at the right place among the days without a trade.
func TestTheMedianKeepsTheZerosInTheOrderTheyCame(t *testing.T) {
	draw := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		values := make([]float64, 2*draw.IntN(40)+1)
		var zeros []float64
		below := 0
		for i := range values {
			values[i] = float64(draw.IntN(5) - 2)
			if values[i] == 0 {
				values[i] = math.Copysign(0, draw.Float64()-0.5)
				zeros = append(zeros, values[i])
			} else if values[i] < 0 {
				below++
			}
		}
		place := len(values)/2 - below
		if place < 0 || place >= len(zeros) {
			continue
		}
		if got := Median(values); math.Signbit(got) != math.Signbit(zeros[place]) {
			t.Fatalf("the median of %v is %v, not %v", values, got, zeros[place])
		}
	}
}

func TestNumbersAreWrittenAsPythonWritesThem(t *testing.T) {
	type text struct {
		X             reference.Float `json:"x"`
		Digits        int             `json:"digits"`
		Repr          string          `json:"repr"`
		Fixed         string          `json:"fixed"`
		Signed        string          `json:"signed"`
		Grouped       string          `json:"grouped"`
		General       string          `json:"general"`
		GeneralDigits string          `json:"general_digits"`
		Percent       string          `json:"percent"`
	}
	reference.Each(t, "text", func(c text) error {
		x := float64(c.X)
		for _, one := range []struct{ format, got, want string }{
			{"repr", Repr(x), c.Repr},
			{".nf", Fixed(x, c.Digits), c.Fixed},
			{"+.nf", Signed(x, c.Digits), c.Signed},
			{",.nf", Grouped(x, c.Digits), c.Grouped},
			{"g", General(x, 6), c.General},
			{".ng", General(x, c.Digits), c.GeneralDigits},
			{".n%", Percent(x, c.Digits), c.Percent},
		} {
			if one.got != one.want {
				return reference.Different(fmt.Sprintf("%x as %s (n = %d)", x, one.format, c.Digits), one.got, one.want)
			}
		}
		return nil
	})
	type whole struct {
		N    int64  `json:"n"`
		Want string `json:"want"`
	}
	reference.Each(t, "grouped_int", func(c whole) error {
		if got := GroupedInt(c.N); got != c.Want {
			return reference.Different(fmt.Sprintf("%d with its thousands apart", c.N), got, c.Want)
		}
		return nil
	})
}

func TestTheCLibrarysFunctionsAreTheImages(t *testing.T) {
	type logarithm struct {
		X     reference.Float `json:"x"`
		Log   reference.Float `json:"log"`
		Log10 reference.Float `json:"log10"`
	}
	reference.Each(t, "log", func(c logarithm) error {
		x := float64(c.X)
		if got := Log(x); !c.Log.Is(got) {
			return reference.Different(fmt.Sprintf("log(%x)", x), got, c.Log)
		}
		if got := Log10(x); !c.Log10.Is(got) {
			return reference.Different(fmt.Sprintf("log10(%x)", x), got, c.Log10)
		}
		return nil
	})
	type exponential struct {
		X    reference.Float `json:"x"`
		Want reference.Float `json:"want"`
	}
	reference.Each(t, "exp", func(c exponential) error {
		if got := Exp(float64(c.X)); !c.Want.Is(got) {
			return reference.Different(fmt.Sprintf("exp(%x)", float64(c.X)), got, c.Want)
		}
		return nil
	})
	type power struct {
		X    reference.Float `json:"x"`
		Y    reference.Float `json:"y"`
		Want reference.Float `json:"want"`
	}
	reference.Each(t, "pow", func(c power) error {
		if got := Pow(float64(c.X), float64(c.Y)); !c.Want.Is(got) {
			return reference.Different(fmt.Sprintf("%x ** %x", float64(c.X), float64(c.Y)), got, c.Want)
		}
		return nil
	})
	type curve struct {
		X      reference.Float `json:"x"`
		Erfc   reference.Float `json:"erfc"`
		CDF    reference.Float `json:"cdf"`
		P      reference.Float `json:"p"`
		InvCDF reference.Float `json:"inv_cdf"`
	}
	reference.Each(t, "normal", func(c curve) error {
		x := float64(c.X)
		if got := Erfc(x); !c.Erfc.Is(got) {
			return reference.Different(fmt.Sprintf("erfc(%x)", x), got, c.Erfc)
		}
		if got := NormalCDF(x); !c.CDF.Is(got) {
			return reference.Different(fmt.Sprintf("cdf(%x)", x), got, c.CDF)
		}
		if got := NormalInvCDF(float64(c.P)); !c.InvCDF.Is(got) {
			return reference.Different(fmt.Sprintf("inv_cdf(%x)", float64(c.P)), got, c.InvCDF)
		}
		return nil
	})
}

// What Python raises on, or what no question reaches.
func TestTheEdges(t *testing.T) {
	inf, nan := math.Inf(1), math.NaN()
	for _, one := range []struct {
		name      string
		got, want float64
	}{
		{"log 0", Log(0), -inf}, {"log of a negative", Log(-1), nan}, {"log inf", Log(inf), inf},
		{"log10 0", Log10(0), -inf}, {"log10 of a negative", Log10(-1), nan}, {"log10 inf", Log10(inf), inf},
		{"exp inf", Exp(inf), inf}, {"exp -inf", Exp(-inf), 0}, {"exp 1000", Exp(1000), inf}, {"exp -1000", Exp(-1000), 0},
		{"0 ** 0", Pow(0, 0), 1}, {"0 ** -1", Pow(0, -1), inf}, {"-8 ** 0.5", Pow(-8, 0.5), nan}, {"-2 ** 3", Pow(-2, 3), -8},
		{"erfc inf", Erfc(inf), 0}, {"erfc -inf", Erfc(-inf), 2},
		{"x // 0", FloorDiv(1, 0), nan}, {"inv_cdf 0", NormalInvCDF(0), nan}, {"inv_cdf 1", NormalInvCDF(1), nan},
		{"sum of nothing", Sum(nil), 0}, {"fsum of nothing", FSum(nil), 0},
		{"stdev with an infinity", Stdev([]float64{1, inf}), nan}, {"mean with an infinity", Mean([]float64{1, inf}), inf},
	} {
		if one.got != one.want && !(one.got != one.got && one.want != one.want) {
			t.Errorf("%s: %v, not %v", one.name, one.got, one.want)
		}
	}
	for name, f := range map[string]func([]float64) float64{"mean": Mean, "fmean": FMean, "median": Median, "pstdev": PStdev, "stdev": Stdev} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("the %s of nothing is not refused", name)
				}
			}()
			f(nil)
		}()
	}
}
