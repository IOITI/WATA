package config

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// The operator reads these refusals in the Configuration page, word for word, one at a time: the first one found.
// Their order and their words are Python's.

// check goes through every check, and gives the first refusal.
func (c *Config) check() error {
	for _, one := range []func() error{
		c.checkRequired, c.checkSaxoApp, c.checkLogging, c.checkRules, c.checkTimezone, c.checkTradeFields,
		c.checkNumbers, c.checkThresholds, c.checkProtectiveStop, c.checkSwitches, c.checkOrders, c.checkReporting,
		c.checkWatchlist, c.checkTelegram,
	} {
		if err := one(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) checkRequired() error {
	var missing []string
	for _, path := range []string{
		"authentication.persistant.token_path",
		"webserver.persistant.token_path",
		"logging.persistant.log_path",
		"logging.level",
		"rabbitmq.hostname",
		"rabbitmq.authentication.username",
		"rabbitmq.authentication.password",
		"duckdb.persistant.db_path",
		"trade.rules",
		"trade.config.turbo_preference.exchange_id",
		"trade.config.buying_power.max_account_funds_to_use_percentage",
		"trade.persistant.last_action_file",
	} {
		value, err := c.lookup(path)
		if err != nil {
			return err
		}
		if value == nil {
			missing = append(missing, path)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("Missing required configuration sections: %s", strings.Join(missing, ", "))
	}
	return nil
}

// checkSaxoApp looks at Saxo's app where the file still holds it, its place of before: its key and its secret
// together, or neither once the purge took them out.
func (c *Config) checkSaxoApp() error {
	value, err := c.lookup("authentication.saxo.app_config_object")
	if err != nil || value == nil {
		return err
	}
	app, is := value.(*pyjson.Object)
	if !is {
		return errors.New("Config field 'authentication.saxo.app_config_object' must be an object")
	}
	var missing []string
	for _, field := range []string{"AppKey", "AppSecret"} {
		if !pyjson.Truthy(app.Get(field)) {
			missing = append(missing, field)
		}
	}
	if len(missing) == 1 {
		return fmt.Errorf("Missing required Saxo authentication fields: %s", missing[0])
	}
	return nil
}

func (c *Config) checkLogging() error {
	if c.Value("webserver.app_secret") == "CHANGE_THIS_TO_A_STRONG_SECRET_KEY" {
		c.warn("webserver.app_secret is using the default value. For production, it should be changed to a strong secret key.")
	}
	logging := c.Section("logging")
	if !pyjson.Truthy(logging.Get("format")) {
		c.warn("Logging format not specified, using default format")
		logging.Set("format", DefaultLogFormat)
	}
	level, is := logging.Get("level").(string)
	if !is {
		return noAttribute(logging.Get("level"), "upper")
	}
	levels := []string{"DEBUG", "INFO", "WARNING", "ERROR", "CRITICAL"}
	if level = strings.ToUpper(level); !slices.Contains(levels, level) {
		return fmt.Errorf("Invalid logging level: %s. Must be one of %s", level, pytext.ReprOf(levels))
	}
	return nil
}

func (c *Config) warn(text string) { c.Warnings = append(c.Warnings, text) }

func (c *Config) checkRules() error {
	list, is := c.Value("trade.rules").([]any)
	if !is {
		return errors.New("trade.rules must be a list")
	}
	mode, err := c.lookup("trade.config.trading_mode")
	if err != nil {
		return err
	}
	required := []string{"allowed_indices", "market_closed_dates", "signal_validation", "market_hours"}
	if mode == "day_trading" {
		required = append(required, "day_trading")
	}
	found := make([]*pyjson.Object, len(list))
	for i, rule := range list {
		if found[i], is = rule.(*pyjson.Object); !is {
			return noAttribute(rule, "get")
		}
	}
	missing := slices.DeleteFunc(required, func(kind string) bool {
		return slices.ContainsFunc(found, func(rule *pyjson.Object) bool { return rule.Get("rule_type") == kind })
	})
	if len(missing) > 0 {
		return fmt.Errorf("Missing required trading rules: %s", strings.Join(missing, ", "))
	}
	for _, rule := range found {
		if err := checkRule(rule); err != nil {
			return err
		}
	}
	return nil
}

func checkRule(rule *pyjson.Object) error {
	kind, name, settings := rule.Get("rule_type"), rule.Get("rule_name"), rule.Get("rule_config")
	if !pyjson.Truthy(kind) || !pyjson.Truthy(name) || !pyjson.Truthy(settings) {
		return errors.New("Invalid rule structure. Each rule must have rule_type, rule_name, and rule_config")
	}
	check, known := ruleChecks[pytext.Str(kind)]
	if !known {
		return nil
	}
	object, is := settings.(*pyjson.Object)
	if !is && kind != "macro_news" { // whose own check says it
		return noAttribute(settings, "get")
	}
	if err := check(object); err != nil {
		var crash *Crash
		if errors.As(err, &crash) {
			return err
		}
		return fmt.Errorf("Rule %s: %w", pytext.Str(name), err)
	}
	return nil
}

// Crash is a value that a check could not even look at: Python stopped there on an error of its own, which the console says
// with its kind.
type Crash struct{ Kind, Said string }

func (c *Crash) Error() string { return c.Said }

var ruleChecks = map[string]func(*pyjson.Object) error{
	"allowed_indices":     checkAllowedIndices,
	"market_closed_dates": checkClosedDates,
	"day_trading":         checkDayTrading,
	"signal_validation":   checkSignalValidation,
	"market_hours":        checkMarketHours,
	"macro_news": func(settings *pyjson.Object) error {
		if settings == nil {
			return errors.New("macro_news: rule_config must be an object")
		}
		_, err := market.NewsRuleFrom(settings)
		return err
	},
	"risk_management": func(settings *pyjson.Object) error {
		for _, check := range []func(*pyjson.Object) error{checkLimits, rules.CheckAccountGuard, rules.CheckDayBreakers, rules.CheckDayLimit, rules.CheckEdgeGuard} {
			if err := check(settings); err != nil {
				return err
			}
		}
		return nil
	},
}

// checkLimits wants a number of each limit that the checks of an entry go by. Python let a null and a number written as a
// text through, on which the trader, the position monitor and the scheduler then did not start.
func checkLimits(settings *pyjson.Object) error {
	for _, limit := range []string{"cooldown_after_loss_minutes", "max_trades_per_day"} {
		if _, is := pyjson.Real(settings.Get(limit)); !is && settings.Has(limit) {
			return errors.New("risk_management." + limit + " must be a number (0: off)")
		}
	}
	return nil
}

func checkAllowedIndices(settings *pyjson.Object) error {
	if _, is := settings.Get("indice_ids").(*pyjson.Object); !is {
		return errors.New("indice_ids must be a dictionary")
	}
	return nil
}

var (
	closedDate = regexp.MustCompile(`^\p{Nd}{2}/\p{Nd}{2}/\p{Nd}{4}$`)
	closeTime  = regexp.MustCompile(`^([01]?[0-9]|2[0-3]):[0-5][0-9]$`)
)

// notAText is Python's refusal of a value handed to a pattern that is no text.
func notAText(value any) error {
	return &Crash{"TypeError", fmt.Sprintf("expected string or bytes-like object, got '%s'", pyjson.TypeName(value))}
}

func checkClosedDates(settings *pyjson.Object) error {
	dates, is := settings.Get("market_closed_dates").([]any)
	if !is {
		return errors.New("market_closed_dates must be a list")
	}
	for _, date := range dates {
		text, is := date.(string)
		if !is {
			return notAText(date)
		}
		if !closedDate.MatchString(text) {
			return fmt.Errorf("Invalid date format '%s'. Expected format: DD/MM/YYYY", text)
		}
	}
	return nil
}

// field is a required number of a rule, its bounds included.
type field struct {
	name      string
	low, high int
}

func missingField(name string) error { return fmt.Errorf("Missing required field '%s'", name) }

func (f field) between(value any) error {
	if x, _ := pyjson.Real(value); !(x >= float64(f.low) && x <= float64(f.high)) {
		return fmt.Errorf("Field '%s' must be between %d and %d", f.name, f.low, f.high)
	}
	return nil
}

func checkDayTrading(settings *pyjson.Object) error {
	for _, f := range []field{
		{"percent_profit_wanted_per_days", 0, 100},
		{"dont_enter_trade_if_day_profit_is_more_than", 0, 100},
		{"max_day_loss_percent", -100, 0},
	} {
		value := settings.Get(f.name)
		if value == nil {
			return missingField(f.name)
		}
		// Written with a point: -25.0, never -25.
		if _, is := value.(float64); !is {
			return fmt.Errorf("Field '%s' must be a float", f.name)
		}
		if err := f.between(value); err != nil {
			return err
		}
	}
	sale := settings.Get("close_position_time")
	if !pyjson.Truthy(sale) {
		return missingField("close_position_time")
	}
	text, is := sale.(string)
	if !is {
		return notAText(sale)
	}
	if !closeTime.MatchString(text) {
		return fmt.Errorf("Invalid time format '%s'. Expected format: HH:MM", text)
	}
	return nil
}

func checkSignalValidation(settings *pyjson.Object) error {
	age := settings.Get("max_signal_age_seconds")
	if age == nil {
		return missingField("max_signal_age_seconds")
	}
	if seconds, _ := pyjson.Real(age); !pyjson.IsInt(age) || seconds <= 0 {
		return errors.New("max_signal_age_seconds must be a positive integer")
	}
	return nil
}

func checkMarketHours(settings *pyjson.Object) error {
	hour := map[string]float64{}
	for _, f := range []field{
		{"trading_start_hour", 0, 23}, {"trading_end_hour", 0, 23},
		{"risky_trading_start_hour", 0, 23}, {"risky_trading_start_minute", 0, 59},
	} {
		value := settings.Get(f.name)
		if value == nil {
			return missingField(f.name)
		}
		if !pyjson.IsInt(value) {
			return fmt.Errorf("Field '%s' must be a int", f.name)
		}
		if err := f.between(value); err != nil {
			return err
		}
		hour[f.name], _ = pyjson.Real(value)
	}
	start, end, risky := hour["trading_start_hour"], hour["trading_end_hour"], hour["risky_trading_start_hour"]
	if start >= end {
		return errors.New("trading_start_hour must be less than trading_end_hour")
	}
	if risky < start || risky >= end {
		return errors.New("risky_trading_start_hour must be between trading_start_hour and trading_end_hour")
	}
	// The timezone of these hours, and of close_position_time: the trading one unless given.
	if zone := settings.Get("timezone"); zone != nil && zone != "" {
		name, is := zone.(string)
		if is {
			_, err := pytime.Zone(name)
			is = err == nil
		}
		if !is {
			return errors.New("timezone must be a timezone name such as America/New_York")
		}
	}
	return nil
}

func (c *Config) checkTimezone() error {
	zone, err := c.lookup("trade.config.general.timezone")
	if err != nil {
		return err
	}
	if !pyjson.Truthy(zone) {
		c.warn("Timezone not specified in config, using default 'Europe/Paris'")
		trade := c.Section("trade.config")
		if !trade.Has("general") {
			trade.Set("general", &pyjson.Object{})
		}
		general, is := trade.Get("general").(*pyjson.Object)
		if !is {
			return noAttribute(trade.Get("general"), "get")
		}
		if !general.Has("timezone") {
			general.Set("timezone", "Europe/Paris")
		}
		return nil
	}
	name, is := zone.(string)
	if !is {
		return noAttribute(zone, "upper")
	}
	if _, err := pytime.Zone(name); err != nil {
		return fmt.Errorf("Invalid timezone '%s' in trade.config.general.timezone", name)
	}
	return nil
}

func (c *Config) checkTradeFields() error {
	for _, section := range []struct {
		name   string
		fields []string
	}{
		{"turbo_preference", []string{"exchange_id", "price_range.min", "price_range.max"}},
		{"buying_power", []string{"max_account_funds_to_use_percentage", "safety_margins.bid_calculation"}},
		{"position_management", []string{"performance_thresholds.stoploss_percent", "performance_thresholds.max_profit_percent"}},
		{"general", []string{"api_limits.top_instruments", "api_limits.top_closed_positions", "retry_config.max_retries"}},
	} {
		var missing []string
		for _, name := range section.fields {
			value, err := c.lookup("trade.config." + section.name + "." + name)
			if err != nil {
				return err
			}
			if value == nil {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("Missing required %s configuration fields: %s", section.name, strings.Join(missing, ", "))
		}
	}
	return nil
}

// bounded is a number of trade.config: kind is how Python names what it expects, unused a field nothing reads any
// more, checked only when it is still there.
type bounded struct {
	path      string
	kind      string
	low, high float64
	unused    bool
}

var none, most = math.Inf(-1), math.Inf(1)

func (c *Config) checkNumbers() error {
	for _, f := range []bounded{
		{"turbo_preference.price_range.min", "float", 0, most, false},
		{"turbo_preference.price_range.max", "float", 0, most, false},
		{"position_management.performance_thresholds.stoploss_percent", "float", none, most, false},
		{"position_management.performance_thresholds.max_profit_percent", "float", none, most, false},
		{"general.api_limits.top_instruments", "int", 1, most, false},
		{"general.api_limits.top_positions", "int", 1, most, true},
		{"general.api_limits.top_closed_positions", "int", 1, most, false},
		{"general.retry_config.max_retries", "int", 0, most, false},
		{"general.retry_config.retry_sleep_seconds", "int", 0, most, true},
		{"general.position_check.check_interval_seconds", "int", 1, most, true},
		{"general.position_check.timeout_seconds", "int", 1, most, true},
		{"buying_power.safety_margins.bid_calculation", "int", 0, most, false},
		{"general.websocket.refresh_rate_ms", "int", 100, most, true},
		{"buying_power.max_account_funds_to_use_percentage", "int", 1, 100, false},
	} {
		value, err := c.lookup("trade.config." + f.path)
		if err != nil {
			return err
		}
		if value == nil && f.unused {
			continue
		}
		x, is := pyjson.Real(value)
		if !is {
			return fmt.Errorf("Config field 'trade.config.%s' must be numeric (expected %s)", f.path, f.kind)
		}
		if x < f.low {
			return fmt.Errorf("Config field 'trade.config.%s' (%s) must be at least %d", f.path, pytext.Str(value), int(f.low))
		}
		if x > f.high {
			return fmt.Errorf("Config field 'trade.config.%s' (%s) must be no more than %d", f.path, pytext.Str(value), int(f.high))
		}
	}
	return nil
}

func (c *Config) checkThresholds() error {
	low, high := c.Value("trade.config.turbo_preference.price_range.min"), c.Value("trade.config.turbo_preference.price_range.max")
	if notUnder(low, high) {
		return fmt.Errorf("Minimum price (%s) must be less than maximum price (%s) in trade.config.turbo_preference.price_range",
			pytext.Str(low), pytext.Str(high))
	}
	const thresholds = "trade.config.position_management.performance_thresholds"
	stop, profit := c.Value(thresholds+".stoploss_percent"), c.Value(thresholds+".max_profit_percent")
	if notUnder(stop, profit) {
		return fmt.Errorf("Stoploss percentage (%s) must be less than max profit percentage (%s) in %s",
			pytext.Str(stop), pytext.Str(profit), thresholds)
	}
	// A position starts a little under zero, by the spread: one sold from zero down, or from a loss up, is sold as soon as it has
	// a price. It is what a sign forgotten makes of a level.
	if notUnder(stop, int64(0)) {
		return fmt.Errorf("Stoploss percentage (%s) must be below 0 in %s: a loss of 15 %% is written -15", pytext.Str(stop), thresholds)
	}
	if notUnder(int64(0), profit) {
		return fmt.Errorf("Max profit percentage (%s) must be above 0 in %s", pytext.Str(profit), thresholds)
	}
	return nil
}

// notUnder says whether a, a number, is b or more.
func notUnder(a, b any) bool {
	x, _ := pyjson.Real(a)
	y, _ := pyjson.Real(b)
	return x >= y
}

// checkProtectiveStop looks at the optional stop kept at Saxo: wider than the monitor's stop-loss, so that it only acts
// when the monitor did not.
func (c *Config) checkProtectiveStop() error {
	const at = "trade.config.position_management.protective_stop"
	value := c.Value(at)
	if !pyjson.Truthy(value) {
		return nil
	}
	stop, is := value.(*pyjson.Object)
	if !is {
		return noAttribute(value, "get")
	}
	enabled := false
	if stop.Has("enabled") {
		if enabled, is = stop.Get("enabled").(bool); !is {
			return fmt.Errorf("Config field '%s.enabled' must be a boolean", at)
		}
	}
	if kind := stop.Get("order_type"); kind != nil {
		if _, is := kind.(string); !is {
			return fmt.Errorf("Config field '%s.order_type' must be a string", at)
		}
	}
	if !enabled {
		return nil
	}
	percent, is := pyjson.Number(stop.Get("percent"))
	if !is {
		return fmt.Errorf("Config field '%s.percent' must be numeric", at)
	}
	loss := c.Value("trade.config.position_management.performance_thresholds.stoploss_percent")
	if limit, _ := pyjson.Real(loss); !(percent > -100 && percent < limit) {
		return fmt.Errorf("Protective stop percentage (%s) must be between -100 and the stoploss percentage "+
			"(%s) in trade.config.position_management", pytext.Str(stop.Get("percent")), pytext.Str(loss))
	}
	return nil
}

// isSwitch refuses a value that is there and is neither true nor false.
func isSwitch(path string, value any) error {
	if value != nil {
		if _, is := value.(bool); !is {
			return fmt.Errorf("Config field '%s' must be a boolean", path)
		}
	}
	return nil
}

func (c *Config) checkSwitches() error {
	const session = "trade.config.saxo_session"
	if value := c.Value(session); value != nil {
		section, is := value.(*pyjson.Object)
		if !is {
			return fmt.Errorf("Config field '%s' must be an object", session)
		}
		if section.Has("full_trading_level") {
			if _, is := section.Get("full_trading_level").(bool); !is {
				return fmt.Errorf("Config field '%s.full_trading_level' must be a boolean", session)
			}
		}
	}
	for _, name := range []string{"wait_for_fresh_quote", "index_between_quotes", "close_on_refused_entry"} {
		path := "trade.config.position_management." + name
		if err := isSwitch(path, c.Value(path)); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) checkOrders() error {
	if spread := c.Value("trade.config.turbo_preference.max_spread_percent"); spread != nil {
		if x, is := pyjson.Number(spread); !is || !(x >= 0 && x <= 100) {
			return errors.New("Config field 'trade.config.turbo_preference.max_spread_percent' must be between 0 and 100 (0: no limit)")
		}
	}
	const margins = "trade.config.buying_power.safety_margins"
	if err := rules.CheckFundsRetry(c.Section(margins)); err != nil {
		return fmt.Errorf("Config field '%s': %w", margins, err)
	}
	indices, _ := c.Rule("allowed_indices").Get("indice_ids").(*pyjson.Object)
	if err := rules.CheckSources(c.Value(rules.SignalSourcesPath), indices); err != nil {
		return fmt.Errorf("Config field '%s': %w", rules.SignalSourcesPath, err)
	}
	return nil
}

func (c *Config) checkReporting() error {
	const commands = "reporting.telegram_commands"
	value, err := c.lookup(commands)
	if err != nil {
		return err
	}
	if err := isSwitch(commands, value); err != nil {
		return err
	}
	return disk.CheckThresholds(c.Section("reporting"))
}

func (c *Config) checkWatchlist() error {
	const at = "trade.config.watchlist_manager"
	value := c.Value(at)
	if !pyjson.Truthy(value) {
		return nil
	}
	section, is := value.(*pyjson.Object)
	if !is {
		return noAttribute(value, "get")
	}
	for _, f := range []struct {
		bounded
		is func(any) bool
	}{
		{bounded{"api_port", "int", 1, 65535, false}, pyjson.IsInt},
		{bounded{"refresh_interval_seconds", "int", 1, most, false}, pyjson.IsInt},
		{bounded{"stale_after_seconds", "int", 1, most, false}, pyjson.IsInt},
		{bounded{"request_timeout_seconds", "int, float", 0, most, false}, func(value any) bool { _, is := pyjson.Real(value); return is }},
	} {
		given := section.Get(f.path)
		if given == nil {
			continue
		}
		if !f.is(given) {
			return fmt.Errorf("Config field '%s.%s' must be a %s", at, f.path, f.kind)
		}
		x, _ := pyjson.Real(given)
		if x < f.low {
			return fmt.Errorf("Config field '%s.%s' (%s) must be at least %d", at, f.path, pytext.Str(given), int(f.low))
		}
		if x > f.high {
			return fmt.Errorf("Config field '%s.%s' (%s) must be no more than %d", at, f.path, pytext.Str(given), int(f.high))
		}
	}
	if given := section.Get("directions"); given != nil {
		if err := checkDirections(at, given); err != nil {
			return err
		}
	}
	for _, name := range []string{"api_host", "service_url"} {
		if given := section.Get(name); given != nil {
			if _, is := given.(string); !is {
				return fmt.Errorf("Config field '%s.%s' must be a string", at, name)
			}
		}
	}
	for _, name := range []string{"startup_refresh", "enabled", "accept_stale"} {
		if err := isSwitch(at+"."+name, section.Get(name)); err != nil {
			return err
		}
	}
	return nil
}

func checkDirections(at string, given any) error {
	directions, is := given.([]any)
	if !is || len(directions) == 0 {
		return fmt.Errorf("Config field '%s.directions' must be a non-empty list", at)
	}
	var invalid []string
	for _, direction := range directions {
		if direction == "long" || direction == "short" {
			continue
		}
		text, is := direction.(string)
		if !is {
			return &Crash{"TypeError", fmt.Sprintf("sequence item %d: expected str instance, %s found", len(invalid), pyjson.TypeName(direction))}
		}
		invalid = append(invalid, text)
	}
	if len(invalid) > 0 {
		return fmt.Errorf("Config field '%s.directions' contains invalid entries: %s", at, strings.Join(invalid, ", "))
	}
	return nil
}

func (c *Config) checkTelegram() error {
	value := c.Value("telegram")
	if _, is := value.(*pyjson.Object); value != nil && !is {
		return errors.New("Config field 'telegram' must be an object")
	}
	return nil
}
