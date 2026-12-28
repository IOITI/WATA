package rules

import (
	"fmt"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// Lines are what a service writes in its log, when it starts, of the rules it goes by: the trading timezone, and what
// the risk_management rule's settings switch on.
//
// With them comes why the service cannot start: a limit that is no number, which the configuration's own checks let
// through. Nobody must trade without the limit they thought they had set.
func Lines(timezone string, settings *pyjson.Object) ([]string, error) {
	lines := []string{"Trading rules using timezone: " + timezone}
	add := func(format string, values ...any) { lines = append(lines, fmt.Sprintf(format, values...)) }
	for _, limit := range []struct{ key, said string }{
		{"cooldown_after_loss_minutes", "Cooldown after loss: %s minutes"}, {"max_trades_per_day", "Max trades per day: %s"},
	} {
		value := settings.Get(limit.key)
		most, is := pyjson.Real(value)
		if !is && settings.Has(limit.key) {
			return lines, fmt.Errorf("'>' not supported between instances of '%s' and 'int'", pyjson.TypeName(value))
		}
		if most > 0 {
			add(limit.said, pytext.Str(value))
		}
	}
	if guard := AccountGuardFrom(settings); guard.On() {
		add("Account guard: pause below %s € or %s %% under the highest (0: off)", pynum.General(guard.BelowEUR, 6), pynum.General(guard.DrawdownPercent, 6))
	}
	if breakers := DayBreakersFrom(settings); breakers.On() {
		add("Day breakers: %d losses in a row, %s points under the day's best (0: off)", breakers.MaxLosses, pynum.General(breakers.MaxDrawdown, 6))
	}
	if limit := DayLimitFrom(settings, pynum.Number{}, pynum.Number{}); limit.On {
		add("Orders sized to the day's loss: a position counts as sold %s points past its stop", pynum.General(limit.Overshoot, 6))
	}
	return lines, nil
}
