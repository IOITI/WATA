// Package figures says what a run found: its trades and its days in figures, what the account's money did, what became
// of the signals, what the result rests on beyond the recorded quotes, and where it stands among the same days traded
// with entries at random.
package figures

import (
	"slices"

	"github.com/IOITI/wata/internal/backtest/robustness"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/rules"
)

// How much the figures of a run rest on, from its trades and its days.
const (
	TooFew = "too_few"
	Few    = "few"
	Fair   = "fair"
)

// Under these, a run is too short to say anything, then short.
const (
	tooFewTrades, tooFewDays = 30, 20
	fewTrades, fewDays       = 100, 60
)

// The range of a total: so many draws of the days, always the same ones, and the share of them it holds.
const (
	resamples  = 2000
	rangeSeed  = 20261012
	leastDrawn = 5 // days
	rangeLevel = 90
	// tail is the share of the draws left out on either side.
	tail float64 = (100 - rangeLevel) / 200.0
)

// SampleSize says how much figures rest on.
func SampleSize(trades, days int) string {
	switch {
	case trades < tooFewTrades || days < tooFewDays:
		return TooFew
	case trades < fewTrades || days < fewDays:
		return Few
	}
	return Fair
}

// Of are the figures of some trades and of the days they were made on, those tested, in order. The range of their total
// is the longest to work out, and is not asked for by a sweep's combinations.
func Of(trades []*simulated.Trade, days []*simulated.Day, withRange bool) *pyjson.Object {
	percents, entered, winning, losing := make([]float64, len(days)), 0, 0, 0
	for i, day := range days {
		percents[i] = day.Percent
		if day.Entries > 0 {
			entered++
		}
		switch {
		case day.Percent > 0:
			winning++
		case day.Percent < 0:
			losing++
		}
	}
	var won, lost, winnersLowest, losersHighest []float64
	results, risked, exits := make([]float64, len(trades)), make([]robustness.Trade, len(trades)), tally{}
	for i, trade := range trades {
		results[i] = trade.Result
		risked[i] = robustness.Trade{Result: trade.Result, Best: trade.Best, Held: trade.Held}
		exits.count(trade.Exit.Group)
		// What a stop has to leave room for, and what a target could have taken.
		if trade.Result > 0 {
			won, winnersLowest = append(won, trade.Result), append(winnersLowest, trade.Worst)
		} else {
			lost, losersHighest = append(lost, trade.Result), append(losersHighest, trade.Best)
		}
	}
	var winRate, profitFactor any
	if len(trades) > 0 {
		winRate = pynum.Round(float64(len(won)*100)/float64(len(trades)), 1)
	}
	if losses := pynum.Sum(lost); losses < 0 {
		profitFactor = pynum.Round(pynum.Sum(won)/-losses, 2)
	}
	var best, worst, median, spread any
	if len(days) > 0 {
		best, worst, median = highest(percents), lowest(percents), pynum.Round(pynum.Median(percents), 2)
	}
	if len(days) > 1 {
		spread = pynum.Round(pynum.PStdev(percents), 2)
	}
	var within *pyjson.Object
	if withRange {
		within = totalRange(percents)
	}
	return pyjson.Obj(
		"days", len(days),
		"days_with_an_entry", entered,
		"trades", len(trades),
		"sample", SampleSize(len(trades), len(days)),
		"win_rate", winRate,
		"average_win", average(won),
		"average_loss", average(lost),
		// What a trade brings on average, wins and losses together.
		"expectancy", average(results),
		// What was won for 1 lost; null without a loss to divide by.
		"profit_factor", profitFactor,
		"longest_losing_streak", LongestLosingStreak(results),
		// Each day's result applied on the day before, as WATA counts a day: every trade as the whole stake.
		"total_percent", rules.Compounded(percents),
		"total_range", within,
		"best_day", best,
		"worst_day", worst,
		"median_day", median,
		"day_spread", spread,
		"winning_days", winning,
		"losing_days", losing,
		"worst_drawdown", WorstDrawdown(percents),
		// Half of the winning trades never fell below the median, nine in ten never below the tenth.
		"winners_lowest", halfAnd(0.1, winnersLowest),
		// Half of the losing trades had been above the median, one in ten above the tenth.
		"losers_highest", halfAnd(0.9, losersHighest),
		"exits", exits.object(),
		"risk", robustness.Risk(percents, risked),
	)
}

