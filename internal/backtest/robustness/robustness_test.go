package robustness

import (
	"fmt"
	"math"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/reference"
)

// written is an answer as Python writes it in a file.
func written(answer any) string {
	return string(pyjson.MustMarshal(answer, pyjson.Style{Compact: true}))
}

// read is a question's text as JSON holds it.
func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func results(t *testing.T, text string) []float64 {
	t.Helper()
	listed := read(t, text).([]any)
	days := make([]float64, len(listed))
	for i, one := range listed {
		days[i], _ = pyjson.Number(one)
	}
	return days
}

func curves(t *testing.T, text string) []Curve {
	t.Helper()
	listed := read(t, text).([]any)
	found := make([]Curve, len(listed))
	for i, one := range listed {
		found[i] = Curve{}
		for day, percent := range one.(*pyjson.Object).All() {
			found[i][day], _ = pyjson.Number(percent)
		}
	}
	return found
}

func TestTheRiskTakenIsPythons(t *testing.T) {
	type question struct {
		Days   string           `json:"days"`
		Trades string           `json:"trades"`
		Sharpe *reference.Float `json:"sharpe"`
		Want   string           `json:"want"`
	}
	reference.Each(t, "risk", func(c question) error {
		var trades []Trade
		for _, one := range read(t, c.Trades).([]any) {
			row := one.(*pyjson.Object)
			var trade Trade
			trade.Result, _ = pyjson.Number(row.Get("performance_percent"))
			trade.Best, _ = pyjson.Number(row.Get("max_performance_percent"))
			trade.Held, _ = pyjson.Whole(row.Get("holding_seconds"))
			trades = append(trades, trade)
		}
		days := results(t, c.Days)
		if got := written(Risk(days, trades)); got != c.Want {
			return reference.Different(c.Days+" "+c.Trades, got, c.Want)
		}
		if ratio, found := DailySharpe(days); found != (c.Sharpe != nil) || found && !c.Sharpe.Is(ratio) {
			return reference.Different("the ratio of "+c.Days, ratio, c.Sharpe)
		}
		return nil
	})
}

func TestASweepIsWalkedForwardAsPythonDoes(t *testing.T) {
	type question struct {
		Curves string `json:"curves"`
		Train  int    `json:"train"`
		Test   int    `json:"test"`
		Values string `json:"values"`
		Want   string `json:"want"`
	}
	reference.Each(t, "walk_forward", func(c question) error {
		var values [][]any
		if listed, is := read(t, c.Values).([]any); is {
			for _, one := range listed {
				values = append(values, one.([]any))
			}
		}
		if got := written(WalkForward(curves(t, c.Curves), c.Train, c.Test, values)); got != c.Want {
			return reference.Different(fmt.Sprintf("%d then %d of %s", c.Train, c.Test, c.Curves), got, c.Want)
		}
		return nil
	})
}

func TestTheChanceOfOverfittingIsPythons(t *testing.T) {
	type question struct {
		Curves string `json:"curves"`
		Want   string `json:"want"`
	}
	reference.Each(t, "overfitting", func(c question) error {
		if got := written(Overfitting(curves(t, c.Curves))); got != c.Want {
			return reference.Different(c.Curves, got, c.Want)
		}
		return nil
	})
}

func TestADeflatedSharpeRatioIsPythons(t *testing.T) {
	type question struct {
		Days   string             `json:"days"`
		Trials int                `json:"trials"`
		Others []*reference.Float `json:"others"`
		Want   string             `json:"want"`
	}
	reference.Each(t, "deflated", func(c question) error {
		var others []float64
		for _, one := range c.Others {
			if one != nil {
				others = append(others, float64(*one))
			}
		}
		if got := written(DeflatedSharpe(results(t, c.Days), c.Trials, others).Object()); got != c.Want {
			return reference.Different(fmt.Sprintf("%d trials, %s", c.Trials, c.Days), got, c.Want)
		}
		return nil
	})
}

// The same before it is rounded, but for the last digits: they are the C library's, and pynum's own tests hold them.
func TestTheChanceBehindADeflatedRatioIsPythons(t *testing.T) {
	type question struct {
		Sharpe   reference.Float  `json:"sharpe"`
		Days     int              `json:"days"`
		Trials   int              `json:"trials"`
		Variance reference.Float  `json:"variance"`
		Skew     reference.Float  `json:"skew"`
		Kurtosis reference.Float  `json:"kurtosis"`
		Best     reference.Float  `json:"best"`
		Want     *reference.Float `json:"want"`
	}
	near := func(got float64, want reference.Float) bool {
		return math.Abs(got-float64(want)) <= 1e-12*math.Max(1e-3, math.Abs(float64(want)))
	}
	reference.Each(t, "chance", func(c question) error {
		if got := expectedBest(c.Trials, float64(c.Variance)); !near(got, c.Best) {
			return reference.Different(fmt.Sprintf("the best of %d trials", c.Trials), got, c.Best)
		}
		got, found := deflated(float64(c.Sharpe), c.Days, c.Trials, float64(c.Variance), float64(c.Skew), float64(c.Kurtosis))
		if found != (c.Want != nil) || found && !near(got, *c.Want) {
			return reference.Different(fmt.Sprintf("%+v", c), got, c.Want)
		}
		return nil
	})
}

// Bailey and López de Prado's own example: 2.5 a year over 1,250 days, 100 trials whose ratios vary by 0.5 a year, a skewness
// of -3 and a kurtosis of 10.
func TestTheDeflatedRatioOfThePaper(t *testing.T) {
	probability, found := deflated(2.5/math.Sqrt(250), 1250, 100, 0.5/250, -3, 10)
	if !found || math.Abs(probability-0.9004) > 1e-4 {
		t.Errorf("%v, %v: the paper says 0.9004", probability, found)
	}
	if one, ten, many := expectedBest(1, 0.01), expectedBest(10, 0.01), expectedBest(100, 0.01); one != 0 || ten <= one || many <= ten {
		t.Errorf("the best that 1, 10 and 100 trials without an edge show: %v, %v, %v", one, ten, many)
	}
}

func TestTheDaysDrawnAgainArePythons(t *testing.T) {
	type question struct {
		Days     string `json:"days"`
		Drawdown string `json:"drawdown"`
		Without  string `json:"without_best"`
	}
	reference.Each(t, "redrawn", func(c question) error {
		days := results(t, c.Days)
		if got := written(MonteCarlo(days)); got != c.Drawdown {
			return reference.Different(c.Days, got, c.Drawdown)
		}
		if got := written(WithoutBest(days)); got != c.Without {
			return reference.Different(c.Days, got, c.Without)
		}
		return nil
	})
}

// A run of a year, and a sweep of as many combinations as one may try.
func BenchmarkARunsRobustness(b *testing.B) {
	draw := pyrand.New(1)
	year := make([]float64, 250)
	for i := range year {
		year[i] = draw.Uniform(-4, 4)
	}
	sweep := make([]Curve, 64)
	for i := range sweep {
		sweep[i] = Curve{}
		for day := range year {
			sweep[i][fmt.Sprintf("%03d", day)] = draw.Uniform(-4, 4)
		}
	}
	b.Run("monte carlo", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			MonteCarlo(year)
		}
	})
	b.Run("overfitting", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			Overfitting(sweep)
		}
	})
	b.Run("walk forward", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			WalkForward(sweep, 20, 5, nil)
		}
	})
}
