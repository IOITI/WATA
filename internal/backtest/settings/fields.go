package settings

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/rules/entrylimit"
	"github.com/IOITI/wata/internal/rules/twoparts"
)

// Kind is what a setting may be given.
type Kind string

// The kinds of settings.
const (
	Number  Kind = "number"
	Integer Kind = "integer"
	Boolean Kind = "boolean"
	Time    Kind = "time" // of the day, HH:MM
	Choice  Kind = "choice"
)

// The groups the form shows the settings in.
const (
	Entries   = "entries"
	Day       = "day"
	Exits     = "exits"
	Turbo     = "turbo"
	Sizing    = "sizing"
	Execution = "execution"
	Engine    = "engine"
)

// Field is a setting a run may change.
type Field struct {
	Name, Group string
	Kind        Kind
	Label       string
	Least, Most pynum.Number // of a number
	Choices     []string
	Unit        string
	Source      string // where the trading services read it; "" for the backtest's own
}

// Fields are the settings a run may change, as the form shows them. Those that are lists (the hours of the scaling, the
// bands of confidence, the closed dates) are shown there and changed in the configuration itself.
var Fields = []Field{
	{Name: "max_signal_age_seconds", Group: Entries, Kind: Integer, Label: "Signals older than this are refused", Least: pynum.Whole(1), Most: pynum.Whole(86400), Unit: "s",
		Source: "trade.rules.signal_validation.max_signal_age_seconds"},
	{Name: "trading_start_hour", Group: Entries, Kind: Integer, Label: "No entry before", Least: pynum.Whole(0), Most: pynum.Whole(23), Unit: "h",
		Source: "trade.rules.market_hours.trading_start_hour"},
	{Name: "trading_end_hour", Group: Entries, Kind: Integer, Label: "No entry from", Least: pynum.Whole(1), Most: pynum.Whole(24), Unit: "h",
		Source: "trade.rules.market_hours.trading_end_hour"},
	{Name: "risky_start_hour", Group: Entries, Kind: Integer, Label: "Risky hour from", Least: pynum.Whole(0), Most: pynum.Whole(23), Unit: "h",
		Source: "trade.rules.market_hours.risky_trading_start_hour"},
	{Name: "risky_start_minute", Group: Entries, Kind: Integer, Label: "Risky from minute", Least: pynum.Whole(0), Most: pynum.Whole(59), Unit: "min",
		Source: "trade.rules.market_hours.risky_trading_start_minute"},
	{Name: "market_timezone", Group: Entries, Kind: Choice, Label: "These hours and the close are of", Choices: []string{"trading", "America/New_York", "Europe/Paris"},
		Source: "trade.rules.market_hours.timezone"},
	{Name: "cooldown_after_loss_minutes", Group: Entries, Kind: Integer, Label: "No entry after a losing trade for", Least: pynum.Whole(0), Most: pynum.Whole(1440), Unit: "min",
		Source: "trade.rules.risk_management.cooldown_after_loss_minutes"},
	{Name: "max_trades_per_day", Group: Entries, Kind: Integer, Label: "Entries per day at most (0: no limit)", Least: pynum.Whole(0), Most: pynum.Whole(1000),
		Source: "trade.rules.risk_management.max_trades_per_day"},
	{Name: "max_consecutive_losses", Group: Entries, Kind: Integer, Label: "No more entry today after this many losses in a row (0: off)", Least: pynum.Whole(0), Most: pynum.Whole(1000),
		Source: "trade.rules.risk_management.max_consecutive_losses"},
	{Name: "max_drawdown_from_day_best_percent", Group: Entries, Kind: Number, Label: "No more entry today this far under the day's best (0: off)", Least: pynum.Whole(0), Most: pynum.Whole(1000), Unit: "points",
		Source: "trade.rules.risk_management.max_drawdown_from_day_best_percent"},
	{Name: "pause_below_balance_eur", Group: Entries, Kind: Number, Label: "Entries paused once the account is under (0: off)", Least: pynum.Whole(0), Most: pynum.Real(1e9), Unit: "€",
		Source: "trade.rules.risk_management.pause_below_balance_eur"},
	{Name: "pause_after_drawdown_percent", Group: Entries, Kind: Number, Label: "Entries paused once the account is this far under its highest (0: off)", Least: pynum.Whole(0), Most: pynum.Whole(100), Unit: "%",
		Source: "trade.rules.risk_management.pause_after_drawdown_percent"},
	{Name: "min_confidence", Group: Entries, Kind: Number, Label: "Entries under this confidence are refused", Least: pynum.Whole(0), Most: pynum.Whole(100),
		Source: "trade.config.position_sizing.confidence_scaling.min_confidence_threshold"},
	{Name: "news_window", Group: Entries, Kind: Boolean, Label: "No entry around US releases",
		Source: "trade.rules.macro_news"},
	{Name: "news_minutes_before", Group: Entries, Kind: Integer, Label: "From this long before a release", Least: pynum.Whole(0), Most: pynum.Whole(120), Unit: "min",
		Source: "trade.rules.macro_news.minutes_before"},
	{Name: "news_minutes_after", Group: Entries, Kind: Integer, Label: "Until this long after it", Least: pynum.Whole(0), Most: pynum.Whole(120), Unit: "min",
		Source: "trade.rules.macro_news.minutes_after"},
	{Name: "news_minutes_after_fomc", Group: Entries, Kind: Integer, Label: "Until this long after an FOMC statement", Least: pynum.Whole(0), Most: pynum.Whole(180), Unit: "min",
		Source: "trade.rules.macro_news.minutes_after_fomc"},
	{Name: "news_fomc", Group: Entries, Kind: Boolean, Label: "Around FOMC statements",
		Source: "trade.rules.macro_news.events"},
	{Name: "news_cpi", Group: Entries, Kind: Boolean, Label: "Around CPI", Source: "trade.rules.macro_news.events"},
	{Name: "news_nfp", Group: Entries, Kind: Boolean, Label: "Around the jobs report (NFP)",
		Source: "trade.rules.macro_news.events"},
	{Name: "news_pce", Group: Entries, Kind: Boolean, Label: "Around PCE", Source: "trade.rules.macro_news.events"},
	{Name: "news_ppi", Group: Entries, Kind: Boolean, Label: "Around producer prices (PPI)",
		Source: "trade.rules.macro_news.events"},
	{Name: "news_retail", Group: Entries, Kind: Boolean, Label: "Around retail sales",
		Source: "trade.rules.macro_news.events"},
	{Name: "news_gdp", Group: Entries, Kind: Boolean, Label: "Around the GDP's advance estimate",
		Source: "trade.rules.macro_news.events"},
	{Name: "news_jolts", Group: Entries, Kind: Boolean, Label: "Around job openings (JOLTS)",
		Source: "trade.rules.macro_news.events"},
	{Name: "limit_reference", Group: Entries, Kind: Choice, Label: "Entries bought with a limit, counted from the ask, or from the ask the index says (off: at the market)", Choices: []string{entrylimit.Off, entrylimit.OnAsk, entrylimit.OnIndex}},
	{Name: "limit_percent", Group: Entries, Kind: Number, Label: "The limit is this far over it (under it below 0)", Least: pynum.Whole(-10), Most: pynum.Whole(10), Unit: "%"},
	{Name: "limit_wait_seconds", Group: Entries, Kind: Number, Label: "The order waits this long for it (0: filled at once or not at all)", Least: pynum.Whole(0), Most: pynum.Whole(entrylimit.LongestWait), Unit: "s"},
	{Name: "limit_unfilled", Group: Entries, Kind: Choice, Label: "Not filled by then, it buys nothing, or at the market", Choices: []string{entrylimit.Nothing, entrylimit.Market}},
	{Name: "limit_paid", Group: Entries, Kind: Choice, Label: "Filled, it pays the live price, or its limit", Choices: []string{entrylimit.Live, entrylimit.AtLimit}},
	{Name: "no_entry_above_day_profit", Group: Day, Kind: Number, Label: "No new entry once the day is above", Least: pynum.Real(0.01), Most: pynum.Whole(10000), Unit: "%",
		Source: "trade.rules.day_trading.dont_enter_trade_if_day_profit_is_more_than"},
	{Name: "max_day_loss", Group: Day, Kind: Number, Label: "No new entry once the day is below", Least: pynum.Whole(-100), Most: pynum.Real(-0.01), Unit: "%",
		Source: "trade.rules.day_trading.max_day_loss_percent"},
	{Name: "size_to_day_loss", Group: Day, Kind: Boolean, Label: "Orders sized so that no stop takes the day below it",
		Source: "trade.rules.risk_management.size_to_day_loss"},
	{Name: "stop_overshoot_percent", Group: Day, Kind: Number, Label: "A position is counted to be sold this far past its stop (orders sized to the day's loss)", Least: pynum.Whole(0), Most: pynum.Real(rules.MaxOvershoot), Unit: "points",
		Source: "trade.rules.risk_management.stop_overshoot_percent"},
	{Name: "day_profit_target", Group: Day, Kind: Number, Label: "Sell once the day would reach", Least: pynum.Real(0.01), Most: pynum.Whole(10000), Unit: "%",
		Source: "trade.rules.day_trading.percent_profit_wanted_per_days"},
	{Name: "close_position_time", Group: Day, Kind: Time, Label: "Everything is sold at", Unit: "local time",
		Source: "trade.rules.day_trading.close_position_time"},
	{Name: "stoploss_percent", Group: Exits, Kind: Number, Label: "Stop-loss", Least: pynum.Whole(-100), Most: pynum.Real(-0.1), Unit: "%",
		Source: "trade.config.position_management.performance_thresholds.stoploss_percent"},
	{Name: "max_profit_percent", Group: Exits, Kind: Number, Label: "Take-profit", Least: pynum.Real(0.1), Most: pynum.Whole(10000), Unit: "%",
		Source: "trade.config.position_management.performance_thresholds.max_profit_percent"},
	{Name: "trailing_enabled", Group: Exits, Kind: Boolean, Label: "Trailing stop",
		Source: "trade.config.position_management.performance_thresholds.trailing_stop.enabled"},
	{Name: "trailing_activation_percent", Group: Exits, Kind: Number, Label: "Gain that arms the trailing stop", Least: pynum.Whole(0), Most: pynum.Whole(1000), Unit: "%",
		Source: "trade.config.position_management.performance_thresholds.trailing_stop.activation_percent"},
	{Name: "trailing_drawdown_percent", Group: Exits, Kind: Number, Label: "Fall from the best that sells", Least: pynum.Real(0.1), Most: pynum.Whole(1000), Unit: "%",
		Source: "trade.config.position_management.performance_thresholds.trailing_stop.drawdown_percent"},
	{Name: "first_target_percent", Group: Exits, Kind: Number, Label: "Sell a first part once the gain reaches (0: sold whole)", Least: pynum.Whole(0), Most: pynum.Whole(10000), Unit: "%"},
	{Name: "first_share_percent", Group: Exits, Kind: Number, Label: "Share of the turbos sold first", Least: pynum.Whole(1), Most: pynum.Whole(99), Unit: "%"},
	{Name: "rest_stop", Group: Exits, Kind: Choice, Label: "The stop of the rest then goes to the price paid, to a result, or stays", Choices: []string{twoparts.PricePaid, twoparts.AResult, twoparts.Unchanged}},
	{Name: "rest_stop_percent", Group: Exits, Kind: Number, Label: "The result it goes to", Least: pynum.Whole(-100), Most: pynum.Whole(1000), Unit: "%"},
	{Name: "news_flatten_minutes_before", Group: Exits, Kind: Integer, Label: "Sell what is held from this long before a release", Least: pynum.Whole(0), Most: pynum.Whole(120), Unit: "min",
		Source: "trade.rules.macro_news.flatten_minutes_before"},
	{Name: "wait_for_fresh_quote", Group: Exits, Kind: Boolean, Label: "Exits wait for the turbo's first quote after the purchase",
		Source: "trade.config.position_management.wait_for_fresh_quote"},
	{Name: "index_between_quotes", Group: Exits, Kind: Boolean, Label: "Exits judged on the index between the turbo's quotes",
		Source: "trade.config.position_management.index_between_quotes"},
	{Name: "close_on_refused_entry", Group: Exits, Kind: Boolean, Label: "A refused entry still sells the position held the other way",
		Source: "trade.config.position_management.close_on_refused_entry"},
	{Name: "turbo_min_price", Group: Turbo, Kind: Number, Label: "Turbos priced from", Least: pynum.Real(0.01), Most: pynum.Whole(10000),
		Source: "trade.config.turbo_preference.price_range.min"},
	{Name: "max_spread_percent", Group: Turbo, Kind: Number, Label: "No turbo whose spread is wider than (0: no limit)", Least: pynum.Whole(0), Most: pynum.Whole(100), Unit: "% of its ask",
		Source: "trade.config.turbo_preference.max_spread_percent"},
	{Name: "turbo_max_price", Group: Turbo, Kind: Number, Label: "Turbos priced up to", Least: pynum.Real(0.01), Most: pynum.Whole(10000),
		Source: "trade.config.turbo_preference.price_range.max"},
	{Name: "funds_percent", Group: Sizing, Kind: Number, Label: "Share of the account used", Least: pynum.Whole(1), Most: pynum.Whole(100), Unit: "%",
		Source: "trade.config.buying_power.max_account_funds_to_use_percentage"},
	{Name: "reserve_cash_percent", Group: Sizing, Kind: Number, Label: "Cash kept aside (above 0: the new position is bought first)", Least: pynum.Whole(0), Most: pynum.Whole(99), Unit: "%",
		Source: "trade.config.buying_power.reserve_cash_percent"},
	{Name: "safety_units", Group: Sizing, Kind: Number, Label: "Turbos left out of each order, for safety", Least: pynum.Whole(0), Most: pynum.Whole(1000),
		Source: "trade.config.buying_power.safety_margins.bid_calculation"},
	{Name: "funds_retry_percent", Group: Sizing, Kind: Number, Label: "An order Saxo refuses for funds is sent again sized this much above the ask, more each time (0: never)", Least: pynum.Whole(0), Most: pynum.Real(25.0), Unit: "%",
		Source: "trade.config.buying_power.safety_margins.funds_retry_percent"},
	{Name: "funds_retries", Group: Sizing, Kind: Integer, Label: "Times an order refused for funds is sent again", Least: pynum.Whole(0), Most: pynum.Whole(3),
		Source: "trade.config.buying_power.safety_margins.funds_retries"},
	{Name: "time_scaling_enabled", Group: Sizing, Kind: Boolean, Label: "Smaller orders at some hours",
		Source: "trade.config.position_sizing.time_of_day_scaling.enabled"},
	{Name: "confidence_enabled", Group: Sizing, Kind: Boolean, Label: "Orders sized by the signal's confidence",
		Source: "trade.config.position_sizing.confidence_scaling.enabled"},
	{Name: "capital", Group: Execution, Kind: Number, Label: "Account at the start", Least: pynum.Whole(1), Most: pynum.Real(1e9), Unit: "€"},
	{Name: "execution", Group: Execution, Kind: Choice, Label: "Order times and prices: fixed, or drawn from WATA's own orders", Choices: []string{"fixed", "measured"}},
	{Name: "signal_delay_seconds", Group: Execution, Kind: Number, Label: "From a signal to the trader", Least: pynum.Whole(0), Most: pynum.Whole(600), Unit: "s"},
	{Name: "order_seconds", Group: Execution, Kind: Number, Label: "From an order to its fill", Least: pynum.Whole(0), Most: pynum.Whole(600), Unit: "s"},
	{Name: "close_wait_seconds", Group: Execution, Kind: Number, Label: "From a sale to the next purchase", Least: pynum.Whole(0), Most: pynum.Whole(600), Unit: "s"},
	{Name: "stop_fill", Group: Execution, Kind: Choice, Label: "A stop crossed inside ten seconds sells at", Choices: []string{"worst", "level"}},
	{Name: "fill_price", Group: Execution, Kind: Choice, Label: "An order is priced at the turbo's quote standing then, or at its next", Choices: []string{"standing", "next"}},
	{Name: "slippage", Group: Execution, Kind: Number, Label: "Worse price per turbo on each fill", Least: pynum.Whole(0), Most: pynum.Whole(1000)},
	{Name: "exit_slippage_percent", Group: Execution, Kind: Number, Label: "The monitor's exits fill this much under the bid that decided them", Least: pynum.Whole(0), Most: pynum.Whole(10), Unit: "%"},
	{Name: "fill_noise_percent", Group: Execution, Kind: Number, Label: "Each fill moved at random by up to this share of its price", Least: pynum.Whole(0), Most: pynum.Whole(10), Unit: "%"},
	{Name: "fill_noise_seed", Group: Execution, Kind: Integer, Label: "The draw of the fills' random moves", Least: pynum.Whole(1), Most: pynum.Whole(1000000)},
	{Name: "commission_per_order", Group: Execution, Kind: Number, Label: "Commission per order", Least: pynum.Whole(0), Most: pynum.Whole(1000), Unit: "€"},
	{Name: "commission_percent", Group: Execution, Kind: Number, Label: "Commission on the amount of each order", Least: pynum.Whole(0), Most: pynum.Whole(10), Unit: "%"},
	{Name: "history_days", Group: Engine, Kind: Integer, Label: "Days of bars before each day's run", Least: pynum.Whole(0), Most: pynum.Whole(30), Unit: "days",
		Source: "trade.config.ta_engine.history_days"},
	{Name: "restart_time", Group: Engine, Kind: Time, Label: "The engine starts each day again at", Unit: "UTC",
		Source: "trade.config.ta_engine.restart_time"},
}

