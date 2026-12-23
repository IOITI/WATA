package rules

import (
	"fmt"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Lines are what a service writes in its log, when it starts, of the rules it goes by: the trading timezone, and what
// the risk_management rule's settings switch on.
func Lines(timezone string, settings *pyjson.Object) []string {
	lines := []string{"Trading rules using timezone: " + timezone}
	add := func(format string, values ...any) { lines = append(lines, fmt.Sprintf(format, values...)) }
	if minutes, _ := pyjson.Kept(settings.Get("cooldown_after_loss_minutes")); minutes.Float() > 0 {
		add("Cooldown after loss: %s minutes", minutes)
	}
	if trades, _ := pyjson.Kept(settings.Get("max_trades_per_day")); trades.Float() > 0 {
		add("Max trades per day: %s", trades)
	}
	if guard := AccountGuardFrom(settings); guard.On() {
		add("Account guard: pause below %s € or %s %% under the highest (0: off)", pynum.General(guard.BelowEUR, 6), pynum.General(guard.DrawdownPercent, 6))
	}
	if breakers := DayBreakersFrom(settings); breakers.On() {
		add("Day breakers: %d losses in a row, %s points under the day's best (0: off)", breakers.MaxLosses, pynum.General(breakers.MaxDrawdown, 6))
	}
	return lines
}
