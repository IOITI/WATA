package trading

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/calendar"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

const (
	recentDays = 30
	// silentAfter is how long a service may go without beating before it is no longer heard from.
	silentAfter = 90 * time.Second
)

// Overview is WATA's trading now: the day, the limits the trader holds itself to, what keeps entries out, what is held, and
// the last days. The dashboard draws it, and the AI agent reads it.
func (p *Pages) Overview(ctx context.Context) (*pyjson.Object, error) {
	now := pytime.Now()
	today := pytime.DateOf(now.In(p.Zone))
	days, first := calendar.SettingsOf(p.Config, p.Zone), today.Add(1-recentDays)
	recent, err := p.Book.Performance(ctx, book.Days{From: &first})
	if err != nil {
		return nil, err
	}
	day, err := p.day(ctx)
	if err != nil {
		return nil, err
	}
	state, err := p.Book.DB.RiskState(ctx)
	if err != nil {
		return nil, err
	}
	breakers, err := p.breakers(ctx)
	if err != nil {
		return nil, err
	}
	login, err := p.saxoLogin(ctx, now)
	if err != nil {
		return nil, err
	}
	sized := rules.DayLimitFrom(p.Config.Rule("risk_management"), pynum.Number{}, pynum.Number{}).On
	room, err := p.dayLimit(ctx, now)
	if err != nil {
		return nil, err
	}
	positions, err := p.open(ctx, now)
	if err != nil {
		return nil, err
	}
	made, _ := pyjson.Number(day.Get("performance_percent"))
	day.Set("if_sold_now_percent", ifSoldNow(made, positions, now))
	marketDay := unusual(&days, now)
	overview := pyjson.Obj(
		"date", today,
		"timezone", p.Zone.String(),
		"trading_mode", p.Config.Value("trade.config.trading_mode"),
		"day", day,
		"limits", p.limits(),
		"market_closed_today", p.closedToday(&days, marketDay, now),
		"market_day", pyjson.ObjectOrNull(marketDay),
		"cooldown", p.cooldown(state.LastLoss, now),
		"news", p.news(now),
		"entries_paused_since", orNever(state.PausedSince),
		"entries_paused_by_account_guard", orNever(state.PausedByAccountGuard),
		"entries_paused_by_edge_guard", orNever(state.PausedByEdgeGuard),
		"breakers", breakers,
		"saxo_login", login,
		"open_positions", positions,
		"recent_days", recent.Daily(),
	)
	if sized { // said only where orders are sized to the day's loss
		overview.Set("day_limit", room)
	}
	return overview, nil
}

func orNever(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at
}

// day is what was closed today, in the words of the database's day, which is UTC's.
func (p *Pages) day(ctx context.Context) (*pyjson.Object, error) {
	together, byDirection, err := p.Book.DB.FiguresToday(ctx)
	if err != nil {
		return nil, err
	}
	traded, err := p.Book.DB.TradesToday(ctx)
	if err != nil {
		return nil, err
	}
	percent, err := p.Book.DB.PercentToday(ctx)
	if err != nil {
		return nil, err
	}
	var all postgres.DayFigures
	if len(together) > 0 {
		all = together[0]
	}
	profit := pynum.Whole(0)
	if all.Profit != nil && *all.Profit != 0 {
		profit = pynum.Real(pynum.Round(*all.Profit, 2))
	}
	rows := make([]*pyjson.Object, len(byDirection))
	for i, one := range byDirection {
		direction := any(one.Direction)
		if one.Direction == "" {
			direction = nil
		}
		rows[i] = pyjson.Obj("day_date", one.Day, "action", direction, "position_count", one.Trades, "avg_percent", shown(one.Average),
			"max_percent", shown(one.Highest), "min_percent", shown(one.Lowest), "sum_profit", shown(one.Profit))
	}
	return pyjson.Obj(
		"trade_count", traded, "closed_count", all.Trades, "performance_percent", percent, "profit_loss", profit,
		"best_percent", shown(all.Highest), "worst_percent", shown(all.Lowest), "by_action", rows,
	), nil
}

// shown is a figure, null when there is none that JSON has a word for.
func shown(x *float64) any {
	if x == nil || math.IsNaN(*x) || math.IsInf(*x, 0) {
		return nil
	}
	return *x
}

// limits are those of the configuration, as they are written there.
func (p *Pages) limits() *pyjson.Object {
	day, risk, hours := p.Config.Rule("day_trading"), p.Config.Rule("risk_management"), p.Config.Rule("market_hours")
	or := func(settings *pyjson.Object, key string, fallback any) any {
		if !settings.Has(key) {
			return fallback
		}
		return settings.Get(key)
	}
	zone := hours.Get("timezone")
	if !pyjson.Truthy(zone) {
		zone = nil
	}
	breakers, guard := rules.DayBreakersFrom(risk), rules.AccountGuardFrom(risk)
	return pyjson.Obj(
		"profit_target_percent", day.Get("percent_profit_wanted_per_days"),
		"stop_entries_above_percent", day.Get("dont_enter_trade_if_day_profit_is_more_than"),
		"max_day_loss_percent", day.Get("max_day_loss_percent"),
		"close_position_time", day.Get("close_position_time"),
		"max_trades_per_day", or(risk, "max_trades_per_day", 0),
		"cooldown_after_loss_minutes", or(risk, "cooldown_after_loss_minutes", 0),
		"max_consecutive_losses", breakers.MaxLosses, // 0 is off, here and below
		"max_drawdown_from_day_best_percent", breakers.MaxDrawdown,
		"pause_below_balance_eur", guard.BelowEUR,
		"pause_after_drawdown_percent", guard.DrawdownPercent,
		"trading_start_hour", hours.Get("trading_start_hour"),
		"trading_end_hour", hours.Get("trading_end_hour"),
		"risky_trading_start_hour", hours.Get("risky_trading_start_hour"),
		"risky_trading_start_minute", hours.Get("risky_trading_start_minute"),
		"market_timezone", zone, // of these hours and of close_position_time; null for the trading one
	)
}

