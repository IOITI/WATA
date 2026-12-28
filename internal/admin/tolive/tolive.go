// Package tolive sets a backtest's settings beside WATA's: what differs between the settings a run traded with and
// those config.json gives now, and config.json with the ones the operator chose (the run page's "Apply to WATA").
//
// A run keeps every setting it traded with (settings.json's "settings"), the names it changed of the live ones of its
// day ("changed") and their values then. Each setting a backtest reads from config.json has its source there; those
// that are a backtest's alone have none and are only said. A run's raw values are read, never as settings read them,
// which gives a run made before a setting existed that setting's old default: those would read as differences.
//
// Most settings are one key of config.json, placed as the catalog names it. Four are not: the window around US releases
// is the presence of the macro_news rule, its releases are one list, the hours' timezone of the trading one is the
// absence of "timezone", and a rule a setting is kept in that config.json does not have yet is added. The orders sized to the
// day's loss, and their allowance, are in a run's settings only while they were on: none is said to be off.
//
// Nothing is saved here: the console previews and saves through the configuration's editor.
package tolive

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rules"
)

const (
	rulesPath = "trade.rules"
	newsRule  = "macro_news"
	// The rows of a run's settings that are not one of the backtest's fields.
	window, events = "news_window", "news_events"
	eventsLabel    = "Releases the window is kept around"
	timezone       = "market_timezone"
	sized          = "size_to_day_loss"
	allowance      = "stop_overshoot_percent"
	engineNote     = "Moves the engine day of every signal rule: each runs on its new history from the TA engine's next start"
)

// The releases, one boolean each in a run and one list in config.json.
// released is a release the rule may name, with the setting of a run that says it was watched.
type released struct{ setting, event string }

var releases = []released{
	{"news_fomc", "FOMC"}, {"news_cpi", "CPI"}, {"news_nfp", "NFP"}, {"news_pce", "PCE"},
	{"news_ppi", "PPI"}, {"news_retail", "RETAIL"}, {"news_gdp", "GDP"}, {"news_jolts", "JOLTS"},
}

func release(name string) bool {
	return slices.ContainsFunc(releases, func(one released) bool { return one.setting == name })
}

// The window's own settings, placed with it when it is switched on.
var minutes = []string{"news_minutes_before", "news_minutes_after", "news_minutes_after_fomc", "news_flatten_minutes_before"}

var ruleLabels = map[string]string{
	"risk_management": "risk management", "macro_news": "US releases", "day_trading": "day trading",
	"market_hours": "market hours", "signal_validation": "signal validation",
}

// Row is a setting that differs: the live value (Before), the run's (After), whether the run changed it itself (Own:
// otherwise it was WATA's on the day the run was asked, changed since), where it goes, and whether it can be applied.
type Row struct {
	Setting, Label, Unit, Group string
	Before, After               any
	Own                         bool
	Paths                       []string
	WhyNot, Note                string // "" for none
}

// Applies says whether the row can be applied.
func (r *Row) Applies() bool { return r.WhyNot == "" }

// Object is the row as the page reads it.
func (r *Row) Object() *pyjson.Object {
	said := func(text string) any {
		if text == "" {
			return nil
		}
		return text
	}
	return pyjson.Obj("setting", r.Setting, "label", r.Label, "unit", r.Unit, "group", r.Group, "before", r.Before,
		"after", r.After, "own", r.Own, "paths", r.Paths, "apply", r.Applies(), "why_not", said(r.WhyNot), "note", said(r.Note))
}

// Differences are the rows that differ, and what only a backtest has, of what the run changed.
type Differences struct {
	Rows         []Row
	BacktestOnly []*pyjson.Object
}

// Object is the answer's.
func (d Differences) Object() *pyjson.Object {
	rows := make([]*pyjson.Object, len(d.Rows))
	for i := range d.Rows {
		rows[i] = d.Rows[i].Object()
	}
	return pyjson.Obj("differences", rows, "backtest_only", d.BacktestOnly)
}

func objectAt(node *pyjson.Object, key string) *pyjson.Object {
	found, _ := node.Get(key).(*pyjson.Object)
	return found
}

