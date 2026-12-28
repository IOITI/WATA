package trader

import (
	"fmt"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// settings are what the operator decided of the entries, as WATA's rules take it.
type settings struct {
	entry    rules.Entry
	size     rules.Size
	dayLimit rules.DayLimit
	retry    rules.FundsRetry
	indices  *pyjson.Object // Saxo's number of each index the trader takes
	exchange string         // where the turbos are bought
	// Whether an entry that is refused still sells the positions held the other way.
	sellsWhenRefused bool
}

func settingsOf(c *config.Config) (*settings, error) {
	rule := func(name string) (*pyjson.Object, error) {
		if found := c.Rule(name); found != nil {
			return found, nil
		}
		return nil, fmt.Errorf("Rule with type '%s' not found in the configuration.", name) //nolint:staticcheck // the services' sentence
	}
	var found [5]*pyjson.Object
	for i, name := range [...]string{"allowed_indices", "market_closed_dates", "day_trading", "signal_validation", "market_hours"} {
		var err error
		if found[i], err = rule(name); err != nil {
			return nil, err
		}
	}
	indices, days, day, signals, hours := found[0], found[1], found[2], found[3], found[4]
	name := c.Text("trade.config.general.timezone", "Europe/Paris")
	trading, err := pytime.Zone(name)
	if err != nil {
		return nil, err
	}
	open, err := rules.HoursFrom(hours, days, trading)
	if err != nil {
		return nil, err
	}
	risk, sizing, power := c.Rule("risk_management"), c.Section("trade.config.position_sizing"), c.Section("trade.config.buying_power")
	s := &settings{
		entry: rules.Entry{
			MaxAge:   whole(signals, "max_signal_age_seconds"),
			Hours:    open,
			Releases: market.News(),
			Guard:    rules.AccountGuardFrom(risk),
			Limits: rules.Limits{
				NoEntryAbove: kept(day, "dont_enter_trade_if_day_profit_is_more_than", 0), MaxLoss: kept(day, "max_day_loss_percent", 0),
				CooldownMinutes: kept(risk, "cooldown_after_loss_minutes", 0), MaxTrades: kept(risk, "max_trades_per_day", 0),
				Breakers: rules.DayBreakersFrom(risk),
			},
			Confidence: confidenceFrom(sizing.In("confidence_scaling")), Trading: trading,
		},
		size: rules.Size{
			FundsPercent: kept(power, "max_account_funds_to_use_percentage", 100), ReservePercent: kept(power, "reserve_cash_percent", 0),
			SafetyUnits: safetyUnits(power),
			ByHour:      pyjson.Truthy(sizing.In("time_of_day_scaling").Get("enabled")), Periods: periodsFrom(sizing.In("time_of_day_scaling")),
			Confidence: confidenceFrom(sizing.In("confidence_scaling")),
		},
		retry:            rules.FundsRetryFrom(power),
		indices:          indices.In("indice_ids"),
		exchange:         c.Text("trade.config.turbo_preference.exchange_id", ""),
		sellsWhenRefused: rules.CloseOnRefusedEntry(c.Section("trade.config.position_management")),
	}
	s.dayLimit = rules.DayLimitFrom(risk, s.entry.Limits.MaxLoss,
		kept(c.Section("trade.config.position_management.performance_thresholds"), "stoploss_percent", -15))
	for name := range s.indices.All() {
		s.entry.Indices = append(s.entry.Indices, name)
	}
	if news := c.Rule("macro_news"); news != nil {
		window, err := market.NewsRuleFrom(news)
		if err != nil {
			return nil, err
		}
		s.entry.News = &window
	}
	return s, nil
}

// safetyUnits are the turbos left out of an order: one, unless buying_power.safety_margins says otherwise.
func safetyUnits(power *pyjson.Object) pynum.Number {
	return kept(power.In("safety_margins"), "bid_calculation", 1)
}

func confidenceFrom(scaling *pyjson.Object) rules.Confidence {
	c := rules.Confidence{
		On: pyjson.Truthy(scaling.Get("enabled")), Least: kept(scaling, "min_confidence_threshold", 0).Float(),
		Default: kept(scaling, "default_confidence", 1).Float(),
	}
	for _, one := range scaling.Objects("scaling_rules") {
		c.Bands = append(c.Bands, rules.Band{
			From: kept(one, "min_confidence", 0), Below: kept(one, "max_confidence", 0), Percent: kept(one, "scale_percent", 100),
		})
	}
	return c
}

func periodsFrom(scaling *pyjson.Object) []rules.Period {
	var periods []rules.Period
	for _, one := range scaling.Objects("periods") {
		minute := func(end string) pynum.Number {
			return pynum.Real(float64(kept(one, end+"_hour", 0).Float()*60) + kept(one, end+"_minute", 0).Float())
		}
		periods = append(periods, rules.Period{Start: minute("start"), End: minute("end"), Percent: kept(one, "scale_percent", 100)})
	}
	return periods
}

// kept is a number of a section, whole or not as it is written, or otherwise when there is none.
func kept(of *pyjson.Object, key string, otherwise int64) pynum.Number {
	if n, is := pyjson.Kept(of.Get(key)); is {
		return n
	}
	return pynum.Whole(otherwise)
}

func whole(of *pyjson.Object, key string) int { return int(kept(of, key, 0).Float()) }
