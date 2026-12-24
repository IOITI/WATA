package tools

// Claude's own shadow rules: the only signal rules the MCP endpoint writes, and only once the operator has switched them
// on (admin.mcp.shadow_rules).
//
// A shadow rule's signals are journaled by the TA engine, never sent, and each finished day of them is traded on paper:
// Claude sees whether a strategy does live what its backtest said it would. Going live is the operator's alone, on the
// Signal rules page. Nothing here sets a rule live, and once the operator has taken one live it is no longer Claude's to
// change.
//
// Before a rule runs (made in shadow, switched to shadow, or its script, bars, inputs or history changed), it is run as
// the engine would run it on the last finished day of its epic, a study's signals. It is saved only if it ran without
// failing, each engine day in at most admin.mcp.shadow_day_ms and on at most 20,000 bars, on an epic the Capital.com feed
// records now. What comes back of that run is its bars and its time, never a signal or a price: it may be a day of the
// lock box.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	rulePrefix = "Claude · "
	// The bars of a day of the engine a shadow rule may run on (its time is admin.mcp.shadow_day_ms).
	mostDayBars = 20_000
	// A rule's history_days given as this: back to the engine's.
	engineHistory = -1
	// The feed records an epic now when its last bar is this recent (a weekend, a holiday).
	recordedWithinDays = 4
	switchedOff        = "Claude's shadow rules are switched off: the operator turns them on (admin.mcp.shadow_rules in config.json) " +
		"after watching the TA engine. Until then, study a rule with pine_signals and backtest it"
	goingLive = "Claude's rules are in shadow or off: going live is the operator's, on the Signal rules page"
)

// The fields of a rule, as the store takes them.
var storedFields = []string{"name", "asset", "side", "bars", "script", "inputs", "alerts", "alert_calls", "confidence_plot", "indice"}

func (r *Research) checkSwitch() error {
	if !r.Limits.ShadowAllowed {
		return refuse.NotPossiblef(switchedOff)
	}
	return nil
}

// ownRule is the rule, if it is one of Claude's that is not live.
func ownRule(rule pine.Rule) error {
	if rule.MadeBy != claude {
		return refuse.NotPossiblef("%s is the operator's rule: Claude changes only its own", pytext.Repr(rule.Name))
	}
	if rule.Mode == pine.Live {
		return refuse.NotPossiblef("%s is live: the operator took it live, it is no longer Claude's to change", pytext.Repr(rule.Name))
	}
	return nil
}

// ruleRoom says whether a new rule of Claude's fits: at most admin.mcp.max_shadow_rules of its rules that are not live.
func (r *Research) ruleRoom(rules []pine.Rule) error {
	kept := 0
	for _, rule := range rules {
		if rule.MadeBy == claude && rule.Mode != pine.Live {
			kept++
		}
	}
	if kept >= r.Limits.ShadowRules {
		return refuse.NotPossiblef("Claude keeps %d rules at most (admin.mcp.max_shadow_rules): rule_shadow_remove one first",
			r.Limits.ShadowRules)
	}
	return nil
}

// named is a rule's name, "Claude · " first: the operator tells Claude's rules apart at a glance.
func named(name string) (string, error) {
	name = strings.Join(strings.FieldsFunc(name, unicode.IsSpace), " ")
	if short := pytext.Strip(rulePrefix); strings.HasPrefix(name, short) {
		name = pytext.Strip(name[len(short):])
	}
	if name == "" {
		return "", refuse.NotPossiblef("A rule needs a name")
	}
	return rulePrefix + name, nil
}

func epicOf(asset string) (string, error) {
	provider, key, _ := strings.Cut(asset, "/")
	if provider != "capital" || key == "" {
		return "", refuse.NotPossiblef("A rule runs on the bars the Capital.com feed records: asset is capital/<EPIC>, as data_assets names it")
	}
	return key, nil
}

func barsOf(text string) *pyjson.Object {
	text = pytext.Strip(text)
	if text != "" && (text[0] == 'R' || text[0] == 'r') {
		ticks, err := strconv.ParseUint(text[1:], 10, 62)
		if err != nil {
			ticks = 0
		}
		return pyjson.Obj("type", "range", "ticks", int64(ticks))
	}
	return pyjson.Obj("type", "time", "timeframe", text)
}

