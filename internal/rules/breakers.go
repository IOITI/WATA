package rules

import (
	"errors"
	"fmt"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	lossesKey      = "max_consecutive_losses"
	dayDrawdownKey = "max_drawdown_from_day_best_percent"
)

// The names of the two refusals of the day's breakers, for the backtests' tallies.
const (
	LossStreak  = "loss_streak"
	DayDrawdown = "day_drawdown"
)

// DayBreakers refuse any new entry for the rest of the day once so many trades lost in a row, or once the day's result
// is so many points under the best it reached at a close (risk_management.max_consecutive_losses and
// max_drawdown_from_day_best_percent; 0, or absent, is off).
type DayBreakers struct {
	MaxLosses   int
	MaxDrawdown float64
}

// DayBreakersFrom reads the breakers from the risk_management rule's settings.
func DayBreakersFrom(settings *pyjson.Object) DayBreakers {
	losses, _ := pyjson.Number(settings.Get(lossesKey))
	drawdown, _ := pyjson.Number(settings.Get(dayDrawdownKey))
	return DayBreakers{int(losses), drawdown}
}

// CheckDayBreakers says why the breakers' settings are not valid.
func CheckDayBreakers(settings *pyjson.Object) error {
	if losses := settings.Get(lossesKey); losses != nil {
		if n, is := pyjson.Whole(losses); !is || n < 0 {
			return errors.New(lossesKey + " must be a whole number, 0 or more (0: off)")
		}
	}
	if drawdown := settings.Get(dayDrawdownKey); drawdown != nil {
		if x, is := pyjson.Number(drawdown); !is || !(x >= 0 && x <= 1000) {
			return errors.New(dayDrawdownKey + " must be between 0 and 1000 points (0: off)")
		}
	}
	return nil
}

// On says whether the breakers watch anything.
func (b DayBreakers) On() bool { return b.MaxLosses > 0 || b.MaxDrawdown > 0 }

// LossesInARow counts the losing trades at the end of the day's closed ones, in the order they closed.
func LossesInARow(results []float64) int {
	count := 0
	for i := len(results) - 1; i >= 0 && results[i] < 0; i-- {
		count++
	}
	return count
}

// BestAndNow are the best the day's compounded result reached at a close, 0 before the first, and where it is now.
func BestAndNow(results []float64) (best, now float64) {
	value, highest := 1.0, 1.0
	for _, result := range results {
		value *= 1 + result/100
		highest = max(highest, value)
	}
	return pynum.Round((highest-1)*100, 2), pynum.Round((value-1)*100, 2)
}

// Refusal says what refuses an entry after the day's closed results, by its name and in the trader's words; both empty
// when nothing does.
func (b DayBreakers) Refusal(results []float64) (name, words string) {
	if b.MaxLosses > 0 {
		if streak := LossesInARow(results); streak >= b.MaxLosses {
			return LossStreak, fmt.Sprintf("Breaking trading rule: %d losing trades in a row today (%d at most), "+
				"so no more trade are allowed for today.", streak, b.MaxLosses)
		}
	}
	if b.MaxDrawdown > 0 {
		best, now := BestAndNow(results)
		if fall := pynum.Round(best-now, 2); fall >= b.MaxDrawdown {
			return DayDrawdown, fmt.Sprintf("Breaking trading rule: The day's result (%s%%) is %s points under its best (%s%%), "+
				"%s at most, so no more trade are allowed for today.",
				pynum.Repr(now), pynum.Repr(fall), pynum.Repr(best), pynum.General(b.MaxDrawdown, 6))
		}
	}
	return "", ""
}
