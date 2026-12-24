package figures

import (
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/reference"
)

// written is an answer as Python writes it in a file.
func written(answer any) string {
	return string(pyjson.MustMarshal(answer, pyjson.Style{Compact: true}))
}

func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// rows are the records of a question, each made from its row's values.
func rows[T any](t *testing.T, text string, made func(value func(place int) any) *T) []*T {
	t.Helper()
	listed := read(t, text).([]any)
	found := make([]*T, len(listed))
	for i, one := range listed {
		found[i] = made(func(place int) any { return one.([]any)[place] })
	}
	return found
}

func number(value any) float64 {
	x, _ := pyjson.Number(value)
	return x
}

func whole(value any) int {
	n, _ := pyjson.Whole(value)
	return int(n)
}

func text(value any) string {
	said, _ := value.(string)
	return said
}

func texts(value any) []string {
	var found []string
	for _, one := range value.([]any) {
		found = append(found, one.(string))
	}
	return found
}

func TestTheFiguresOfTradesArePythons(t *testing.T) {
	type question struct {
		Trades  string `json:"trades"`
		Days    string `json:"days"`
		Entered int    `json:"entered"`
		Range   bool   `json:"range"`
		Want    string `json:"want"`
	}
	reference.Each(t, "trades", func(c question) error {
		trades := rows(t, c.Trades, func(value func(int) any) *simulated.Trade {
			return &simulated.Trade{
				Result: number(value(0)), Best: number(value(1)), Worst: number(value(2)), Held: int64(whole(value(3))),
				Exit: simulated.Exit{Group: text(value(4))},
			}
		})
		var days []*simulated.Day
		for i, percent := range read(t, c.Days).([]any) {
			day := &simulated.Day{Percent: number(percent)}
			if i < c.Entered {
				day.Entries = 1 + i%3
			}
			days = append(days, day)
		}
		if got := written(Of(trades, days, c.Range)); got != c.Want {
			return reference.Different(c.Trades+" "+c.Days, got, c.Want)
		}
		return nil
	})
}

func TestWhatTheAccountDidIsPythons(t *testing.T) {
	type question struct {
		Trades  string `json:"trades"`
		Days    string `json:"days"`
		Capital string `json:"capital"`
		Signals string `json:"signals"`
		Money   string `json:"money"`
		Curve   string `json:"curve"`
		Tallies string `json:"tallies"`
		RestsOn string `json:"rests_on"`
	}
	reference.Each(t, "account", func(c question) error {
		trades := rows(t, c.Trades, func(value func(int) any) *simulated.Trade {
			return &simulated.Trade{
				Cost: number(value(0)), ScalePercent: number(value(1)), Commission: number(value(2)), Flags: texts(value(3)),
			}
		})
		days := rows(t, c.Days, func(value func(int) any) *simulated.Day {
			return &simulated.Day{
				Day: text(value(0)), Percent: number(value(1)), Profit: number(value(2)), Equity: number(value(3)), Partial: value(4).(bool),
			}
		})
		signals := rows(t, c.Signals, func(value func(int) any) *simulated.Signal {
			return &simulated.Signal{
				Fate: text(value(0)), Source: text(value(1)), Rule: text(value(2)), TradeID: whole(value(3)),
				Refusals: make([]simulated.RefusedOrder, len(value(4).([]any))),
			}
		})
		capital, _ := pyjson.Kept(read(t, c.Capital))
		for _, one := range []struct {
			of        string
			got, want string
		}{
			{"the money", written(Money(trades, days, capital, signals)), c.Money},
			{"the curve", written(Curve(days)), c.Curve},
			{"the signals", written(Signals(signals)), c.Tallies},
			{"what it rests on", written(RestsOn(trades, signals, days)), c.RestsOn},
		} {
			if one.got != one.want {
				return reference.Different(one.of+" of "+c.Trades+" "+c.Days+" "+c.Signals+" "+c.Capital, one.got, one.want)
			}
		}
		return nil
	})
}