// unusual is today on the US market when it is no ordinary day: closed, or closing early. nil on an ordinary one.
func unusual(days *calendar.Settings, now time.Time) *pyjson.Object {
	today := pytime.DateOf(now.In(days.Zone()))
	if day, is := market.Days().Closed(today); is {
		return pyjson.Obj("kind", "closed", "name", day.Name)
	}
	day, is := market.Days().EarlyClose(today)
	if !is {
		return nil
	}
	said := pyjson.Obj("kind", "early_close", "name", day.Name)
	for key, moment := range days.EarlyClose(day).All() {
		said.Set(key, moment)
	}
	return said
}

// closedToday says whether the trader takes no entry all day: the US market is closed, or the configuration says so.
func (p *Pages) closedToday(days *calendar.Settings, marketDay *pyjson.Object, now time.Time) bool {
	written, _ := days.ClosedDates()
	return marketDay.Get("kind") == "closed" || slices.Contains(written, pytime.DateOf(now.In(p.Zone)))
}

// cooldown is the time after a loss when the trader takes no entry.
func (p *Pages) cooldown(lost, now time.Time) *pyjson.Object {
	minutes := p.Config.Rule("risk_management").Get("cooldown_after_loss_minutes")
	wait, _ := pyjson.Number(minutes)
	if lost.IsZero() || wait <= 0 {
		return pyjson.Obj("last_loss_at", orNever(lost), "ends_at", nil, "active", false)
	}
	ends := lost.Add(time.Duration(pynum.RoundInt(wait*60e6)) * time.Microsecond)
	return pyjson.Obj("last_loss_at", lost, "ends_at", ends, "active", now.Before(ends))
}

// news is, while the trader keeps entries away from the US releases, the window it is in or the next one to start within a
// day, and how far the calendar goes.
func (p *Pages) news(now time.Time) any {
	settings := p.Config.Rule("macro_news")
	if settings == nil {
		return nil
	}
	rule, err := market.NewsRuleFrom(settings)
	if err != nil {
		return pyjson.Obj("window", nil, "known_until", nil, "readable", false)
	}
	iso := func(moment float64) string { return pytime.ISO(pytime.FromTimestamp(moment, time.UTC)) }
	var window, until any
	if next, is := rule.NextWindow(market.News(), pytime.Timestamp(now)); is {
		window = pyjson.Obj("event", next.Release.Kind, "released_at", iso(next.Release.Moment), "start", iso(next.Start), "end", iso(next.End))
	}
	if day, known := market.News().KnownUntil(rule.Kinds); known {
		until = day
	}
	return pyjson.Obj("window", window, "known_until", until, "readable", true)
}

// ofTheTrader is what the trader last said of itself under a name, false while it is not heard from.
func (p *Pages) ofTheTrader(ctx context.Context, now time.Time, name string) (said *pyjson.Object, heard bool, err error) {
	beats, err := p.Beats(ctx)
	if err != nil {
		return nil, false, err
	}
	beat, is := beats["trader"]
	if !is || now.Sub(beat.At) > silentAfter {
		return nil, false, nil
	}
	said, _ = beat.Figures.Get(name).(*pyjson.Object)
	return said, true, nil
}

// dayLimit is what the account may still lose today, as the trader last said it: null while it is not heard from, or does not
// size its orders to it yet; null figures while it does not know what the account was worth as the day began.
func (p *Pages) dayLimit(ctx context.Context, now time.Time) (any, error) {
	said, _, err := p.ofTheTrader(ctx, now, "day_limit")
	if err != nil || said == nil {
		return nil, err
	}
	return pyjson.Obj("result_percent", said.Get("result_percent"), "room_percent", said.Get("room_percent"),
		"next_order_percent", said.Get("next_order_percent")), nil
}

// saxoLogin is whether Saxo refuses to renew WATA's login, which keeps entries out, as the trader last said: null while it
// is not heard from.
func (p *Pages) saxoLogin(ctx context.Context, now time.Time) (any, error) {
	login, heard, err := p.ofTheTrader(ctx, now, "saxo_login")
	if err != nil || !heard {
		return nil, err
	}
	return pyjson.Obj(
		"renewal_failing_since", login.Get("renewal_failing_since"), "error", login.Get("error"), "lapses_at", login.Get("lapses_at"),
	), nil
}

// breakers are the day's figures that its breakers are counted on, null while they are off.
func (p *Pages) breakers(ctx context.Context) (any, error) {
	if set := rules.DayBreakersFrom(p.Config.Rule("risk_management")); set.MaxLosses == 0 && set.MaxDrawdown == 0 {
		return nil, nil
	}
	results, err := p.Book.DB.ResultsToday(ctx)
	if err != nil {
		return nil, err
	}
	best, now := rules.BestAndNow(results)
	return pyjson.Obj("losses_in_a_row", rules.LossesInARow(results), "day_best_percent", best, "day_percent", now), nil
}