// ruleGiven is what rule_shadow_save was given of a rule: only what is set counts.
func ruleGiven(a *pyjson.Object) *pyjson.Object {
	given := &pyjson.Object{}
	for _, key := range []string{"name", "script_id", "version", "asset", "indice", "alerts", "bars", "side", "inputs", "alert_calls"} {
		if value := a.Get(key); pyjson.Truthy(value) {
			given.Set(key, value)
		}
	}
	// 0 is a history too: no day before.
	if days := a.Get("history_days"); days != nil {
		given.Set("history_days", days)
	}
	return given
}

// shadowFields is the rule as the store takes it: what is given, and the rest as the rule has it (nil for a new one).
func (r *Research) shadowFields(given, base *pyjson.Object) (*pyjson.Object, error) {
	if base == nil {
		missing := []string{}
		for _, key := range []string{"name", "script_id", "asset", "indice", "alerts"} {
			if !pyjson.Truthy(given.Get(key)) {
				missing = append(missing, key)
			}
		}
		if len(missing) > 0 {
			return nil, refuse.NotPossiblef("A new rule needs %s", strings.Join(missing, ", "))
		}
	}
	pinned := base.In("script")
	var scriptID string
	var version any
	inputs, alerts := &pyjson.Object{}, &pyjson.Object{}
	if other := given.Text("script_id"); other != "" && other != pinned.Text("id") {
		// Another script: its inputs and alerts are its own, none of the former script's.
		scriptID, version = other, given.Get("version")
		if !pyjson.Truthy(version) {
			script, err := r.Scripts.Script(scriptID)
			if err != nil {
				return nil, err
			}
			version = script.Version
		}
	} else {
		scriptID, version = pinned.Text("id"), given.Get("version")
		if !pyjson.Truthy(version) {
			version = pinned.Get("version")
		}
		for _, entry := range objectsOf(base.Get("inputs")) {
			inputs.Set(pytext.Str(entry.Get("id")), entry)
		}
		for _, entry := range objectsOf(base.Get("alerts")) {
			alerts.Set(pytext.Str(entry.Get("title")), entry.Get("action"))
		}
	}
	for id, value := range objectOf(given.Get("inputs")).All() {
		inputs.Set(id, objectOf(inputs.Get(id)).Clone().Set("id", id).Set("value", value))
	}
	for title, action := range objectOf(given.Get("alerts")).All() {
		alerts.Set(title, action)
	}
	indice := given.Get("indice")
	if !pyjson.Truthy(indice) {
		indice = base.Get("indice")
	} else if allowed := r.allowedIndices(); len(allowed) > 0 {
		if said, is := indice.(string); !is || !slices.Contains(allowed, said) {
			return nil, refuse.NotPossiblef("The indice is one WATA trades: %s", strings.Join(allowed, ", "))
		}
	}
	// orBase is what the rule has of a field, and what a new one takes without it.
	orBase := func(key string, without any) any {
		if base.Has(key) {
			return base.Get(key)
		}
		return without
	}
	name := orBase("name", nil)
	if said := given.Get("name"); pyjson.Truthy(said) {
		text, err := named(pytext.Str(said))
		if err != nil {
			return nil, err
		}
		name = text
	}
	asset := orBase("asset", nil)
	if said := given.Get("asset"); pyjson.Truthy(said) {
		epic, err := epicOf(pytext.Str(said))
		if err != nil {
			return nil, err
		}
		asset = pyjson.Obj("provider", "capital", "key", epic)
	}
	side := given.Get("side")
	if !pyjson.Truthy(side) {
		side = orBase("side", "bid")
	}
	chart := orBase("bars", pyjson.Obj("type", "time", "timeframe", "1"))
	if said := given.Get("bars"); pyjson.Truthy(said) {
		chart = barsOf(pytext.Str(said))
	}
	calls := given.Get("alert_calls")
	if !pyjson.Truthy(calls) {
		calls = orBase("alert_calls", "ignore")
	}
	listed := []any{}
	for _, one := range inputs.All() {
		listed = append(listed, one)
	}
	mapped := []any{}
	for title, action := range alerts.All() {
		mapped = append(mapped, pyjson.Obj("title", title, "action", action))
	}
	fields := pyjson.Obj("name", name, "asset", asset, "side", side, "bars", chart,
		"script", pyjson.Obj("id", scriptID, "version", version), "inputs", listed, "alerts", mapped, "alert_calls", calls,
		"confidence_plot", base.Get("confidence_plot"), "indice", indice)
	// Its own history when it says, or had one; -1 gives it the engine's again.
	history := orBase("history_days", nil)
	if given.Has("history_days") {
		history = given.Get("history_days")
	}
	if n, is := pyjson.Number(history); history != nil && (!is || n != engineHistory) {
		fields.Set("history_days", history)
	}
	// The store's own checks, before a study is spent on a rule it would refuse.
	checkedAsset, err := pine.CheckAsset(fields.Get("asset"))
	if err != nil {
		return nil, err
	}
	checkedBars, err := pine.CheckBars(fields.Get("bars"))
	if err != nil {
		return nil, err
	}
	checkedInputs, err := pine.CheckInputs(fields.Get("inputs"))
	if err != nil {
		return nil, err
	}
	checkedAlerts, err := pine.CheckAlerts(fields.Get("alerts"))
	if err != nil {
		return nil, err
	}
	keptInputs, keptAlerts := []any{}, []any{}
	for _, one := range checkedInputs {
		keptInputs = append(keptInputs, one.Object())
	}
	for _, one := range checkedAlerts {
		keptAlerts = append(keptAlerts, one.Object())
	}
	fields.Set("asset", checkedAsset.Object()).Set("bars", checkedBars.Object()).Set("inputs", keptInputs).Set("alerts", keptAlerts)
	if fields.Has("history_days") {
		days, err := pine.CheckHistoryDays(fields.Get("history_days"))
		if err != nil {
			return nil, err
		}
		fields.Set("history_days", pyjson.OrNull(days))
	}
	number, _ := pyjson.Whole(version)
	if _, _, err := r.Rules.Pin(scriptID, int(number)); err != nil {
		return nil, err
	}
	return fields, nil
}

