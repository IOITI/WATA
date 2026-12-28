package livecheck

import (
	"maps"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
)

// LiveDays is each finished day with a paper run or a real result, newest first, for the Performance page: WATA's real
// result of the day (in percent) beside the paper one, that day's signals replayed under the live settings. Whether they
// are what the live reference led to expect is Edge Watch's, trade by trade.
//
// A day on paper whose orders were sized to what the day may lose says what its account did, where any other counts each
// trade as the whole stake: the real one beside it is then the account's too (onAccount), when it is known.
func LiveDays(paperDays []*pyjson.Object, realDays, onAccount map[string]float64) []*pyjson.Object {
	paper := map[string]*pyjson.Object{}
	named := map[string]bool{}
	for _, one := range paperDays {
		day, _ := one.Get("day").(string)
		paper[day], named[day] = one, true
	}
	for day := range realDays {
		named[day] = true
	}
	days := slices.Sorted(maps.Keys(named))
	slices.Reverse(days)
	listed := []*pyjson.Object{}
	for _, day := range days {
		var real any
		if result, has := realDays[day]; has {
			real = result
		}
		// A day without a paper run has none of its figures.
		one := paper[day]
		sized := one.Get("on_account") == true
		if sized && real != nil {
			real = nil
			if result, known := onAccount[day]; known {
				real = result
			}
		}
		line := pyjson.Obj(
			"day", day, "real_percent", real, "paper_percent", one.Get("day_percent"), "paper_state", one.Get("state"),
			"paper_run_id", one.Get("run_id"), "paper_trades", one.Get("trades"),
			// Made with older backtest code, and the version it was made with: made again once the market is closed.
			"paper_stale", one.Get("stale"), "paper_made_with", one.Get("made_with"),
		)
		if sized {
			line.Set("on_account", true)
		}
		listed = append(listed, line)
	}
	return listed
}