// FieldOf is the setting of that name a run may change.
func FieldOf(name string) (Field, bool) {
	i := slices.IndexFunc(Fields, func(one Field) bool { return one.Name == name })
	if i < 0 {
		return Field{}, false
	}
	return Fields[i], true
}

var timeOfDay = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)

// checked is a value given to the field as it is kept, or why it cannot be.
func (f *Field) checked(value any) (any, error) {
	switch f.Kind {
	case Boolean:
		if _, is := value.(bool); !is {
			return nil, fmt.Errorf("'%s' is on or off", f.Label)
		}
		return value, nil
	case Time:
		if text, is := value.(string); !is || !timeOfDay.MatchString(text) {
			return nil, fmt.Errorf("'%s' is a time of day, HH:MM", f.Label)
		}
		return value, nil
	case Choice:
		if text, is := value.(string); !is || !slices.Contains(f.Choices, text) {
			return nil, fmt.Errorf("'%s' is one of %s", f.Label, strings.Join(f.Choices, ", "))
		}
		return value, nil
	}
	n, is := pyjson.Kept(value)
	if !is {
		return nil, fmt.Errorf("'%s' needs a number", f.Label)
	}
	if f.Kind == Integer && n.Float() != math.Trunc(n.Float()) {
		return nil, fmt.Errorf("'%s' needs a whole number", f.Label)
	}
	if n.Float() < f.Least.Float() || n.Float() > f.Most.Float() {
		return nil, fmt.Errorf("'%s' must be between %s and %s (%s)", f.Label, pynum.General(f.Least.Float(), 6), pynum.General(f.Most.Float(), 6), f.Name)
	}
	if f.Kind == Integer {
		return pynum.Whole(int64(n.Float())), nil
	}
	return n, nil
}