// whatRuns is what of a rule changes what it raises.
func whatRuns(rule *pyjson.Object) *pyjson.Object {
	inputs := objectsOf(rule.Get("inputs"))
	said := make([]string, len(inputs))
	for i, entry := range inputs {
		said[i] = pytext.Repr(pytext.Str(entry.Get("id"))) + " " + pytext.ReprOf(entry.Get("value"))
	}
	slices.Sort(said)
	script := rule.In("script")
	values := make([]any, len(said))
	for i, one := range said {
		values[i] = one
	}
	return pyjson.Obj("asset", rule.Get("asset"), "side", rule.Get("side"), "bars", rule.Get("bars"),
		"script", []any{script.Get("id"), script.Get("version")}, "inputs", values, "history_days", rule.Get("history_days"))
}

func previousWeekday(day pytime.Date) pytime.Date {
	for day = day.Add(-1); day.Weekend(); {
		day = day.Add(-1)
	}
	return day
}

// measure runs the rule on the last finished day of its epic: what it cost, and why it may not run, if so.
func (r *Research) measure(ctx context.Context, fields *pyjson.Object) (measured *pyjson.Object, why string, err error) {
	if r.Studies == nil || r.Assets == nil {
		return nil, "", refuse.NotPossiblef("Pine studies, or the database, are not available here: a rule cannot be run first")
	}
	epic := fields.In("asset").Text("key")
	feed, err := r.Assets.CapitalAssets(ctx)
	if err != nil {
		return nil, "", err
	}
	var recorded float64
	known := false
	for _, instrument := range feed {
		if instrument.Get("epic") == epic {
			recorded, known = pyjson.Number(instrument.Get("last_t"))
		}
	}
	if !known {
		return nil, "", refuse.NotPossiblef("The Capital.com feed has not recorded %s: a rule runs on an epic it records (data_assets)", epic)
	}
	today := pytime.DateOf(r.Now().In(r.Zone))
	last := pytime.DateOf(time.Unix(int64(recorded), 0).In(r.Zone))
	if last.Before(today.Add(-recordedWithinDays)) {
		return nil, "", refuse.NotPossiblef("The Capital.com feed last recorded %s on %s: a rule runs on an epic it records now",
			epic, last.String())
	}
	of := last
	if !last.Before(today) {
		of = previousWeekday(today)
	}
	asked := pyjson.Obj("script", fields.In("script").Clone(), "asset", "capital/"+epic, "bars", barsLabel(fields.In("bars")),
		"side", fields.Get("side"), "inputs", keyed(fields, "inputs", "id", "value"), "alerts", keyed(fields, "alerts", "title", "action"),
		"alert_calls", fields.Get("alert_calls"), "indice", fields.Get("indice"),
		"from", of.String(), "to", of.String(), "timezone", r.Zone.String())
	// As the engine will run it: on its own days of history.
	if days := fields.Get("history_days"); days != nil {
		asked.Set("history_days", days)
	}
	found, err := r.Studies.Study(ctx, "signals", asked)
	if err != nil {
		return nil, "", err
	}
	most := func(key string) any {
		var best any = int64(0)
		for i, entry := range objectsOf(found.Get("days")) {
			value := entry.Get(key)
			if !pyjson.Truthy(value) {
				value = int64(0)
			}
			held, _ := pyjson.Number(best)
			if n, is := pyjson.Number(value); i == 0 || (is && n > held) {
				best = value
			}
		}
		return best
	}
	mostBars, mostTime := most("bars"), most("milliseconds")
	warnings := found.Get("warnings")
	if !pyjson.Truthy(warnings) {
		warnings = []any{}
	}
	ran := pyjson.Truthy(found.Get("ok"))
	measured = pyjson.Obj("day", of.String(), "ran", ran, "most_bars", mostBars, "most_milliseconds", mostTime, "warnings", warnings)
	if !ran {
		failure := objectOf(found.Get("error"))
		measured.Set("error", failure)
		message := failure.Get("message")
		if !pyjson.Truthy(message) {
			message = "the runner failed"
		}
		return measured, "It does not run as the engine would run it: " + pytext.Str(message), nil
	}
	bars, _ := pyjson.Number(mostBars)
	spent, _ := pyjson.Number(mostTime)
	switch {
	case bars == 0:
		why = epic + " has no bar on " + of.String() + " to run it on: try again after a trading day"
	case spent > float64(r.Limits.ShadowDay):
		why = "A day of the engine takes it " + pytext.Str(mostTime) + " ms, over " + strconv.Itoa(r.Limits.ShadowDay) +
			" (admin.mcp.shadow_day_ms): the engine runs it again at each new bar. A lighter script, longer bars, or fewer " +
			"days of history"
	case bars > mostDayBars:
		why = "A day of the engine is " + pytext.Str(mostBars) + " of its bars, over " + strconv.Itoa(mostDayBars) + ": longer bars"
	}
	return measured, why, nil
}

