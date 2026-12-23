package catalog

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// Warning is a parameter that works against another, with what it means.
type Warning struct{ Path, Message string }

// Object is how it is given.
func (w Warning) Object() *pyjson.Object { return pyjson.Obj("path", w.Path, "message", w.Message) }

// Warnings are what a configuration that the checks accept may still get wrong, said before it is saved: they refuse
// nothing. They are given the indices a signal rule is live on now.
func Warnings(config *pyjson.Object, live []string) []Warning {
	values := Flatten(config)
	var found []Warning
	warn := func(path, message string, given ...any) {
		found = append(found, Warning{path, fmt.Sprintf(message, given...)})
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
		thresholds = "trade.config.position_management.performance_thresholds"
		trailing   = thresholds + ".trailing_stop"
		takeProfit = thresholds + ".max_profit_percent"
	)
	arms, armed := pyjson.Number(or(trailing+".activation_percent", int64(5)))
	profit, taken := pyjson.Number(values.Get(takeProfit))
	if values.Get(trailing+".enabled") == true && armed && taken && arms >= profit {
		warn(trailing+".activation_percent", "The trailing stop arms at %s %%, at or above the take-profit (%s %%): a position is "+
			"sold before it ever arms.", pytext.Str(or(trailing+".activation_percent", int64(5))), pytext.Str(values.Get(takeProfit)))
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
	list, _ := objectAt(config, "trade").Get("rules").([]any)
	return objectAt(objectAt(ruleOf(list, "allowed_indices"), "rule_config"), "indice_ids")
}
