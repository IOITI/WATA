package rules

import (
	"fmt"

	"github.com/IOITI/wata/internal/pynum"
)

// The names of what makes the position monitor sell on a price.
const (
	StopLoss   = "stop_loss"
	TakeProfit = "take_profit"
	Trailing   = "trailing"
	DayTarget  = "day_target"
)

// Exits are the results the position monitor sells at, in percent of the price paid
// (trade.config.position_management.performance_thresholds), and the day's target.
type Exits struct {
	StopLoss, TakeProfit pynum.Number
	Trailing             TrailingStop
	DayTarget            pynum.Number
}

// TrailingStop sells a position that has fallen Drawdown points from its best, once its best has reached Activation.
type TrailingStop struct {
	On                   bool
	Activation, Drawdown pynum.Number
}

// Exit is a sale the price decides: the name of its threshold, the monitor's words, and the result at which it was
// crossed.
type Exit struct {
	Kind, Reason string
	Percent      float64
}

// Level is the turbo's price at which the threshold is crossed, for a position opened at a price.
func (e Exit) Level(opened float64) float64 { return opened * (1 + e.Percent/100) }

// Decide says whether a position is sold at a result, and why: its stop-loss, else its take-profit; then its trailing
// stop, on the best it was seen at before; then the day's target, its result added to the day's. best and day are nil
// while they are not known, and what rests on them is then not judged.
func (e *Exits) Decide(result float64, best, day *float64) (Exit, bool) {
	if stop := e.StopLoss.Float(); result <= stop {
		return Exit{StopLoss, fmt.Sprintf("Stoploss (%s%%) hit at %s%%", e.StopLoss, pynum.Repr(result)), stop}, true
	}
	if profit := e.TakeProfit.Float(); result >= profit {
		return Exit{TakeProfit, fmt.Sprintf("Takeprofit (%s%%) hit at %s%%", e.TakeProfit, pynum.Repr(result)), profit}, true
	}
	if e.Trailing.On && best != nil && *best >= e.Trailing.Activation.Float() {
		if fall := *best - result; fall >= e.Trailing.Drawdown.Float() {
			return Exit{Trailing, fmt.Sprintf("Trailing Stop: peak %.1f%%, now %.1f%% (dd %.1f%% >= %s%%)", *best, result, fall,
				e.Trailing.Drawdown), *best - e.Trailing.Drawdown.Float()}, true
		}
	}
	if day != nil {
		gained := 1 + *day/100
		reached := pynum.Round((float64(gained*(1+result/100))-1)*100, 2)
		if target := e.DayTarget.Float(); reached >= target {
			return Exit{DayTarget, fmt.Sprintf("Daily profit target (%s%%) potentially met (%s%%)", e.DayTarget, pynum.Repr(reached)),
				((1+target/100)/gained - 1) * 100}, true
		}
	}
	return Exit{}, false
}

// Result is a position's result at a bid, in percent of the price paid.
func Result(opened, bid float64) float64 { return pynum.Round(bid*100/opened-100, 2) }

// Compounded is the result of trades one after the other, each on the whole stake, in percent.
func Compounded(percents []float64) float64 {
	value := 1.0
	for _, percent := range percents {
		value *= 1 + percent/100
	}
	return pynum.Round((value-1)*100, 2)
}
