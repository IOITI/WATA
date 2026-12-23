package replay

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Asked is what the replay command is asked: a signal rule by its id, or a script with the chart to run it on, and the days.
type Asked struct {
	Rule    string
	Script  string
	Version int // of the script, 0 for its current one

	Asset  string // capital/<EPIC>, saxo/<number> or dukascopy/<label>
	Side   bars.Side
	Bars   string   // 5 for minutes, 45S for seconds, R60 for a range
	Inputs string   // JSON, by their ids
	Map    []string // what an alert becomes, TITLE=ACTION
	Indice string

	First, Last pytime.Date
	Messages    bool   // each alert the rule says nothing of, and each alert() call, is read as a message
	HistoryDays *int   // nil for the rule's own, or else the engine's
	RestartTime string // HH:MM in UTC, empty for the engine's
}

// Place is where the command finds what it runs.
type Place struct {
	Scripts *pine.Scripts
	// Prices opens where the bars of a provider's assets are read, and gives what closes it: history.Open.
	Prices func(ctx context.Context, provider string) (prices Prices, closed func(), err error)
	Engine pine.EngineSettings
	Runner []string // its command
	Log    *slog.Logger
}

// Print answers what is asked as the command does, in JSON on out or, when it is refused, on wrong, and gives its exit code.
func (a Asked) Print(ctx context.Context, place Place, out, wrong io.Writer) int {
	for _, mapping := range a.Map {
		if _, action, is := cutLast(mapping, "="); !is || !slices.Contains(pine.Actions, pine.Action(pytext.Strip(action))) {
			names := make([]string, len(pine.Actions))
			for i, action := range pine.Actions {
				names[i] = string(action)
			}
			fmt.Fprintf(wrong, "--map %s: TITLE=ACTION, the action one of %s\n", pytext.Repr(mapping), strings.Join(names, ", "))
			return 2
		}
	}
	found, err := a.Replay(ctx, place)
	if err != nil {
		fmt.Fprintln(wrong, string(pyjson.MustMarshal(pyjson.Obj("error", err.Error()), pyjson.Style{})))
		return 1
	}
	fmt.Fprintln(out, string(pyjson.MustMarshal(found, pyjson.Style{Indent: 2})))
	if found.Has("error") {
		return 1
	}
	return 0
}

// Replay is what the rule, or the script, would have raised on the days asked. A script that fails on its bars is an
// answer, which says where.
func (a Asked) Replay(ctx context.Context, place Place) (*pyjson.Object, error) {
	rules := pine.NewRules(place.Scripts)
	rule, err := a.rule(rules, place.Scripts)
	if err != nil {
		return nil, err
	}
	program, err := rules.Program(rule)
	if err != nil {
		return nil, err
	}
	history, restart := place.Engine.HistoryDays, place.Engine.RestartTime
	if a.HistoryDays != nil {
		history = *a.HistoryDays
	} else if rule.HistoryDays != nil {
		history = *rule.HistoryDays
	}
	if a.RestartTime != "" {
		restart = a.RestartTime
	}
	minute, err := pine.RestartMinute(restart)
	if err != nil {
		return nil, err
	}
	prices, closed, err := place.Prices(ctx, rule.Asset.Provider)
	if err != nil {
		return nil, err
	}
	defer closed()
	session, err := New(program, prices, Options{Command: place.Runner, HistoryDays: history, Messages: a.Messages, Log: place.Log})
	if err != nil {
		return nil, err
	}
	defer session.Stop()
	if err := session.Start(ctx); err != nil {
		return nil, err
	}
	last := a.Last
	if last == (pytime.Date{}) {
		last = a.First
	}
	within := Span{a.First.At(0, 0, 0, time.UTC).Unix(), last.Add(1).At(0, 0, 0, time.UTC).Unix()}
	days, alerts, warnings, signals := []any{}, []any{}, []string{}, 0
	for _, span := range EngineDays(within, minute) {
		day, err := session.Run(ctx, span, &within)
		if failed := (*runner.Failed)(nil); errors.As(err, &failed) {
			return pyjson.Obj("error", failed.Error(), "where", failed.Said), nil
		} else if err != nil {
			return nil, err
		}
		said := pyjson.Obj("from", moment(span.Start), "to", moment(span.End), "bars", len(day.Bars))
		days = append(days, said)
		if len(day.Bars) == 0 {
			continue
		}
		said.Set("history_from", moment(day.HistoryFrom)).Set("milliseconds", day.Milliseconds).Set("alerts", len(day.Alerts))
		for _, warning := range day.Warnings {
			if !slices.Contains(warnings, warning) {
				warnings = append(warnings, warning)
			}
		}
		for _, alert := range day.Alerts {
			if alert.Candidate != nil && alert.Candidate.Action != "" {
				signals++
			}
			alerts = append(alerts, alert.object())
		}
	}
	libraries := make([]any, len(rule.Libraries))
	for i, pin := range rule.Libraries {
		libraries[i] = pyjson.Obj("name", pin.Name, "version", pin.Version)
	}
	return pyjson.Obj(
		"rule", pyjson.Obj(
			"id", rule.ID, "name", rule.Name, "asset", rule.Asset.String(), "side", string(rule.Side), "bars", rule.Bars.Label(), "indice", rule.Indice,
			"script", pyjson.Obj("id", rule.Script.ID, "version", rule.Script.Version), "libraries", libraries,
		),
		"engine", pyjson.Obj("history_days", history, "restart_time", restart, "runner", session.Versions().Object()),
		"days", days, "warnings", warnings, "alerts", alerts, "signals", signals,
	), nil
}