// Changes are what a run changed of the settings it was made from: what differs alone, by name, and what each was.
type Changes struct{ Kept, Before *pyjson.Object }

// With gives the settings with the changes a run asks for, by name, each checked.
func (s Settings) With(asked *pyjson.Object) (Settings, Changes, error) {
	changes := Changes{&pyjson.Object{}, &pyjson.Object{}}
	changed := s
	for name, value := range asked.All() {
		field, known := FieldOf(name)
		if !known {
			return s, changes, fmt.Errorf("'%s' is not a setting a backtest can change", name)
		}
		value, err := field.checked(value)
		if err != nil {
			return s, changes, err
		}
		before := s.Value(name)
		if same(value, before) {
			continue
		}
		if err := changed.set(name, value); err != nil {
			return s, changes, err
		}
		changes.Kept.Set(name, value)
		changes.Before.Set(name, before)
	}
	if changed.StartHour.Float() >= changed.EndHour.Float() {
		return s, changes, errors.New("The hours of entry end before they start")
	}
	if changed.MinPrice.Float() > changed.MaxPrice.Float() {
		return s, changes, errors.New("The turbos' lowest price is above their highest")
	}
	return changed, changes, nil
}

// same says whether two values are equal: 15 is 15.0.
func same(a, b any) bool {
	x, isX := pyjson.Number(a)
	y, isY := pyjson.Number(b)
	if isX && isY {
		return x == y
	}
	return !isX && !isY && a == b
}

// Options are the settings a run may change with their values, for the form.
func (s *Settings) Options() []*pyjson.Object {
	options := make([]*pyjson.Object, len(Fields))
	for i, field := range Fields {
		var least, most any
		if field.Kind == Number || field.Kind == Integer {
			least, most = field.Least, field.Most
		}
		options[i] = pyjson.Obj(
			"name", field.Name, "group", field.Group, "kind", string(field.Kind), "label", field.Label, "least", least, "most", most,
			"choices", field.Choices, "unit", field.Unit, "source", field.Source, "value", s.Value(field.Name),
		)
	}
	return options
}
