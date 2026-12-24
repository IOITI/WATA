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
	"github.com/IOITI/wata/internal/history"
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

	First, Last pytime.Date // the last one counts too
	Messages    bool        // each alert the rule says nothing of, and each alert() call, is read as a message
	HistoryDays *int        // nil for the rule's own, or else the engine's
	RestartTime *string     // HH:MM in UTC, nil for the engine's
}

// Place is what the command finds where it runs.
type Place struct {
	Scripts *pine.Scripts
	Prices  func(provider string) (*history.Assets, error) // opens the assets of a provider
	Engine  pine.EngineSettings
	Node    string // by its name or its path
	Runner  string // the path of its program
	Log     *slog.Logger
}

// Print answers as the command does, in JSON on out or, when it is refused, on wrong, and gives its exit code.
func (a Asked) Print(ctx context.Context, find func() (*Place, error), out, wrong io.Writer) int {
	return a.print(ctx, find, a.Replay, out, wrong)
}

// print is Print for whatever answers what is asked.
func (a Asked) print(ctx context.Context, find func() (*Place, error), answer func(context.Context, *Place) (*pyjson.Object, error), out, wrong io.Writer) int {
	for _, mapping := range a.Map {
		_, action, is := cutLast(mapping, "=")
		if !is || !slices.Contains(pine.Actions, pine.Action(pytext.Strip(action))) {
			actions := make([]string, len(pine.Actions))
			for i, action := range pine.Actions {
				actions[i] = string(action)
			}
			fmt.Fprintf(wrong, "--map %s: TITLE=ACTION, the action one of %s\n", pytext.Repr(mapping), strings.Join(actions, ", "))
			return 2
		}
	}
	place, err := find()
	var found *pyjson.Object
	if err == nil {
		found, err = answer(ctx, place)
	}
	if err != nil {
		fmt.Fprintf(wrong, "%s\n", pyjson.MustMarshal(pyjson.Obj("error", err.Error()), pyjson.Style{}))
		return 1
	}
	fmt.Fprintf(out, "%s\n", pyjson.MustMarshal(found, pyjson.Style{Indent: 2}))
	if found.Has("error") {
		return 1
	}
	return 0
}

// ready is what is asked, found and checked: all it takes to run it.
type ready struct {
	rules       *pine.Rules
	program     *pine.Program
	prices      *history.Assets // to be closed
	historyDays int
	restartTime string // HH:MM in UTC
	restart     int    // the minute of the day it is
	command     []string
}

// prepare finds the rule, or makes one of the script, and gives the runner a heap of so many megabytes.
func (a Asked) prepare(place *Place, heap int) (*ready, error) {
	r := &ready{rules: pine.NewRules(place.Scripts)}
	rule, err := a.rule(r.rules, place.Scripts)
	if err != nil {
		return nil, err
	}
	if r.program, err = r.rules.Program(rule); err != nil {
		return nil, err
	}
	r.historyDays = *cmp.Or(a.HistoryDays, rule.HistoryDays, &place.Engine.HistoryDays)
	r.restartTime = *cmp.Or(a.RestartTime, &place.Engine.RestartTime)
	if r.prices, err = place.Prices(rule.Asset.Provider); err != nil {
		return nil, err
	}
	if r.restart, err = pine.RestartMinute(r.restartTime); err == nil {
		r.command, err = Command(place.Node, place.Runner, heap)
	}
	if err != nil {
		r.prices.Close()
		return nil, err
	}
	return r, nil
}

// Replay says what the rule, or the script, would have raised on the days asked. A script that fails on its bars is an
// answer too, which says where.
func (a Asked) Replay(ctx context.Context, place *Place) (*pyjson.Object, error) {
	r, err := a.prepare(place, Heap)
	if err != nil {
		return nil, err
	}
	defer r.prices.Close()
	session, err := New(r.program, r.prices, Options{Command: r.command, HistoryDays: r.historyDays, Messages: a.Messages, Log: place.Log})
	if err != nil {
		return nil, err
	}
	defer session.Stop()
	if err := session.Start(ctx); err != nil {
		return nil, err
	}

	midnight := func(day pytime.Date) int64 { return day.At(0, 0, 0, time.UTC).Unix() }
	within := Span{midnight(a.First), midnight(cmp.Or(a.Last, a.First).Add(1))}
	days, alerts, warnings, signals := []any{}, []any{}, []string{}, 0
	for _, span := range EngineDays(within, r.restart) {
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
		said.Set("history_from", moment(day.HistoryFrom)).Set("milliseconds", *day.Milliseconds).Set("alerts", len(day.Alerts))
		before := warnings
		for _, warning := range day.Warnings {
			if !slices.Contains(before, warning) {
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

	rule := r.program.Rule
	libraries := make([]any, len(rule.Libraries))
	for i, pin := range rule.Libraries {
		libraries[i] = pyjson.Obj("name", pin.Name, "version", pin.Version)
	}
	return pyjson.Obj(
		"rule", pyjson.Obj(
			"id", rule.ID, "name", rule.Name, "asset", rule.Asset.String(), "side", string(rule.Side), "bars", rule.Bars.Label(),
			"indice", rule.Indice, "script", pyjson.Obj("id", rule.Script.ID, "version", rule.Script.Version), "libraries", libraries,
		),
		"engine", pyjson.Obj("history_days", r.historyDays, "restart_time", r.restartTime, "runner", session.Versions().Object()),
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
		signal := pyjson.Obj("action", nil, "confidence", pyjson.OrNull(made.Confidence), "detail", nil)
		if made.Action != "" {
			signal.Set("action", string(made.Action))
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

// rule is the one asked, or one made of a script and its chart, which runs as the engine runs a rule.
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
		ID: RuleID, Name: script.Name + " (replay)", Asset: pine.Asset{Provider: provider, Key: key}, Side: a.Side,
		AlertCalls: pine.Ignore, Indice: a.Indice, Mode: pine.Shadow,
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

// barsOf reads the bars of a chart as the command is given them.
func barsOf(text string) (pine.Bars, error) {
	text = pytext.Strip(text)
	if text == "" || text[0] != 'R' && text[0] != 'r' {
		return pine.CheckBars(pyjson.Obj("type", pine.TimeBars, "timeframe", text))
	}
	// What is no number gives 0, and one too large the largest there is: no bars have either.
	ticks, _ := strconv.ParseUint(text[1:], 10, 63)
	return pine.CheckBars(pyjson.Obj("type", pine.RangeBars, "ticks", int64(ticks)))
}

// cutLast is strings.Cut at the last of the separators.
func cutLast(text, separator string) (before, after string, found bool) {
	if i := strings.LastIndex(text, separator); i >= 0 {
		return text[:i], text[i+len(separator):], true
	}
	return "", text, false
}
