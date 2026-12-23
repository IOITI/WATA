package rules

import (
	"errors"
	"fmt"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	belowKey         = "pause_below_balance_eur"
	guardDrawdownKey = "pause_after_drawdown_percent"
)

// AccountGuard pauses new entries once the account is worth less than a floor, or a share less than the highest it was
// worth since entries were last resumed (risk_management.pause_below_balance_eur and pause_after_drawdown_percent; 0,
// or absent, is off). It sets the operator's own pause, so that entries stay refused until the operator resumes them.
//
// The value is Saxo's TotalValue, cash and positions at their value. A deposit raises the highest; a withdrawal reads
// as a fall.
type AccountGuard struct {
	BelowEUR        float64
	DrawdownPercent float64
}

// AccountGuardFrom reads the guard from the risk_management rule's settings.
func AccountGuardFrom(settings *pyjson.Object) AccountGuard {
	below, _ := pyjson.Number(settings.Get(belowKey))
	drawdown, _ := pyjson.Number(settings.Get(guardDrawdownKey))
	return AccountGuard{below, drawdown}
}

// CheckAccountGuard says why the guard's settings are not valid.
func CheckAccountGuard(settings *pyjson.Object) error {
	if below := settings.Get(belowKey); below != nil {
		if x, is := pyjson.Number(below); !is || x < 0 {
			return errors.New(belowKey + " must be a number of euros, 0 or more (0: off)")
		}
	}
	if drawdown := settings.Get(guardDrawdownKey); drawdown != nil {
		if x, is := pyjson.Number(drawdown); !is || !(x >= 0 && x <= 100) {
			return errors.New(guardDrawdownKey + " must be between 0 and 100 (0: off)")
		}
	}
	return nil
}

// On says whether the guard watches anything.
func (g AccountGuard) On() bool { return g.BelowEUR > 0 || g.DrawdownPercent > 0 }

// Trip says why entries pause with the account worth value and its highest at peak, 0 when it is not known; "" when
// they need not.
func (g AccountGuard) Trip(value, peak float64) string {
	if g.BelowEUR > 0 && value < g.BelowEUR {
		return fmt.Sprintf("The account is worth %.2f €, under the account guard's %s €", value, pynum.General(g.BelowEUR, 6))
	}
	if g.DrawdownPercent > 0 && peak > 0 {
		if fall := (peak - value) / peak * 100; fall >= g.DrawdownPercent {
			return fmt.Sprintf("The account is worth %.2f €, %.1f %% under its highest since entries were last "+
				"resumed (%.2f €): the account guard pauses at %s %%", value, fall, peak, pynum.General(g.DrawdownPercent, 6))
		}
	}
	return ""
}

// CheckEdgeGuard says why the edge guard's switch is not valid. The admin acts on it; the trader only says it paused
// entries.
func CheckEdgeGuard(settings *pyjson.Object) error {
	if value := settings.Get("pause_when_edge_broken"); value != nil {
		if _, is := value.(bool); !is {
			return errors.New("pause_when_edge_broken must be true or false")
		}
	}
	return nil
}
