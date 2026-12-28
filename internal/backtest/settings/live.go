package settings

import (
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// live is a config.json, read as it is.
type live struct{ *pyjson.Object }

// Value is what is at a path, nil when there is nothing.
func (l live) Value(path string) any {
	var node any = l.Object
	for part := range strings.SplitSeq(path, ".") {
		object, _ := node.(*pyjson.Object)
		node = object.Get(part)
	}
	return node
}

func (l live) section(path string) *pyjson.Object {
	found, _ := l.Value(path).(*pyjson.Object)
	return found
}

// rule is the settings of the first rule of a type.
func (l live) rule(kind string) (settings *pyjson.Object, found bool) {
	all, _ := l.Value("trade.rules").([]any)
	for _, one := range all {
		if rule, is := one.(*pyjson.Object); is && rule.Get("rule_type") == kind {
			settings, _ = rule.Get("rule_config").(*pyjson.Object)
			return settings, true
		}
	}
	return nil, false
}

// Live are the rules and settings of WATA's configuration, read where and as the trader, the position monitor, the
// scheduler and the TA engine read them, with their defaults. Of the backtest's own, a new run starts with DefaultCapital,
// or with another when it is given, and is priced at the turbo's next quote, which WATA's real fills are nearer to.
func Live(configuration *pyjson.Object, capital *float64) Settings {
	config, s := live{configuration}, Default()
	take := func(name string, from *pyjson.Object, key string) {
		if !from.Has(key) {
			return
		}
		before := s
		if s.set(name, from.Get(key)) != nil {
			s = before
		}
	}

	take("timezone", config.section("trade.config.general"), "timezone")

	hours, _ := config.rule("market_hours")
	if field, _ := FieldOf("market_timezone"); slices.Contains(field.Choices, textOf(hours.Get("timezone"))) {
		take("market_timezone", hours, "timezone")
	}
	take("trading_start_hour", hours, "trading_start_hour")
	take("trading_end_hour", hours, "trading_end_hour")
	take("risky_start_hour", hours, "risky_trading_start_hour")
	take("risky_start_minute", hours, "risky_trading_start_minute")
	validation, _ := config.rule("signal_validation")
	take("max_signal_age_seconds", validation, "max_signal_age_seconds")
	closed, _ := config.rule("market_closed_dates")
	take("closed_dates", closed, "market_closed_dates")
	allowed, _ := config.rule("allowed_indices")
	indices, _ := allowed.Get("indice_ids").(*pyjson.Object)
	s.Indices = nil
	for name := range indices.All() {
		s.Indices = append(s.Indices, name)
	}

	risk, _ := config.rule("risk_management")
	take("cooldown_after_loss_minutes", risk, "cooldown_after_loss_minutes")
	take("max_trades_per_day", risk, "max_trades_per_day")
	breakers, guard := rules.DayBreakersFrom(risk), rules.AccountGuardFrom(risk)
	s.MaxLosses, s.MaxDayDrawdown = pynum.Whole(int64(breakers.MaxLosses)), pynum.Real(breakers.MaxDrawdown)
	s.PauseBelow, s.PauseDrawdown = pynum.Real(guard.BelowEUR), pynum.Real(guard.DrawdownPercent)
	if news, there := config.rule("macro_news"); there {
		if rule, err := market.NewsRuleFrom(news); err == nil {
			s.keepAwayFrom(rule)
		}
	}

	day, _ := config.rule("day_trading")
	take("no_entry_above_day_profit", day, "dont_enter_trade_if_day_profit_is_more_than")
	take("max_day_loss", day, "max_day_loss_percent")
	take("day_profit_target", day, "percent_profit_wanted_per_days")
	take("close_position_time", day, "close_position_time")

	management := config.section("trade.config.position_management")
	thresholds := config.section("trade.config.position_management.performance_thresholds")
	trailing, _ := thresholds.Get("trailing_stop").(*pyjson.Object)
	take("stoploss_percent", thresholds, "stoploss_percent")
	take("max_profit_percent", thresholds, "max_profit_percent")
	s.Trailing = pyjson.Truthy(trailing.Get("enabled"))
	limit := rules.DayLimitFrom(risk, s.MaxDayLoss, s.StopLoss)
	s.SizeToDayLoss, s.StopOvershoot = limit.On, pynum.Real(limit.Overshoot)
	take("trailing_activation_percent", trailing, "activation_percent")
	take("trailing_drawdown_percent", trailing, "drawdown_percent")
	s.WaitForFreshQuote, s.IndexBetweenQuotes = turbo.WaitForFreshQuote(management), turbo.IndexBetweenQuotes(management)
	s.CloseOnRefusedEntry = rules.CloseOnRefusedEntry(management)
	s.IndexEpic = turbo.FollowedEpic(config.section("trade.config.capital_feed"), indices)

	preference, prices := config.section("trade.config.turbo_preference"), config.section("trade.config.turbo_preference.price_range")
	take("turbo_min_price", prices, "min")
	take("turbo_max_price", prices, "max")
	if pyjson.Truthy(preference.Get("max_spread_percent")) {
		take("max_spread_percent", preference, "max_spread_percent")
	}

	buying := config.section("trade.config.buying_power")
	margins, _ := buying.Get("safety_margins").(*pyjson.Object)
	take("funds_percent", buying, "max_account_funds_to_use_percentage")
	take("reserve_cash_percent", buying, "reserve_cash_percent")
	take("safety_units", margins, "bid_calculation")
	retry := rules.FundsRetryFrom(buying)
	s.FundsRetryPercent, s.FundsRetries = pynum.Real(retry.Percent), pynum.Whole(int64(retry.Retries))
	s.scaled(config.section("trade.config.position_sizing"))

	if capital != nil {
		s.Capital = pynum.Real(*capital)
	}
	s.FillPrice, s.ExitSlippage = Next, pynum.Real(exitSlippage)
	engine, err := pine.ReadEngineSettings(config)
	if err != nil {
		engine = pine.DefaultEngineSettings()
	}
	s.HistoryDays, s.RestartTime = pynum.Whole(int64(engine.HistoryDays)), engine.RestartTime
	return s
}

func (s *Settings) keepAwayFrom(rule market.NewsRule) {
	s.News = true
	s.NewsBefore, s.NewsAfter = pynum.Whole(int64(rule.MinutesBefore)), pynum.Whole(int64(rule.MinutesAfter))
	s.NewsAfterFOMC, s.NewsFlatten = pynum.Whole(int64(rule.MinutesAfterFOMC)), pynum.Whole(int64(rule.FlattenMinutesBefore))
	for i, on := range []*bool{&s.NewsFOMC, &s.NewsCPI, &s.NewsNFP, &s.NewsPCE, &s.NewsPPI, &s.NewsRetail, &s.NewsGDP, &s.NewsJOLTS} {
		*on = slices.Contains(rule.Kinds, market.Kinds[i])
	}
}

// scaled reads how much of the account an entry takes: by its hour, and by its confidence.
func (s *Settings) scaled(sizing *pyjson.Object) {
	or := func(from *pyjson.Object, key string, usual pynum.Number) pynum.Number {
		if number, is := pyjson.Kept(from.Get(key)); is {
			return number
		}
		return usual
	}
	minutes := func(period *pyjson.Object, hour, minute string) pynum.Number {
		hours, more := or(period, hour, pynum.Whole(0)), or(period, minute, pynum.Whole(0))
		if hours.IsWhole() && more.IsWhole() {
			return pynum.Whole(int64(hours.Float())*60 + int64(more.Float()))
		}
		return pynum.Real(float64(hours.Float()*60) + more.Float())
	}
	hundred := pynum.Whole(100)

	byHour, _ := sizing.Get("time_of_day_scaling").(*pyjson.Object)
	s.ScaleByHour = pyjson.Truthy(byHour.Get("enabled"))
	each(byHour.Get("periods"), func(period *pyjson.Object) bool {
		s.Periods = append(s.Periods, rules.Period{
			Start: minutes(period, "start_hour", "start_minute"), End: minutes(period, "end_hour", "end_minute"),
			Percent: or(period, "scale_percent", hundred), Label: textOf(period.Get("label")),
		})
		return true
	})
	confidence, _ := sizing.Get("confidence_scaling").(*pyjson.Object)
	s.ScaleByConfidence = pyjson.Truthy(confidence.Get("enabled"))
	s.LeastConfidence = or(confidence, "min_confidence_threshold", s.LeastConfidence)
	s.DefaultConfidence = or(confidence, "default_confidence", s.DefaultConfidence)
	each(confidence.Get("scaling_rules"), func(band *pyjson.Object) bool {
		s.Bands = append(s.Bands, rules.Band{
			From: or(band, "min_confidence", pynum.Whole(0)), Below: or(band, "max_confidence", pynum.Whole(0)),
			Percent: or(band, "scale_percent", hundred), Label: textOf(band.Get("label")),
		})
		return true
	})
}

func textOf(value any) string {
	text, _ := value.(string)
	return text
}