func ruleList(config *pyjson.Object) []any {
	list := objectAt(config, "trade").List("rules")
	return list
}

func ofType(one any, kind string) *pyjson.Object {
	rule, is := one.(*pyjson.Object)
	if named, _ := rule.Get("rule_type").(string); is && named == kind {
		return rule
	}
	return nil
}

func ruleOf(config *pyjson.Object, kind string) *pyjson.Object {
	for _, one := range ruleList(config) {
		if rule := ofType(one, kind); rule != nil {
			return rule
		}
	}
	return nil
}

// ruleType is the rule a catalog path is kept in, or "".
func ruleType(path string) string {
	rest, is := strings.CutPrefix(path, rulesPath+"[")
	if !is {
		return ""
	}
	kind, _, _ := strings.Cut(rest, "]")
	return kind
}

// hasSection says whether the object holding a key of trade.config is in config.json (a rule is added; a section is
// not).
func hasSection(config *pyjson.Object, path string) bool {
	node := config
	keys := strings.Split(path, ".")
	for _, key := range keys[:len(keys)-1] {
		if !node.Has(key) {
			return false
		}
		node = objectAt(node, key)
	}
	return node != nil
}

// kept is a whole number written as one where config.json keeps an integer (a run may hold 5.0).
func kept(path string, value any) any {
	param := catalog.Lookup(path)
	if x, is := value.(float64); is && param != nil && param.Kind == "int" && x == float64(int64(x)) {
		return int64(x)
	}
	return value
}

// checked says why the value cannot go where config.json keeps it ("" when it can), and what applying it also does.
func checked(label, path string, value any, config *pyjson.Object) (whyNot, note string) {
	param := catalog.Lookup(path)
	if param == nil || param.Access != catalog.Editable {
		return "config.json keeps it where the admin does not change it", ""
	}
	if refused := param.OutOfBounds(value); refused != "" {
		return label + " is " + refused, ""
	}
	kind := ruleType(path)
	if kind != "" && ruleOf(config, kind) == nil {
		name, known := ruleLabels[kind]
		if !known {
			name = kind
		}
		return "", "Adds the " + name + " rule to config.json"
	}
	if kind == "" && !hasSection(config, path) {
		section := path
		if at := strings.LastIndex(path, "."); at >= 0 {
			section = path[:at]
		}
		return "config.json has no " + section + " section to keep it in", ""
	}
	return "", ""
}

// watched are the releases a run's settings watch.
func watched(of *pyjson.Object) []string {
	found := []string{}
	for _, one := range releases {
		if pyjson.Truthy(of.Get(one.setting)) {
			found = append(found, one.event)
		}
	}
	return found
}

func windowSaid(run *pyjson.Object) string {
	around := strings.Join(watched(run), ", ")
	if around == "" {
		around = "no release"
	}
	said := "Adds the rule: no entry from " + pytext.Str(run.Get("news_minutes_before")) + " min before a release to " +
		pytext.Str(run.Get("news_minutes_after")) + " min after it (" + pytext.Str(run.Get("news_minutes_after_fomc")) +
		" after an FOMC statement), around " + around
	if flatten := run.Get("news_flatten_minutes_before"); pyjson.Truthy(flatten) {
		said += "; what is held sold from " + pytext.Str(flatten) + " min before"
	}
	return said
}

// sizing is the row of the orders sized to the day's loss, or of their allowance, when it differs. The settings of a run,
// and those a backtest reads of config.json, have the two only while they are on: neither is there otherwise.
func sizing(field settings.Field, run, config, live *pyjson.Object) (Row, bool) {
	path := catalog.PathOf(field.Source)
	row := Row{Setting: field.Name, Label: field.Label, Unit: field.Unit, Group: field.Group, Paths: []string{path}}
	on := run.Get(sized) == true
	if field.Name == sized {
		row.Before, row.After = live.Get(sized) == true, on
		if !on { // what the run did is said, and nothing takes the limit off in passing
			row.WhyNot = "The run's orders were not sized to the day's loss: it is switched off on the Configuration page alone"
			return row, row.Before == true
		}
	} else {
		if !on {
			return row, false
		}
		row.Before, row.After = rules.DayLimitFrom(objectAt(ruleOf(config, "risk_management"), "rule_config"), pynum.Number{}, pynum.Number{}).Overshoot, run.Get(allowance)
	}
	row.WhyNot, row.Note = checked(field.Label, path, row.After, config)
	return row, !pyjson.Equal(row.Before, row.After)
}

