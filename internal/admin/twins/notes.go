package twins

import (
	"strconv"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/pynum"
)

func percent(value any) string { return pynum.General(real(value), 6) + " %" }

// notes are what to know before the figures: why the rule may have had nothing to do, and what else differs of the two.
func (t *Twins) notes(signals *paired.Signals) []string {
	found := []string{}
	if t.With.Version != t.Without.Version || t.With.Run.Get("stale") != t.Without.Run.Get("stale") {
		found = append(found, "The two were made with different versions of the backtest code: make the older one again before reading them together.")
	}
	if t.Rule != backtests.TwoParts {
		return found
	}
	with := t.With.Settings
	first := with.Get("first_target_percent")
	for _, one := range []struct{ name, called string }{{"day_profit_target", "day's profit target"}, {"max_profit_percent", "take-profit"}} {
		if level := with.Get(one.name); level != nil && real(level) > 0 && real(level) <= real(first) {
			found = append(found, "The "+one.called+" ("+percent(level)+") is not above the first target ("+percent(first)+
				"): it sells the whole position first, so the rule has little to do.")
		}
	}
	sold, single := 0, 0
	for _, trade := range t.With.Trades {
		if trade.Has("parts") {
			sold++
		}
		if real(trade.Get("units")) == 1 {
			single++
		}
	}
	if sold == 0 {
		found = append(found, "No position reached its first target with two turbos or more: nothing was sold in two parts.")
	}
	if single > 0 {
		found = append(found, strconv.Itoa(single)+" of its trades were of one turbo, which has no first part.")
	}
	return found
}