func (r *Research) ruleShadowSave(ctx context.Context, a *pyjson.Object) (any, error) {
	if err := r.checkSwitch(); err != nil {
		return nil, err
	}
	id, mode := a.Text("rule_id"), pine.Mode(a.Text("mode"))
	if mode != pine.Shadow && mode != pine.Off {
		return nil, refuse.NotPossiblef(goingLive)
	}
	given := ruleGiven(a)
	var before *pine.Rule
	if id != "" {
		rule, err := r.Rules.Rule(id)
		if err != nil {
			return nil, err
		}
		if err := ownRule(rule); err != nil {
			return nil, err
		}
		before = &rule
	}
	var fields *pyjson.Object
	if before != nil && given.Len() == 0 {
		// A change of mode alone: the rule as it is, nothing checked again.
		fields = picked(before.Kept, storedFields)
		if before.Kept.Has("history_days") {
			fields.Set("history_days", before.Kept.Get("history_days"))
		}
	} else {
		var base *pyjson.Object
		if before != nil {
			base = before.Kept
		}
		var err error
		if fields, err = r.shadowFields(given, base); err != nil {
			return nil, err
		}
	}
	if before == nil {
		// Before a study is spent on it; again with the write, under the lock.
		loaded, err := r.Rules.Load()
		if err != nil {
			return nil, err
		}
		if err := r.ruleRoom(loaded.Rules); err != nil {
			return nil, err
		}
	}
	var measured any
	if mode == pine.Shadow && (before == nil || before.Mode == pine.Off || !pyjson.Equal(whatRuns(before.Kept), whatRuns(fields))) {
		found, why, err := r.measure(ctx, fields)
		if err != nil {
			return nil, err
		}
		if why != "" {
			return compacted(pyjson.Obj("saved", false, "why", why, "measured", found)), nil
		}
		measured = found
	}
	var rule pine.Rule
	err := r.Rules.Recorded(func(w rulehistory.Writer) error {
		loaded, err := w.Load()
		if err != nil {
			return err
		}
		if before == nil {
			if err := r.ruleRoom(loaded.Rules); err != nil {
				return err
			}
			made, err := w.Create(fields, loaded.Revision, mode, claude)
			rule = made.Rule
			return err
		}
		current, err := loaded.Find(id)
		if err != nil {
			return err
		}
		if err := ownRule(current); err != nil {
			return err
		}
		if !pyjson.Equal(current.Kept, before.Kept) {
			return refuse.NotPossiblef("%s changed meanwhile: read it again (rule_list), then make the change", pytext.Repr(current.Name))
		}
		saved := pine.Saved{Rule: current, Revision: loaded.Revision}
		if given.Len() > 0 {
			if saved, err = w.Update(id, fields, loaded.Revision, false); err != nil {
				return err
			}
		}
		// The only change of mode Claude makes: between shadow and off.
		if mode != current.Mode {
			if saved, err = w.SetMode(id, mode, saved.Revision); err != nil {
				return err
			}
		}
		rule = saved.Rule
		return nil
	})
	if err != nil {
		return nil, err
	}
	state, err := r.Signals.State(ctx)
	if err != nil {
		return nil, err
	}
	var engine any
	if state != nil && state.Len() > 0 {
		engine = picked(state, []string{"state", "detail"})
	}
	return compacted(pyjson.Obj("saved", true, "id", rule.ID, "name", rule.Name, "mode", string(rule.Mode),
		"script", picked(rule.Kept.In("script"), []string{"id", "version"}), "measured", measured, "engine", engine,
		"note", "The TA engine runs it from its next tick: data_signals (source engine) lists its signals, and "+
			"rule_list its days traded on paper once each day is finished")), nil
}