// Compare says what differs between a run's settings and config.json's now. runFile is the run's settings.json whole,
// config config.json as the editor loads it, live the settings a backtest reads from that very config.
func Compare(runFile, config, live *pyjson.Object) Differences {
	run, changed := objectAt(runFile, "settings"), objectAt(runFile, "changed")
	found := Differences{Rows: []Row{}, BacktestOnly: []*pyjson.Object{}}
	differs := func(name string) bool { return !pyjson.Equal(run.Get(name), live.Get(name)) }
	for _, field := range settings.Fields {
		name := field.Name
		if name == sized || name == allowance {
			if row, is := sizing(field, run, config, live); is {
				row.Own = changed.Has(name)
				found.Rows = append(found.Rows, row)
			}
			continue
		}
		if field.Source == "" || release(name) || name == window || !run.Has(name) || !live.Has(name) {
			continue
		}
		// The window off on one side: its minutes go with the window's row.
		if slices.Contains(minutes, name) && !(pyjson.Truthy(run.Get(window)) && pyjson.Truthy(live.Get(window))) {
			continue
		}
		if !differs(name) {
			continue
		}
		path := catalog.PathOf(field.Source)
		whyNot, note := checked(field.Label, path, run.Get(name), config)
		if name == timezone && pyjson.Equal(run.Get(name), settings.TradingTimezone) {
			note = "The hours are read in the trading timezone again: config.json's key is removed"
		}
		if field.Group == settings.Engine {
			note = engineNote
		}
		found.Rows = append(found.Rows, Row{name, field.Label, field.Unit, field.Group, live.Get(name), run.Get(name),
			changed.Has(name), []string{path}, whyNot, note})
	}

	if run.Has(window) && live.Has(window) {
		field, _ := settings.FieldOf(window)
		rulePath := rulesPath + "[" + newsRule + "]"
		on := pyjson.Truthy(run.Get(window))
		if differs(window) {
			row := Row{Setting: window, Label: field.Label, Unit: field.Unit, Group: field.Group, Before: live.Get(window),
				After: run.Get(window), Own: changed.Has(window), Paths: []string{rulePath}}
			switch {
			case on && len(watched(run)) == 0:
				row.WhyNot = "The run watched no release: config.json's rule needs one at least"
			case on:
				row.Note = windowSaid(run)
			default:
				row.Note = "Removes the rule from config.json"
			}
			row.Own = row.Own || slices.ContainsFunc(minutes, changed.Has) ||
				slices.ContainsFunc(releases, func(one released) bool { return changed.Has(one.setting) })
			found.Rows = append(found.Rows, row)
		} else if on && !slices.ContainsFunc(releases, func(one released) bool { return !run.Has(one.setting) }) &&
			!slices.Equal(watched(run), watched(live)) {
			row := Row{Setting: events, Label: eventsLabel, Group: field.Group, Before: watched(live), After: watched(run),
				Own:   slices.ContainsFunc(releases, func(one released) bool { return changed.Has(one.setting) }),
				Paths: []string{rulePath + ".rule_config.events"}}
			if len(watched(run)) == 0 {
				row.WhyNot = "config.json's rule needs one release at least"
			}
			found.Rows = append(found.Rows, row)
		}
	}

	for _, field := range settings.Fields {
		if changed.Has(field.Name) && field.Source == "" {
			found.BacktestOnly = append(found.BacktestOnly, pyjson.Obj("setting", field.Name, "label", field.Label,
				"unit", field.Unit, "value", changed.Get(field.Name)))
		}
	}
	return found
}

