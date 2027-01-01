package catalog

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// Warning is a parameter that works against another, with what it means.
type Warning struct {
	Path, Message string
	// Of are the parameters that it rests on, when they may be set so on purpose: it is then said to who changes one of them, and
	// not at each save. None: always said.
	Of []string
}

// SaidFor tells whether a save that makes these changes says it.
func (w Warning) SaidFor(changes []Change) bool {
	return w.Of == nil || slices.ContainsFunc(changes, func(one Change) bool { return slices.Contains(w.Of, one.Path) })
}

// Object is how it is given.
func (w Warning) Object() *pyjson.Object { return pyjson.Obj("path", w.Path, "message", w.Message) }

// Warnings are what a configuration that the checks accept may still get wrong, said before it is saved: they refuse
// nothing. They are given the indices a signal rule is live on now.
func Warnings(config *pyjson.Object, live []string) []Warning {
	values := Flatten(config)
	var found []Warning
	warn := func(path, message string, given ...any) {
		found = append(found, Warning{Path: path, Message: fmt.Sprintf(message, given...)})
	}
	or := func(path string, usual any) any {
		if values.Has(path) {
			return values.Get(path)
		}
		return usual
	}

	sources := rules.SourcesFrom(values.Get(rules.SignalSourcesPath))
	for _, index := range sources.Unheard(live) {
		warn(rules.SignalSourcesPath, "A signal rule is live on %s, which would take TradingView's signals: once the TA engine starts "+
			"again it sends that rule's signals no more, and TradingView's alerts trade it.", index)
	}
	for _, index := range sources.Unattended(live) {
		warn(rules.SignalSourcesPath, "%s would take the TA engine's signals and no rule is live on it: once the web server starts again "+
			"TradingView's alerts are ignored and nothing trades it, until a rule goes live.", index)
	}

	const (
		endHour = "trade.rules[market_hours].rule_config.trading_end_hour"
		dayEnds = "trade.rules[day_trading].rule_config.close_position_time"
	)
	end, ends := pyjson.Number(values.Get(endHour))
	closing, closes := minutes(values.Get(dayEnds))
	if ends && closes && float64(closing) >= end*60 {
		warn(dayEnds, "The close of the day (%s) comes at or after the end of trading (%s:00): "+
			"from the end to the close, positions are held while no entry is taken.", pytext.Str(values.Get(dayEnds)), pytext.Str(values.Get(endHour)))
	}

	const (
		dayLoss    = "trade.rules[day_trading].rule_config.max_day_loss_percent"
		sized      = "trade.rules[risk_management].rule_config.size_to_day_loss"
		allowance  = "trade.rules[risk_management].rule_config.stop_overshoot_percent"
		stopLoss   = "trade.config.position_management.performance_thresholds.stoploss_percent"
		noDayLimit = -100
	)
	if loss, is := pyjson.Number(values.Get(dayLoss)); values.Get(sized) == true {
		stop, _ := pyjson.Kept(or(stopLoss, int64(-15)))
		limit := rules.DayLimit{MaxLoss: pynum.Real(loss), StopLoss: stop, Overshoot: rules.DefaultOvershoot}
		if points, given := pyjson.Number(values.Get(allowance)); given {
			limit.Overshoot = points
		}
		switch first := limit.Share(1, 1); {
		case !is || loss <= noDayLimit:
			warn(sized, "Orders would be sized to the day's loss, and no loss caps the day: they stay whole. It needs a loss below which no entry is taken.")
		case first == 0:
			warn(sized, "The day may lose nothing (%s %%): no order would be bought at all.", pytext.Str(values.Get(dayLoss)))
		case first < 1:
			warn(sized, "Even the first order of a day would use %s %% of the account at most: a position is counted to lose %s %% (its stop and "+
				"the allowance past it), more than the day may (%s %%).", pynum.General(pynum.Round(first*100, 1), 6),
				pynum.General(pynum.Round(limit.Risk()*100, 2), 6), pytext.Str(values.Get(dayLoss)))
		}
	}

	const (
		thresholds = "trade.config.position_management.performance_thresholds"
		trailing   = thresholds + ".trailing_stop"
		takeProfit = thresholds + ".max_profit_percent"
		dayTarget  = "trade.rules[day_trading].rule_config.percent_profit_wanted_per_days"
	)
	arms, armed := pyjson.Number(or(trailing+".activation_percent", int64(5)))
	profit, taken := pyjson.Number(values.Get(takeProfit))
	target, aimed := pyjson.Number(values.Get(dayTarget))
	switch on := values.Get(trailing+".enabled") == true && armed; {
	case on && taken && arms >= profit:
		warn(trailing+".activation_percent", "The trailing stop arms at %s %%, at or above the take-profit (%s %%): a position is "+
			"sold before it ever arms.", pytext.Str(or(trailing+".activation_percent", int64(5))), pytext.Str(values.Get(takeProfit)))
	case on && aimed && arms >= target:
		// Meant by who keeps it for the days that began badly.
		warn(trailing+".activation_percent", "The trailing stop arms at %s %%, at or above the day's target (%s %%): on a day that starts at "+
			"zero, the target sells a position first. The trailing stop then acts only on a day already at a loss.",
			pytext.Str(or(trailing+".activation_percent", int64(5))), pytext.Str(values.Get(dayTarget)))
		found[len(found)-1].Of = []string{trailing + ".enabled", trailing + ".activation_percent", dayTarget}
	}

	const idlePath, agePath = "admin.session_idle_minutes", "admin.session_max_age_minutes"
	idle, idles := pyjson.Number(or(idlePath, int64(60)))
	age, ages := pyjson.Number(or(agePath, int64(720)))
	if idles && ages && age < idle {
		warn(agePath, "A session is closed after %s min whatever its use, before it could be idle for %s min.",
			pytext.Str(or(agePath, int64(720))), pytext.Str(or(idlePath, int64(60))))
	}

	if values.Get("trade.config.ta_engine.enabled") == true && values.Get("trade.config.capital_feed.enabled") != true {
		warn("trade.config.ta_engine.enabled", "The TA engine runs the signal rules on the bars the Capital.com feed records, and the feed is off: no "+
			"rule will have a bar.")
	}

	const held = "trade.config.position_management."
	if values.Get(held+"index_between_quotes") == true && turbo.FollowedEpic(feedOf(config), indicesOf(config)) == "" {
		warn(held+"index_between_quotes", "No index to judge the positions on between Saxo's quotes: it needs the Capital.com feed on, recording "+
			"the index of the one indice the trader takes. Until then, the exits wait for Saxo's quotes.")
	}
	if values.Get(held+"wait_for_fresh_quote") == false {
		warn(held+"wait_for_fresh_quote", "A position just bought will be judged on a quote older than its purchase: on 19 October 2026 that sold "+
			"a position at a stop it had not reached.")
	}
	if values.Get(held+"close_on_refused_entry") == false {
		warn(held+"close_on_refused_entry", "An entry the trader refuses will leave the position held the other way open, against the strategy: the "+
			"exit a bar raised with that entry is not sent on its own.")
	}
	return found
}

// minutes are those of a time of the day written "22:00".
func minutes(clock any) (int, bool) {
	hour, minute, split := strings.Cut(pytext.Str(clock), ":")
	hours, err := strconv.Atoi(pytext.Strip(hour))
	if !split || err != nil {
		return 0, false
	}
	more, err := strconv.Atoi(pytext.Strip(minute))
	return hours*60 + more, err == nil
}

func objectAt(node *pyjson.Object, key string) *pyjson.Object {
	inside, _ := node.Get(key).(*pyjson.Object)
	return inside
}

func feedOf(config *pyjson.Object) *pyjson.Object {
	return objectAt(objectAt(objectAt(config, "trade"), "config"), "capital_feed")
}

// indicesOf are those the trader takes, by the rule that says so.
func indicesOf(config *pyjson.Object) *pyjson.Object {
	list := objectAt(config, "trade").List("rules")
	return objectAt(objectAt(ruleOf(list, "allowed_indices"), "rule_config"), "indice_ids")
}
