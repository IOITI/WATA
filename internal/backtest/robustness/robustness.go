// Package robustness says whether a result holds, beyond the days it was found on. It knows nothing but the days'
// results, each in percent as WATA counts a day, and answers in plain figures:
//
//   - Risk: what the daily results and the trades say of the risk taken;
//   - WalkForward: the combinations of a sweep chosen window after window on the days before, and judged on the days after;
//   - DeflatedSharpe: the chance that a Sharpe ratio is above zero once the number of configurations tried is counted;
//   - Overfitting: the chance that choosing the best combination of a sweep chose one that does worse than half of them on
//     other days;
//   - MonteCarlo and WithoutBest: the drawdown the same days give in another order, and the total without the best of them.
package robustness

import (
	"math"

	"github.com/IOITI/wata/internal/pynum"
)

// TradingDays are those of a year.
const TradingDays = 252

// fromDays is the least days, a month of trading, that a figure is brought to a year from: under it, such a figure says
// nothing, and is not given.
const fromDays = 20

// rounded is a figure as the files hold it: null where there is none, which is a NaN here, and where it is infinite.
func rounded(x float64, digits int) any {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return pynum.Round(x, digits)
}

// drawdown is the deepest fall from a peak of the days applied one on the other, in percent: 0 or less.
func drawdown(days []float64) float64 {
	fall := newFall()
	for _, percent := range days {
		fall.add(percent)
	}
	return fall.deepest
}

// fall follows days as they come.
type fall struct{ level, peak, deepest float64 }

func newFall() fall { return fall{level: 1, peak: 1} }

func (f *fall) add(percent float64) {
	f.level = float64(f.level * (1 + percent/100))
	if f.level > f.peak {
		f.peak = f.level
	}
	if under := (f.level/f.peak - 1) * 100; under < f.deepest {
		f.deepest = under
	}
}