// deep is a copy of a value of JSON that shares nothing with it.
func deep(value any) any {
	switch v := value.(type) {
	case *pyjson.Object:
		copied := &pyjson.Object{}
		for key, member := range v.All() {
			copied.Set(key, deep(member))
		}
		return copied
	case []any:
		copied := make([]any, len(v))
		for i, member := range v {
			copied[i] = deep(member)
		}
		return copied
	}
	return value
}

// Apply is a copy of config.json with the chosen rows of Compare applied; runFile, config and live are Compare's. A name
// that is not a row of the differences now, or a row that cannot be applied, is refused: the page reviews what it shows,
// and config.json may have changed since it was read.
func Apply(runFile, config, live *pyjson.Object, chosen []string) (*pyjson.Object, error) {
	if len(chosen) == 0 {
		return nil, refuse.Invalidf("Choose at least one setting to apply")
	}
	rows := map[string]Row{}
	for _, row := range Compare(runFile, config, live).Rows {
		rows[row.Setting] = row
	}
	var unknown, refused []string
	for _, name := range chosen {
		if _, known := rows[name]; !known {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return nil, refuse.Invalidf("No longer different from WATA's settings, or not a setting: %s", strings.Join(unknown, ", "))
	}
	for _, name := range chosen {
		if row := rows[name]; !row.Applies() {
			refused = append(refused, row.Label)
		}
	}
	if len(refused) > 0 {
		return nil, refuse.Invalidf("Cannot be applied: %s", strings.Join(refused, ", "))
	}

	run := objectAt(runFile, "settings")
	placed := deep(config).(*pyjson.Object)
	done := map[string]bool{}
	for _, name := range chosen {
		if done[name] {
			continue
		}
		done[name] = true
		row := rows[name]
		var err error
		switch {
		case name == window && pyjson.Truthy(row.After):
			for _, one := range minutes {
				if !run.Has(one) {
					// A failure and no refusal, as of a key that is not there.
					return nil, fmt.Errorf("the run has no %s", one)
				}
				field, _ := settings.FieldOf(one)
				path := catalog.PathOf(field.Source)
				if err = catalog.Place(placed, path, kept(path, run.Get(one))); err != nil {
					return nil, err
				}
			}
			list := []any{}
			for _, event := range watched(run) {
				list = append(list, event)
			}
			err = catalog.Place(placed, rulesPath+"["+newsRule+"].rule_config.events", list)
		case name == window:
			rest := slices.DeleteFunc(slices.Clone(ruleList(placed)), func(one any) bool { return ofType(one, newsRule) != nil })
			if trade := objectAt(placed, "trade"); trade != nil {
				trade.Set("rules", append([]any{}, rest...))
			}
		case name == events:
			list := []any{}
			for _, event := range row.After.([]string) {
				list = append(list, event)
			}
			err = catalog.Place(placed, row.Paths[0], list)
		case name == timezone && pyjson.Equal(row.After, settings.TradingTimezone):
			objectAt(ruleOf(placed, "market_hours"), "rule_config").Delete("timezone")
		default:
			err = catalog.Place(placed, row.Paths[0], kept(row.Paths[0], row.After))
		}
		if err != nil {
			return nil, err
		}
	}
	return placed, nil
}

func value(v any) string {
	switch held := v.(type) {
	case bool:
		if held {
			return "on"
		}
		return "off"
	case []string:
		if len(held) == 0 {
			return "none"
		}
		return strings.Join(held, ", ")
	case []any:
		parts := make([]string, len(held))
		for i, one := range held {
			parts[i] = pytext.Str(one)
		}
		if len(parts) == 0 {
			return "none"
		}
		return strings.Join(parts, ", ")
	}
	return pytext.Str(v)
}

// Said is the settings applied, as an audit entry names them: each by its label, from the live value to the run's.
func Said(rows []Row, chosen []string) string {
	var parts []string
	done := map[string]bool{}
	for _, name := range chosen {
		if at := slices.IndexFunc(rows, func(r Row) bool { return r.Setting == name }); at >= 0 && !done[name] {
			done[name] = true
			parts = append(parts, rows[at].Label+" "+value(rows[at].Before)+" → "+value(rows[at].After))
		}
	}
	return strings.Join(parts, "; ")
}