func TestWhereARunStandsAmongRandomOnesIsPythons(t *testing.T) {
	type question struct {
		Total     reference.Float  `json:"total"`
		Totals    reference.Floats `json:"totals"`
		Seed      int64            `json:"seed"`
		Entries   int              `json:"entries"`
		Want      string           `json:"want"`
		Histogram string           `json:"histogram"`
	}
	reference.Each(t, "random", func(c question) error {
		totals := c.Totals.Values()
		if got := written(AgainstRandom(float64(c.Total), totals, c.Seed, c.Entries)); got != c.Want {
			return reference.Different(fmt.Sprintf("%v among %v", c.Total, totals), got, c.Want)
		}
		if got := written(Histogram(totals)); got != c.Histogram {
			return reference.Different(fmt.Sprintf("the histogram of %v", totals), got, c.Histogram)
		}
		return nil
	})
}

func TestHowFarNoiseMovesATotalIsPythons(t *testing.T) {
	type question struct {
		Cells string `json:"cells"`
		Want  string `json:"want"`
	}
	reference.Each(t, "noise", func(c question) error {
		var cells []Noisy
		for _, one := range read(t, c.Cells).([]any) {
			cell := Noisy{Level: one.(*pyjson.Object).Get("values").([]any)[0]}
			if whole, is := one.(*pyjson.Object).Get("whole").(*pyjson.Object); is {
				if total, known := pyjson.Number(whole.Get("total_percent")); known {
					cell.Total = &total
				}
			}
			cells = append(cells, cell)
		}
		if got := written(NoiseSpread(cells)); got != c.Want {
			return reference.Different(c.Cells, got, c.Want)
		}
		return nil
	})
}

func TestTheFiguresAskedForAloneArePythons(t *testing.T) {
	type question struct {
		Values   reference.Floats `json:"values"`
		Share    reference.Float  `json:"share"`
		Quantile *reference.Float `json:"quantile"`
		Streak   int              `json:"streak"`
		Drawdown reference.Float  `json:"drawdown"`
		Trades   int              `json:"trades"`
		Days     int              `json:"days"`
		Sample   string           `json:"sample"`
	}
	reference.Each(t, "alone", func(c question) error {
		values := c.Values.Values()
		if c.Quantile != nil {
			if got := Quantile(slices.Sorted(slices.Values(values)), float64(c.Share)); !c.Quantile.Is(got) {
				return reference.Different(fmt.Sprintf("the quantile %v of %v", c.Share, values), got, c.Quantile)
			}
		}
		if got := LongestLosingStreak(values); got != c.Streak {
			return reference.Different(fmt.Sprintf("the losing streak of %v", values), got, c.Streak)
		}
		if got := WorstDrawdown(values); !c.Drawdown.Is(got) {
			return reference.Different(fmt.Sprintf("the drawdown of %v", values), got, c.Drawdown)
		}
		if got := SampleSize(c.Trades, c.Days); got != c.Sample {
			return reference.Different(fmt.Sprintf("%d trades in %d days", c.Trades, c.Days), got, c.Sample)
		}
		return nil
	})
}

// A run of a year, a trade a day.
func BenchmarkTheFiguresOfAYear(b *testing.B) {
	draw := pyrand.New(1)
	var trades []*simulated.Trade
	var days []*simulated.Day
	for range 250 {
		result := pynum.Round(draw.Uniform(-7, 8), 2)
		trades = append(trades, &simulated.Trade{Result: result, Best: 8, Worst: -7, Held: 900, Exit: simulated.Exit{Group: "Stop-loss"}})
		days = append(days, &simulated.Day{Percent: result, Entries: 1})
	}
	for _, withRange := range []bool{false, true} {
		name := "a combination of a sweep"
		if withRange {
			name = "with the range of its total"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Of(trades, days, withRange)
			}
		})
	}
}