// object is an alert as the command says it.
func (a Alert) object() *pyjson.Object {
	said := pyjson.Obj(
		"bar_time", moment(a.Bar.OpenTime/1000), "bar_closed_at", moment(a.Bar.CloseTime/1000), "type", a.Kept.Get("type"),
		"title", a.Kept.Get("title"), "message", a.Kept.Get("message"), "signal", nil,
	)
	if made := a.Candidate; made != nil {
		signal := pyjson.Obj("action", nil, "confidence", nil, "detail", nil)
		if made.Action != "" {
			signal.Set("action", string(made.Action))
		}
		if made.Confidence != nil {
			signal.Set("confidence", *made.Confidence)
		}
		if made.Detail != "" {
			signal.Set("detail", made.Detail)
		}
		said.Set("signal", signal)
	}
	return said
}

// moment is a time as WATA writes it, in UTC.
func moment(at int64) string { return time.Unix(at, 0).UTC().Format(pytime.Zulu) }

// rule is the one asked, or one made of a script with its chart, run as the engine runs a rule.
func (a Asked) rule(rules *pine.Rules, scripts *pine.Scripts) (pine.Rule, error) {
	if a.Rule != "" {
		return rules.Rule(a.Rule)
	}
	provider, key, named := strings.Cut(a.Asset, "/")
	if !named {
		return pine.Rule{}, errors.New("--asset is capital/<EPIC>, saxo/<id> or dukascopy/<label>")
	}
	if provider != pine.Capital && provider != pine.Dukascopy && provider != pine.Saxo {
		return pine.Rule{}, errors.New("Replays read capital/<EPIC> and saxo/<id> from the database, dukascopy/<label> from day files")
	}
	script, err := scripts.Script(a.Script)
	if err != nil {
		return pine.Rule{}, err
	}
	rule := pine.Rule{
		ID: RuleID, Name: script.Name + " (replay)", Asset: pine.Asset{Provider: provider, Key: key}, Side: a.Side, AlertCalls: pine.Ignore,
		Indice: a.Indice, Mode: pine.Shadow,
	}
	if a.Messages {
		rule.AlertCalls = pine.Message
	}
	if rule.Script, rule.Libraries, err = rules.Pin(a.Script, cmp.Or(a.Version, script.Version)); err != nil {
		return pine.Rule{}, err
	}
	given, err := pyjson.UnmarshalString(a.Inputs)
	if err != nil {
		return pine.Rule{}, errors.New(`--inputs is JSON: {"in_0": 12}`)
	}
	values, are := given.(*pyjson.Object)
	if !are {
		return pine.Rule{}, errors.New("--inputs is a JSON object")
	}
	if rule.Bars, err = barsOf(a.Bars); err != nil {
		return pine.Rule{}, err
	}
	var inputs, alerts []any
	for id, value := range values.All() {
		inputs = append(inputs, pyjson.Obj("id", id, "value", value))
	}
	if rule.Inputs, err = pine.CheckInputs(inputs); err != nil {
		return pine.Rule{}, err
	}
	for _, mapping := range a.Map {
		title, action, _ := cutLast(mapping, "=")
		alerts = append(alerts, pyjson.Obj("title", title, "action", pytext.Strip(action)))
	}
	rule.Alerts, err = pine.CheckAlerts(alerts)
	return rule, err
}

// barsOf reads bars as the command is given them.
func barsOf(text string) (pine.Bars, error) {
	text = pytext.Strip(text)
	if text == "" || text[0] != 'R' && text[0] != 'r' {
		return pine.CheckBars(pyjson.Obj("type", pine.TimeBars, "timeframe", text))
	}
	ticks, err := strconv.ParseUint(text[1:], 10, 63)
	if err != nil {
		ticks = 0 // which no bars are of
	}
	return pine.CheckBars(pyjson.Obj("type", pine.RangeBars, "ticks", int64(ticks)))
}

// cutLast is strings.Cut at the last of the separators.
func cutLast(text, separator string) (before, after string, found bool) {
	if i := strings.LastIndex(text, separator); i >= 0 {
		return text[:i], text[i+len(separator):], true
	}
	return "", text, false
}