func (r *Research) ruleShadowRemove(_ context.Context, a *pyjson.Object) (any, error) {
	if err := r.checkSwitch(); err != nil {
		return nil, err
	}
	id := a.Text("rule_id")
	var removed pine.Rule
	err := r.Rules.Recorded(func(w rulehistory.Writer) error {
		loaded, err := w.Load()
		if err != nil {
			return err
		}
		if removed, err = loaded.Find(id); err != nil {
			return err
		}
		if err := ownRule(removed); err != nil {
			return err
		}
		_, err = w.Delete(id, loaded.Revision)
		return err
	})
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("removed", removed.ID, "name", removed.Name), nil
}

func (r *Research) ruleSetReference(_ context.Context, a *pyjson.Object) (any, error) {
	if err := r.checkSwitch(); err != nil {
		return nil, err
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	run := a.Text("run_id")
	request, err := runs.RequestOf(run)
	if err != nil {
		return nil, unknownRun(err, run)
	}
	id := request.In("source").In("from_rule").Text("id")
	if id == "" {
		return nil, refuse.NotPossiblef("This run was not made from a signal rule: backtest_start one with source.from_rule, one of Claude's rules")
	}
	rule, err := r.Rules.Rule(id)
	if err != nil {
		return nil, err
	}
	if err := ownRule(rule); err != nil {
		return nil, err
	}
	paper, err := runs.SetReference(run)
	if err != nil {
		return nil, unknownRun(err, run)
	}
	return compacted(pyjson.Obj("rule", id, "reference", run, "paper", orNothing(paper.In("rules").In(id)))), nil
}
