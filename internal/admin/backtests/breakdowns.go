package backtests

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/backtest/regimes"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/trades"
)

// The kinds of day a run's trades are grouped by, in the order they are shown. A run is handed the types of its sessions
// as it starts: their shape, their size, their gap. One made before v0.110.0 keeps the groups of its own rules.
var (
	dayKinds = []string{"shape", "size", "volatility", "day_type", "gap", "us_open", "news"}

	alwaysShown = []string{"gap", "us_open", "news"}

	formerKinds = map[string][]string{
		"volatility": {"Calm", "Ordinary", "Agitated"},
		"day_type":   {"Trend up", "Trend down", "Back and forth", "Mixed"},
		"gap":        {"Gap down", "No gap", "Gap up"},
		"us_open":    regimes.OpenLabels,
		"news":       regimes.MacroLabels,
	}
	sessionKinds = map[string][]string{
		"shape": {"trend_up", "trend_down", "reversal", "range", "mixed"},
		"size":  {"quiet", "normal", "expansion"},
		"gap":   {"gap_down", "flat", "gap_up"},
	}
	weekdays = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}
)

// Breakdowns are the trades of a run by what could explain them, with the figures of the Exits page.
func (r *Runs) Breakdowns(id string) (*pyjson.Object, error) {
	rows, err := r.Days(id)
	if err != nil {
		return nil, err
	}
	all, err := r.Trades(id)
	if err != nil {
		return nil, err
	}
	made, err := r.SettingsOf(id)
	if err != nil {
		return nil, err
	}
	zone, err := pytime.Zone(cmp.Or(made.Text("timezone"), settings.TradingTimezone))
	if err != nil {
		return nil, err
	}
	days, named := map[string]*pyjson.Object{}, map[string]bool{}
	for _, row := range rows {
		days[row.Text("day")] = row
		for kind := range labelsOf(row).Keys() {
			named[kind] = true
		}
	}
	tested := slices.DeleteFunc(all, func(trade *pyjson.Object) bool {
		return days[trade.Text("day")].Get("status") != "tested"
	})
	groups, givenBack, err := grouped(tested, days, named, zone)
	if err != nil {
		return nil, fmt.Errorf("the trades of backtest %s: %w", id, err)
	}
	return pyjson.Obj(
		"trades", len(tested), "groups", groups, "given_back", givenBack, "day_kinds", r.typedLike(id, typed(named)),
	), nil
}

func labelsOf(day *pyjson.Object) *pyjson.Object { return day.In("regime").In("labels") }

// typed says whether the days were given a shape or a size: those of the sessions' types.
func typed(named map[string]bool) bool { return named["shape"] || named["size"] }

func grouped(
	tested []*pyjson.Object, days map[string]*pyjson.Object, named map[string]bool, zone *time.Location,
) (groups, givenBack *pyjson.Object, err error) {
	closed, opened := make([]trades.Closed, len(tested)), make([]time.Time, len(tested))
	for i, trade := range tested {
		bought, err := time.Parse(pytime.Zulu, trade.In("entry").Text("filled_at"))
		if err != nil {
			return nil, nil, err
		}
		opened[i] = bought.In(zone)
		closed[i] = closedTrade(trade, opened[i])
	}
	text := func(of func(trade *pyjson.Object) any) func(int) (string, bool) {
		return func(place int) (string, bool) {
			found, is := of(tested[place]).(string)
			return found, is
		}
	}
	groups = pyjson.Obj(
		"hour", trades.Rows("hour", trades.By(closed, func(place int) (int, bool) { return opened[place].Hour(), true })),
		"weekday", trades.Rows("weekday", trades.Among(closed, weekdays, func(place int) (string, bool) {
			return opened[place].Weekday().String(), true
		})),
		"weekday_hour", trades.HourRows(trades.ByHour(closed)),
		"direction", trades.Rows("direction", trades.Among(closed, []string{"long", "short"},
			text(func(trade *pyjson.Object) any { return trade.Get("direction") }))),
		"exit", trades.Rows("exit", trades.By(closed, func(place int) (string, bool) {
			return trades.ExitGroup(closed[place].Reason), true
		})),
		"confidence", trades.Rows("confidence", trades.Among(closed, trades.Confidences(), func(place int) (string, bool) {
			return trades.Confidence(figureOf(tested[place].Get("confidence"))), true
		})),
		"holding", trades.Rows("holding", trades.Among(closed, trades.HoldingTimes(), func(place int) (string, bool) {
			return trades.HoldingTime(closed[place].Held)
		})),
		"turbo_price", trades.Rows("price", trades.Among(closed, trades.Prices(), func(place int) (string, bool) {
			return trades.Price(figureOf(tested[place].In("entry").Get("price")))
		})),
		"issuer", trades.Rows("issuer", trades.By(closed, text(func(trade *pyjson.Object) any {
			return orElse(trade.In("turbo").Get("issuer"), "Unknown")
		}))),
	)
	orders := maps.Clone(formerKinds)
	if typed(named) {
		maps.Copy(orders, sessionKinds)
	}
	for _, kind := range dayKinds {
		if named[kind] || slices.Contains(alwaysShown, kind) {
			groups.Set(kind, trades.Rows("group", trades.Among(closed, orders[kind], text(func(trade *pyjson.Object) any {
				return labelsOf(days[trade.Text("day")]).Get(kind)
			}))))
		}
	}
	groups.Set("session_part", trades.Rows("group", trades.Among(closed, regimes.SessionParts,
		text(func(trade *pyjson.Object) any { return trade.Get("session_part") }))))
	back := trades.GivenBackOf(closed)
	return groups, back.Object(), nil
}

func closedTrade(trade *pyjson.Object, opened time.Time) trades.Closed {
	result, _ := pyjson.Number(trade.Get("performance_percent"))
	profit, _ := pyjson.Number(trade.Get("profit_loss"))
	weekday := int(opened.Weekday())
	if opened.Weekday() == time.Sunday {
		weekday = 7
	}
	return trades.Closed{
		Reason: trade.In("exit").Text("reason"), Result: result, Best: figureOf(trade.Get("max_performance_percent")),
		Profit: profit, Held: figureOf(trade.Get("holding_seconds")), Opened: &trades.Hour{Weekday: weekday, Hour: opened.Hour()},
	}
}

// figureOf is a number of a file, nil when it holds none.
func figureOf(value any) *float64 {
	if number, is := pyjson.Number(value); is {
		return &number
	}
	return nil
}

// typedLike says where the days of a run got their shape and their size: what it was handed, and whether they are typed
// the same way today. It is null for a run made before they had any.
func (r *Runs) typedLike(id string, are bool) any {
	if !are {
		return nil
	}
	run, err := r.folder(id)
	if err != nil {
		return nil
	}
	handed := run.madeWith().In("day_kinds")
	if handed == nil {
		return pyjson.Obj("handed", false)
	}
	today := ""
	if r.kindsDigest != nil {
		today = r.kindsDigest()
	}
	var current any
	if thresholds := handed.Get("thresholds"); today != "" && pyjson.Truthy(thresholds) {
		current = thresholds == today
	}
	return merged(pyjson.Obj("handed", true), handed).Set("current", current)
}
