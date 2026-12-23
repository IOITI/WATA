package figures

import (
	"cmp"
	"maps"
	"slices"

	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Money is what the account did: what the orders bought with what it held, and what each sale gave. The days are all
// those of the run, tested or not.
func Money(trades []*simulated.Trade, days []*simulated.Day, capital pynum.Number, signals []*simulated.Signal) *pyjson.Object {
	final, peak := capital.Float(), capital.Float()
	deepest, deepestPercent := 0.0, 0.0
	for _, day := range days {
		final = day.Equity
		if final > peak {
			peak = final
		}
		if fall := final - peak; fall < deepest {
			deepest = fall
		}
		if peak == 0 {
			continue
		}
		if fall := (final/peak - 1) * 100; fall < deepestPercent {
			deepestPercent = fall
		}
	}
	ended := pynum.Real(pynum.Round(final, 2))
	made := pynum.Real(pynum.Round(final-capital.Float(), 2))
	if len(days) == 0 && capital.IsWhole() {
		ended, made = capital, pynum.Whole(0)
	}
	var returned any
	if capital.Float() != 0 {
		returned = pynum.Round((final/capital.Float()-1)*100, 2)
	}
	stakes, scales, commissions := make([]float64, len(trades)), make([]float64, len(trades)), make([]float64, len(trades))
	for i, trade := range trades {
		stakes[i], scales[i], commissions[i] = trade.Cost, trade.ScalePercent, trade.Commission
	}
	var scale any
	paid := pynum.Whole(0)
	if len(trades) > 0 {
		scale = pynum.Round(pynum.Sum(scales)/float64(len(trades)), 1)
		paid = pynum.Real(pynum.Round(pynum.Sum(commissions), 2))
	}
	return pyjson.Obj(
		"capital", capital,
		"final", ended,
		"profit_loss", made,
		"return_percent", returned,
		"worst_drawdown", pynum.Round(deepest, 2),
		"worst_drawdown_percent", pynum.Round(deepestPercent, 2),
		"average_stake", average(stakes),
		// What WATA's sizing put on a trade on average, of what an order may use.
		"average_scale_percent", scale,
		"commissions", paid,
		// Entries the account could not buy a single turbo for.
		"unfunded", failedOn(simulated.InsufficientFunds, signals),
	)
}

// Curve is each tested day's result and the run's so far, in percent and in money.
func Curve(days []*simulated.Day) []*pyjson.Object {
	points, level := make([]*pyjson.Object, len(days)), 1.0
	for i, day := range days {
		level = float64(level * (1 + day.Percent/100))
		points[i] = pyjson.Obj(
			"day", day.Day, "percent", day.Percent, "cumulative", pynum.Round((level-1)*100, 2), "profit_loss", day.Profit,
			"equity", day.Equity,
		)
	}
	return points
}

// Signals are what became of the signals: by fate and by source, and what refused the entries or made them fail.
func Signals(signals []*simulated.Signal) *pyjson.Object {
	var fates, sources, refusals, failures tally
	for _, signal := range signals {
		fates.count(signal.Fate)
		sources.count(signal.Source)
		switch signal.Fate {
		case simulated.Refused:
			refusals.count(signal.Rule)
		case simulated.Failed, simulated.Unpriced:
			failures.count(signal.Rule)
		}
	}
	return pyjson.Obj(
		"total", len(signals), "by_fate", fates.object(), "by_source", sources.object(), "refusals", refusals.object(),
		"failures", failures.object(),
	)
}

// RestsOn is what a run's result rests on beyond the recorded quotes: its trades by what they were flagged for, the share
// of them with a flag that changed how they were priced, the entries Saxo would have refused for funds and those bought
// only once their order was sent again with fewer turbos, and the tested days recorded for less than their trading hours.
func RestsOn(trades []*simulated.Trade, signals []*simulated.Signal, tested []*simulated.Day) *pyjson.Object {
	flags, guessed := map[string]int{}, 0
	for _, trade := range trades {
		for _, flag := range trade.Flags { // none is there twice
			flags[flag]++
		}
		// A hole met while it was held, that changed nothing of its sale, is no guess.
		if slices.ContainsFunc(trade.Flags, func(flag string) bool { return flag != simulated.Hole }) {
			guessed++
		}
	}
	byFlag := &pyjson.Object{}
	for _, flag := range slices.Sorted(maps.Keys(flags)) {
		byFlag.Set(flag, flags[flag])
	}
	var share any
	if len(trades) > 0 {
		share = pynum.Round(float64(guessed)/float64(len(trades))*100, 1)
	}
	retried := 0
	for _, signal := range signals {
		if signal.TradeID != 0 && len(signal.Refusals) > 0 {
			retried++
		}
	}
	var partial []string
	for _, day := range tested {
		if day.Partial {
			partial = append(partial, day.Day)
		}
	}
	return pyjson.Obj(
		"trades", len(trades),
		"flags", byFlag,
		"trades_priced_off_quotes", guessed,
		"share_percent", share,
		"funds_refused", failedOn(simulated.FundsRefused, signals),
		"funds_retried", retried,
		"partial_days", partial,
	)
}

func failedOn(rule string, signals []*simulated.Signal) int {
	count := 0
	for _, signal := range signals {
		if signal.Rule == rule {
			count++
		}
	}
	return count
}

// tally counts names, the most often seen first, and those seen as often in the order they came.
type tally []named

type named struct {
	name  string
	count int
}

func (t *tally) count(name string) {
	i := slices.IndexFunc(*t, func(one named) bool { return one.name == name })
	if i < 0 {
		*t = append(*t, named{name, 1})
		return
	}
	(*t)[i].count++
}

func (t tally) object() *pyjson.Object {
	ordered := slices.Clone(t)
	slices.SortStableFunc(ordered, func(a, b named) int { return cmp.Compare(b.count, a.count) })
	said := &pyjson.Object{}
	for _, one := range ordered {
		// What has no name is written as the null it is in its file.
		said.Set(cmp.Or(one.name, "null"), one.count)
	}
	return said
}
