package robustness

import (
	"math"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
)

// Trade is what the risk taken is read from in a trade.
type Trade struct {
	Result float64 // in percent of the price paid
	Best   float64 // the best result it was seen at, 0 when that is not known
	Held   int64   // in seconds
}

// DailySharpe is the mean of the days' results over their standard deviation; false without two days that differ.
func DailySharpe(days []float64) (ratio float64, found bool) {
	if len(days) < 2 {
		return 0, false
	}
	deviation := pynum.Stdev(days)
	if !(deviation > 0) {
		return 0, false
	}
	return pynum.FMean(days) / deviation, true
}

// Risk is what the days' results and the trades say of the risk taken. What is brought to a year is only given from a
// month of days.
func Risk(days []float64, trades []Trade) *pyjson.Object {
	none := math.NaN()
	sharpe, sortino, yearly, calmar := none, none, none, none
	deepest := drawdown(days)
	if len(days) >= fromDays {
		if ratio, found := DailySharpe(days); found {
			sharpe = ratio * math.Sqrt(TradingDays)
		}
		if spread := downside(days); spread > 0 {
			sortino = pynum.FMean(days) / spread * math.Sqrt(TradingDays)
		}
		if total := rules.Compounded(days); total > -100 {
			yearly = (pynum.Pow(1+total/100, TradingDays/float64(len(days))) - 1) * 100
			if deepest < 0 {
				calmar = yearly / -deepest
			}
		}
	}
	skew, kurtosis := moments(days)
	payoff, efficiency := none, none
	won, lost, kept := sorts(trades)
	if len(won) > 0 && len(lost) > 0 {
		payoff = pynum.FMean(won) / -pynum.FMean(lost)
	}
	if len(kept) > 0 {
		efficiency = pynum.FMean(kept) * 100
	}
	tradesADay, hoursADay := none, none
	if len(days) > 0 {
		var held int64
		for _, trade := range trades {
			held += trade.Held
		}
		tradesADay = float64(len(trades)) / float64(len(days))
		hoursADay = float64(held) / 3600 / float64(len(days))
	}
	return pyjson.Obj(
		"sharpe", rounded(sharpe, 2),
		"sortino", rounded(sortino, 2),
		"calmar", rounded(calmar, 2),
		"yearly_percent", rounded(yearly, 2),
		"longest_under_water_days", underWater(days),
		"worst_5_percent_days", rounded(worstDays(days), 2),
		"skew", rounded(skew, 2),
		"kurtosis", rounded(kurtosis, 2),
		// What a winning trade won for what a losing one lost.
		"payoff", rounded(payoff, 2),
		// Of the best a winning trade reached, the share it kept when it was sold.
		"exit_efficiency", rounded(efficiency, 1),
		"trades_per_day", rounded(tradesADay, 2),
		"hours_held_per_day", rounded(hoursADay, 2),
	)
}

// downside is the spread of the days' losses, a day without one counting for nothing lost.
func downside(days []float64) float64 {
	squares := make([]float64, len(days))
	for i, percent := range days {
		if percent < 0 {
			squares[i] = pynum.Pow(percent, 2)
		}
	}
	return math.Sqrt(pynum.FMean(squares))
}

// underWater is the most days in a row that ended under the best level reached before them.
func underWater(days []float64) int {
	level, peak := 1.0, 1.0
	under, longest := 0, 0
	for _, percent := range days {
		level = float64(level * (1 + percent/100))
		if level >= peak {
			peak, under = level, 0
			continue
		}
		under++
		longest = max(longest, under)
	}
	return longest
}

// worstDays is the mean of the worst days, one in twenty of them and one at least; NaN without a day.
func worstDays(days []float64) float64 {
	if len(days) == 0 {
		return math.NaN()
	}
	sorted := slices.Clone(days)
	slices.Sort(sorted)
	return pynum.FMean(sorted[:(len(days)+19)/20])
}

// moments are the skewness and the kurtosis of some results (3 for a normal law), those of a normal law where they are
// too few or all the same.
func moments(days []float64) (skew, kurtosis float64) {
	if len(days) < 3 {
		return 0, 3
	}
	mean, deviation := pynum.FMean(days), pynum.PStdev(days)
	if deviation == 0 {
		return 0, 3
	}
	thirds, fourths := make([]float64, len(days)), make([]float64, len(days))
	for i, percent := range days {
		away := (percent - mean) / deviation
		thirds[i], fourths[i] = pynum.Pow(away, 3), pynum.Pow(away, 4)
	}
	return pynum.FMean(thirds), pynum.FMean(fourths)
}

// sorts gives the results of the trades that won, of those that lost, and the share of its best each winner kept. Only
// winners have one: a loser's best is often a few hundredths, and its share would swamp the others.
func sorts(trades []Trade) (won, lost, kept []float64) {
	for _, trade := range trades {
		switch {
		case trade.Result > 0:
			won = append(won, trade.Result)
			if trade.Best > 0 {
				kept = append(kept, trade.Result/trade.Best)
			}
		case trade.Result < 0:
			lost = append(lost, trade.Result)
		}
	}
	return won, lost, kept
}