// LongestLosingStreak is the most trades lost one after the other, one that won nothing among them.
func LongestLosingStreak(results []float64) int {
	streak, longest := 0, 0
	for _, result := range results {
		if result > 0 {
			streak = 0
			continue
		}
		streak++
		longest = max(longest, streak)
	}
	return longest
}

// WorstDrawdown is the deepest fall from a peak of the days' results put end to end, in percent: 0 or less.
func WorstDrawdown(days []float64) float64 {
	level, peak, worst := 1.0, 1.0, 0.0
	for _, percent := range days {
		level = float64(level * (1 + percent/100))
		if level > peak {
			peak = level
		}
		if fall := level/peak - 1; fall < worst {
			worst = fall
		}
	}
	return pynum.Round(worst*100, 2)
}

// Quantile is the value that a share of some values, from 0 to 1, fall under, between two of them when it has to be;
// false when there are none.
func Quantile(values []float64, share float64) (float64, bool) {
	if len(values) == 0 {
		return 0, false
	}
	ordered := slices.Clone(values)
	slices.Sort(ordered)
	return quantile(ordered, share), true
}

func quantile(ordered []float64, share float64) float64 {
	place := float64(share * float64(len(ordered)-1))
	under := int(place)
	over := min(under+1, len(ordered)-1)
	return ordered[under] + float64((ordered[over]-ordered[under])*(place-float64(under)))
}

// totalRange is where the total falls when as many days are drawn again from the days tested, with replacement. It tells
// how much the total owes to which days there were, and knows nothing of days unlike any of them. Null for a handful of
// days.
func totalRange(days []float64) *pyjson.Object {
	if len(days) < leastDrawn {
		return nil
	}
	factors := make([]float64, len(days))
	for i, percent := range days {
		factors[i] = 1 + percent/100
	}
	draw := pyrand.New(rangeSeed)
	totals, lost := make([]float64, resamples), 0
	for i := range totals {
		level := 1.0
		for range factors {
			level = float64(level * factors[int(draw.Float64()*float64(len(factors)))])
		}
		if totals[i] = (level - 1) * 100; totals[i] < 0 {
			lost++
		}
	}
	slices.Sort(totals)
	return pyjson.Obj(
		"low", pynum.Round(quantile(totals, tail), 2),
		"high", pynum.Round(quantile(totals, 1-tail), 2),
		"level", rangeLevel,
		"resamples", resamples,
		// How often the draw ended in a loss.
		"losing_share", pynum.Round(float64(lost*100)/resamples, 1),
	)
}

// halfAnd is the result half of the trades were under, and the one that share of them were; null without a trade.
func halfAnd(share float64, results []float64) *pyjson.Object {
	if len(results) == 0 {
		return nil
	}
	slices.Sort(results)
	return pyjson.Obj("median", pynum.Round(quantile(results, 0.5), 2), "tenth", pynum.Round(quantile(results, share), 2))
}

// average is null without a value.
func average(values []float64) any {
	if len(values) == 0 {
		return nil
	}
	return pynum.Round(pynum.Sum(values)/float64(len(values)), 2)
}

// highest and lowest are the first of those that are as high, or as low.
func highest(values []float64) float64 {
	found := values[0]
	for _, value := range values {
		if value > found {
			found = value
		}
	}
	return found
}

func lowest(values []float64) float64 {
	found := values[0]
	for _, value := range values {
		if value < found {
			found = value
		}
	}
	return found
}
