// Package dayindicator says what to draw a day of a backtest, or of a signal rule, with: the script that made its
// signals, as it ran, and the bars it ran on. The pages run the script themselves, in the browser.
//
// The TA engine and the replays run a script per engine day, from one restart_time (UTC) to the next, on bars built from
// the asset's ten-second bars from history_days before that restart. Range bars change with where they start, so a day is
// drawn on those same bars, built by the replay's own code (package pine/replay).
//
//   - A Pine run keeps its script, its libraries and its inputs as it ran them (sources/, request.source.rule): drawn
//     exactly.
//   - A run of the signals a rule raised (paper trading) keeps the script version of each signal (ta_signals.json); the
//     rest of what the rule ran then comes from its history (package admin/rulehistory), or from the rule as it is now
//     when the history does not go back to that day, and the notes say so.
//   - A replay of the journal has no script of WATA: TradingView's alerts.
package dayindicator

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	daySeconds = 86_400
	noScript   = "TradingView's alerts made this run's signals: no script of WATA to draw"
	ofASweep   = "A sweep's combinations each ran with inputs of their own: run one on its own to see its days"
)

// Source is what a day is drawn from.
type Source struct {
	Scripts *pine.Scripts
	Rules   *pine.Rules
	History *rulehistory.History
}

// Parts are what a day ran, without its bars.
type Parts struct {
	Kind          string
	Script        *pyjson.Object // nil for a replay of the journal, which ran none
	Libraries     []any
	Inputs        []any
	InputsVersion any
	Alerts        any
	Chart         *pyjson.Object // asset, side, bars
	Begin, End    int64          // of the engine day, in seconds
	HistoryDays   any
	RestartTime   string
	Exact         bool
	Notes         []any
	Settings      *pyjson.Object // the run's; nil for a rule's day
}

func iso(seconds int64) string { return time.Unix(seconds, 0).UTC().Format(pytime.Zulu) }

// said is a day as the notes say it: 29 Oct.
func said(moment float64) string {
	return pytime.FromTimestamp(moment, time.UTC).Format("2 Jan")
}

// Window is the engine day a run's day was traded in: the one holding its noon in the run's timezone, from the restart at
// or before it to the next. The bars that close after that restart, later in the evening, are the next engine day's.
func Window(day pytime.Date, zone, restartTime string) (begin, end int64, err error) {
	location, err := pytime.Zone(zone)
	if err != nil {
		return 0, 0, err
	}
	restart, err := pine.RestartMinute(restartTime)
	if err != nil {
		return 0, 0, err
	}
	date, err := time.ParseInLocation(time.DateOnly, day.String(), location)
	if err != nil {
		return 0, 0, err
	}
	noon := time.Date(date.Year(), date.Month(), date.Day(), 12, 0, 0, 0, location).Unix()
	of := replay.EngineDays(replay.Span{Start: noon, End: noon + 1}, restart)[0]
	return of.Start, of.End, nil
}

// barsOfLabel are a rule's bars from their one word: R60 for range bars, else a timeframe.
func barsOfLabel(label any) (*pyjson.Object, error) {
	text := ""
	if pyjson.Truthy(label) {
		text = pytext.Str(label)
	}
	given := pyjson.Obj("type", "time", "timeframe", text)
	if len(text) > 1 && (text[0] == 'R' || text[0] == 'r') && strings.Trim(text[1:], "0123456789") == "" {
		ticks, err := strconv.ParseInt(text[1:], 10, 64)
		if err != nil {
			return nil, err
		}
		given = pyjson.Obj("type", "range", "ticks", ticks)
	}
	checked, err := pine.CheckBars(given)
	if err != nil {
		return nil, err
	}
	return checked.Object(), nil
}

// instant is a moment of a signal or of a run's file as epoch seconds: false for what is none.
func instant(value any) (float64, bool) { return rulehistory.Instant(value) }

// closed is when the bar of a signal closed.
func closed(row *pyjson.Object) (float64, bool) {
	if at, is := instant(row.Get("bar_closed_at")); is && at != 0 {
		return at, true
	}
	return instant(row.Get("raised_at"))
}

func barClosed(row *pyjson.Object) float64 {
	at, _ := instant(row.Get("bar_closed_at"))
	return at
}

// version is the version of the rule's script to draw an engine day with: the one that raised most of its signals (the
// later on a tie); without a signal that day, the nearest one raised before it, else after it, else fallback. With the
// versions raised that day, and how it was chosen.
func version(rows []*pyjson.Object, begin, end int64, fallback any) (chosen any, raised []int64, how string) {
	type signal struct {
		version int64
		at      float64
	}
	var inside, before, after []signal
	for _, row := range rows {
		number, whole := row.Get("script_version").(int)
		if value, is := pyjson.Whole(row.Get("script_version")); !whole && is && pyjson.IsInt(row.Get("script_version")) {
			number, whole = int(value), true
		}
		at, known := closed(row)
		switch {
		case !whole || !known:
		case float64(begin) < at && at <= float64(end):
			inside = append(inside, signal{int64(number), at})
		case at <= float64(begin):
			before = append(before, signal{int64(number), at})
		case at > float64(end):
			after = append(after, signal{int64(number), at})
		}
	}
	byMoment := func(a, b signal) int { return cmp.Compare(a.at, b.at) }
	if len(inside) > 0 {
		counts, latest := map[int64]int{}, map[int64]float64{}
		var seen []int64
		for _, one := range inside {
			if counts[one.version] == 0 {
				seen = append(seen, one.version)
			}
			counts[one.version]++
			latest[one.version] = max(latest[one.version], one.at)
		}
		best := seen[0]
		for _, number := range seen[1:] {
			if cmp.Or(cmp.Compare(counts[number], counts[best]), cmp.Compare(latest[number], latest[best])) > 0 {
				best = number
			}
		}
		slices.Sort(seen)
		return best, seen, "raised"
	}
	if len(before) > 0 {
		return slices.MaxFunc(before, byMoment).version, nil, "before"
	}
	if len(after) > 0 {
		return slices.MinFunc(after, byMoment).version, nil, "after"
	}
	return fallback, nil, "rule"
}

func universal(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// kept are a Pine run's script and libraries as it kept them in sources/, each as its pin says.
func kept(folder string, rule *pyjson.Object) (*pyjson.Object, []any, error) {
	read := func(pin *pyjson.Object, what string) (string, error) {
		number := pytext.Str(pin.Get("version"))
		path := filepath.Join(folder, "sources", filepath.Base(pytext.Str(pin.Get("id"))+"-v"+number+".pine"))
		content, err := os.ReadFile(path)
		if err != nil {
			return "", refuse.NotPossiblef("The run kept no copy of its %s (version %s)", what, number)
		}
		text := universal(string(content))
		if sum := sha256.Sum256([]byte(text)); pyjson.Truthy(pin.Get("sha256")) && hex.EncodeToString(sum[:]) != pin.Get("sha256") {
			return "", refuse.NotPossiblef("The run's copy of its %s is not the one it ran", what)
		}
		return text, nil
	}
	pin := rule.In("script")
	text, err := read(pin, "script")
	if err != nil {
		return nil, nil, err
	}
	script := pyjson.Obj("id", pin.Get("id"), "version", pin.Get("version"), "name", rule.Get("name"), "source", text)
	libraries := []any{}
	for _, one := range rule.Objects("libraries") {
		text, err := read(one, "library "+pytext.Repr(pytext.Str(one.Get("name"))))
		if err != nil {
			return nil, nil, err
		}
		libraries = append(libraries, pyjson.Obj("name", one.Get("name"), "id", one.Get("id"), "version", one.Get("version"), "source", text))
	}
	return script, libraries, nil
}

// stored is a version of a rule's script from the store, and its libraries: the definition's pins when it ran that
// version, else as the version imports them now. pinned says whether they are those it ran, note what to say when they may
// not be.
func (s Source) stored(id string, number any, definition *pyjson.Object) (script *pyjson.Object, libraries []any, pinned bool, note string, err error) {
	gone := func() error {
		return refuse.NotPossiblef("Version %s of the rule's script is gone: nothing to draw", pytext.Str(number))
	}
	at, _ := pyjson.Whole(number)
	text, err := s.Scripts.Source(id, int(at))
	if errors.Is(err, pine.ErrNotFound) {
		return nil, nil, false, "", gone()
	} else if err != nil {
		return nil, nil, false, "", err
	}
	current, err := s.Scripts.Script(id)
	if errors.Is(err, pine.ErrNotFound) {
		return nil, nil, false, "", gone()
	} else if err != nil {
		return nil, nil, false, "", err
	}
	script = pyjson.Obj("id", id, "version", number, "name", current.Name, "source", text)
	libraries = []any{}
	pin := definition.In("script")
	if definition != nil && pin.Get("id") == id && pyjson.Equal(pin.Get("version"), number) {
		for _, one := range definition.Objects("libraries") {
			of, _ := pyjson.Whole(one.Get("version"))
			source, err := s.Scripts.Source(one.Text("id"), int(of))
			if errors.Is(err, pine.ErrNotFound) {
				return nil, nil, false, "", refuse.NotPossiblef("Version %s of the library %s is gone: nothing to draw",
					pytext.Str(one.Get("version")), pytext.Repr(pytext.Str(one.Get("name"))))
			} else if err != nil {
				return nil, nil, false, "", err
			}
			libraries = append(libraries, pyjson.Obj("name", one.Get("name"), "id", one.Get("id"), "version", one.Get("version"), "source", source))
		}
		return script, libraries, true, "", nil
	}
	facts, err := pine.ReadFacts(text)
	if err != nil {
		return nil, nil, false, "", &refuse.Error{Kind: refuse.Invalid, Said: err.Error(), Cause: err}
	}
	pins, err := s.Rules.LibrariesOf(facts, current.Name)
	var said []string
	for i := 0; err == nil && i < len(pins); i++ {
		var source string
		source, err = s.Scripts.Source(pins[i].ID, pins[i].Version)
		libraries = append(libraries, pyjson.Obj("name", pins[i].Name, "id", pins[i].ID, "version", pins[i].Version, "source", source))
		said = append(said, pins[i].Name+" version "+strconv.Itoa(pins[i].Version))
	}
	if errors.Is(err, pine.ErrInvalid) || errors.Is(err, pine.ErrNotFound) {
		return nil, nil, false, "", refuse.NotPossiblef("Version %s of the rule's script cannot be drawn: %s", pytext.Str(number), err)
	} else if err != nil {
		return nil, nil, false, "", err
	}
	if len(said) > 0 {
		note = "Its libraries as they are now: " + strings.Join(said, ", ") + "."
	}
	return script, libraries, false, note, nil
}

// Asked is what rule's day is asked of: what nothing else says of it.
type Asked struct {
	RuleID      string
	Raised      []*pyjson.Object // the signals it raised, oldest first
	Begin, End  int64
	Chart       *pyjson.Object
	HistoryDays any
	Moment      float64 // when what it ran is read: Begin unless said
}

// RuleParts is what a signal rule ran on an engine day, from the signals it raised (the journal's rows: script_id,
// script_version, bar_closed_at, asset, side, bars) and its history: the version of its script that raised most of that
// day's signals, its libraries and inputs then, its asset, side and bars, and what to say when that is not known exactly.
func (s Source) RuleParts(asked Asked) (*Parts, error) {
	now, err := s.Rules.Rule(asked.RuleID)
	var ruleNow *pyjson.Object
	switch {
	case err == nil:
		ruleNow = now.Kept
	case !errors.Is(err, pine.ErrNotFound) && !errors.Is(err, pine.ErrInvalid):
		return nil, err
	}
	lines, err := s.History.Lines()
	if err != nil {
		return nil, err
	}
	moment := asked.Moment
	if math.IsNaN(moment) {
		moment = float64(asked.Begin)
	}
	definition, known := rulehistory.DefinitionAt(lines, ruleNow, asked.RuleID, moment)
	pin := definition.In("script")
	chosen, raisedVersions, how := version(asked.Raised, asked.Begin, asked.End, pin.Get("version"))
	if chosen == nil {
		return nil, refuse.NotPossiblef("The rule is gone, and no signal of it says which script it ran: nothing to draw")
	}
	var own []*pyjson.Object
	for _, row := range asked.Raised {
		if _, is := row.Get("script_id").(string); is {
			own = append(own, row)
		}
	}
	id, has := pin.Get("id").(string)
	if (!has || id == "") && len(own) > 0 {
		id, has = own[len(own)-1].Text("script_id"), true
	}
	if how == "raised" && len(own) > 0 {
		// None of that version may name its script: it is then the rule's, or the last one named. Python fails there.
		if at := slices.IndexFunc(own, func(row *pyjson.Object) bool { return pyjson.Equal(row.Get("script_version"), chosen) }); at >= 0 {
			id, has = own[at].Text("script_id"), true
		}
	}
	if !has {
		return nil, refuse.NotPossiblef("The rule is gone, and no signal of it says which script it ran: nothing to draw")
	}
	script, libraries, pinned, librariesSaid, err := s.stored(id, chosen, definition)
	if err != nil {
		return nil, err
	}

	var last *pyjson.Object
	for _, row := range asked.Raised {
		if at := barClosed(row); float64(asked.Begin) < at && at <= float64(asked.End) {
			last = row
		}
	}
	drawn := asked.Chart
	switch {
	case last != nil:
		if on, is := chartOf(last); is {
			drawn = on
		}
	case definition != nil:
		if definition.Has("asset") && definition.Has("side") && definition.Has("bars") {
			drawn = pyjson.Obj("asset", definition.Get("asset"), "side", definition.Get("side"), "bars", definition.Get("bars"))
		}
	}
	if drawn == nil {
		return nil, refuse.NotPossiblef("Nothing says which bars the rule ran on: nothing to draw")
	}
	inputsVersion := pin.Get("version")
	of := pytext.Str(chosen)
	notes := []any{}
	switch {
	case len(raisedVersions) > 1:
		versions := make([]string, len(raisedVersions))
		for i, number := range raisedVersions {
			versions[i] = strconv.FormatInt(number, 10)
		}
		notes = append(notes, "Its signals that day were raised by versions "+strings.Join(versions, ", ")+
			" of the script: drawn with version "+of+", which raised most of them.")
	case how != "raised":
		end := ", the rule's."
		if how != "rule" {
			end = ", the nearest one raised."
		}
		notes = append(notes, "No signal of the rule that day says which script it ran: drawn with version "+of+end)
	}
	switch {
	case definition == nil:
		notes = append(notes, "The rule is gone, and WATA kept no record of its inputs then: drawn with the script's own.")
	case !known:
		on := ""
		if changed, is := instant(ruleNow.Get("run_changed_at")); is && changed != 0 {
			on = "on " + said(changed) + ", "
		}
		notes = append(notes, "The rule changed "+on+"after this day, before WATA kept what each rule ran: "+
			"drawn with version "+of+", which raised its signals, and the rule's inputs of now, matched by name.")
	case !pinned:
		notes = append(notes, "The rule ran version "+pytext.Str(inputsVersion)+" when this engine day began: drawn with version "+of+
			", which raised its signals, and the rule's inputs of then, matched by name.")
	}
	if librariesSaid != "" {
		notes = append(notes, librariesSaid)
	}
	inputs := definition.List("inputs")
	if len(inputs) == 0 {
		inputs = []any{}
	}
	mapped := definition
	if mapped == nil || mapped.Len() == 0 {
		mapped = ruleNow
	}
	history := asked.HistoryDays
	if definition.Has("history_days") {
		history = definition.Get("history_days")
	}
	return &Parts{
		Script: script, Libraries: libraries, Chart: drawn, Inputs: inputs, InputsVersion: inputsVersion,
		// What each of its alerts became then: a day read again maps them as the rule did.
		Alerts: mapped.Get("alerts"), HistoryDays: history, Exact: known && pinned, Notes: notes,
		Begin: asked.Begin, End: asked.End,
	}, nil
}

// chartOf is the chart a signal was raised on; false when it does not say it whole.
func chartOf(signal *pyjson.Object) (*pyjson.Object, bool) {
	if !signal.Has("asset") || !signal.Has("side") || !signal.Has("bars") {
		return nil, false
	}
	provider, key, found := strings.Cut(pytext.Str(signal.Get("asset")), "/")
	if !found {
		return nil, false
	}
	chart, err := barsOfLabel(signal.Get("bars"))
	if err != nil {
		return nil, false
	}
	return pyjson.Obj("asset", pyjson.Obj("provider", provider, "key", key), "side", signal.Get("side"), "bars", chart), true
}

// Bars are the strategy's bars of [anchor, end) as a replay builds them, with the asset's decimals, nil when not known.
func Bars(ctx context.Context, prices replay.Prices, chart *pyjson.Object, anchor, end int64) ([]bars.Candle, any, error) {
	of := pine.ReadRule(chart)
	recorded, err := prices.Bars(ctx, of.Asset.Provider, of.Asset.Key, anchor, end)
	switch {
	case err != nil && (postgres.Failed(err) || ctx.Err() != nil):
		return nil, nil, err
	case err != nil:
		// No database to read them from, or an asset the feed never recorded.
		return nil, nil, refuse.NotPossiblef("%s", err)
	}
	made, err := replay.Build(of.Asset, of.Side, of.Bars, recorded, end)
	var tooLarge *replay.TooLarge
	if errors.As(err, &tooLarge) {
		return nil, nil, refuse.Invalidf("%s", err)
	} else if err != nil {
		return nil, nil, err
	}
	var decimals any
	switch {
	case recorded.Said != nil:
		decimals = *recorded.Said
	case of.Bars.Kind != pine.TimeBars || recorded.Len() > 0:
		decimals = recorded.Decimals()
	}
	return made, decimals, nil
}

// drawn is what a day is drawn with, a run's or a rule's: the script and its inputs, and the bars it ran on.
func drawn(p *Parts, made []bars.Candle, decimals any, anchor int64) (*pyjson.Object, error) {
	of := pine.ReadRule(p.Chart)
	ticker := pine.Ticker{Asset: of.Asset, Side: of.Side}
	timeframe := of.Bars.Timeframe
	if of.Bars.Kind != pine.TimeBars {
		ticker.Ticks, timeframe = of.Bars.Ticks, "1"
	}
	text, err := runner.Text(made, true)
	if err != nil {
		return nil, err
	}
	history, _ := pyjson.Number(p.HistoryDays)
	return pyjson.Obj("kind", p.Kind, "script", p.Script, "libraries", p.Libraries, "inputs", p.Inputs,
		"inputs_version", p.InputsVersion, "chart", p.Chart, "ticker", ticker.String(), "timeframe", timeframe,
		"decimals", decimals, "window", pyjson.Obj("begin", iso(p.Begin), "end", iso(p.End), "anchor", iso(anchor)),
		"history_days", int(history), "restart_time", p.RestartTime, "bars", text, "exact", p.Exact, "notes", p.Notes), nil
}

func anchorOf(p *Parts) (int64, error) {
	days, is := pyjson.Number(p.HistoryDays)
	if !is {
		return 0, errors.New("the rule's history_days are no number")
	}
	return p.Begin - int64(days)*daySeconds, nil
}

// Run is what a run's day ran, without its bars: the engine day holding it, the script, its libraries and inputs, the bars
// it ran on and how far before it. folder is the run's, its id already checked.
func (s Source) Run(folder string, day pytime.Date) (*Parts, error) {
	read := func(name string) any {
		value, err := jsonfile.Read(filepath.Join(folder, name))
		if err != nil {
			return nil
		}
		return value
	}
	object := func(name string) *pyjson.Object {
		found, _ := read(name).(*pyjson.Object)
		return found
	}
	request := object("request.json")
	if object("status.json").Get("state") != "done" {
		return nil, refuse.NotPossiblef("This backtest has no results yet")
	}
	if request.Get("kind") == "sweep" {
		return nil, refuse.NotPossiblef(ofASweep)
	}
	days, _ := read("days.json").([]any)
	if !slices.ContainsFunc(days, func(entry any) bool {
		of, _ := entry.(*pyjson.Object)
		return of.Get("day") == day.String()
	}) {
		return nil, refuse.Invalidf("The run covers %s to %s: %s is not one of its days",
			pytext.Str(request.Get("from")), pytext.Str(request.Get("to")), day.String())
	}
	settings := object("settings.json").In("settings")
	if settings == nil {
		settings = &pyjson.Object{}
	}
	textOr := func(key, fallback string) string {
		if value := settings.Get(key); pyjson.Truthy(value) {
			return pytext.Str(value)
		}
		return fallback
	}
	restartTime := textOr("restart_time", "21:15")
	begin, end, err := Window(day, textOr("timezone", "Europe/Paris"), restartTime)
	if err != nil {
		return nil, err
	}
	historyDays := any(int64(1))
	if settings.Has("history_days") {
		historyDays = settings.Get("history_days")
	}
	source := request.In("source")
	kind := source.Text("kind")
	var parts *Parts
	switch kind {
	case "pine":
		rule := source.In("rule")
		script, libraries, err := kept(folder, rule)
		if err != nil {
			return nil, err
		}
		inputs := rule.List("inputs")
		if len(inputs) == 0 {
			inputs = []any{}
		}
		parts = &Parts{
			Script: script, Libraries: libraries, Inputs: inputs, InputsVersion: rule.In("script").Get("version"),
			Chart:       pyjson.Obj("asset", rule.Get("asset"), "side", rule.Get("side"), "bars", rule.Get("bars")),
			HistoryDays: historyDays, Exact: true, Notes: []any{}, Alerts: rule.Get("alerts"),
		}
	case "ta_signals":
		listed, _ := read("ta_signals.json").([]any)
		var raised []*pyjson.Object
		for _, one := range listed {
			if row, is := one.(*pyjson.Object); is {
				raised = append(raised, row)
			}
		}
		parts, err = s.RuleParts(Asked{
			RuleID: source.In("rule").Text("id"), Raised: raised, Begin: begin, End: end, Chart: request.In("chart"),
			HistoryDays: historyDays, Moment: math.NaN(),
		})
		if err != nil {
			return nil, err
		}
	case "journal":
		// The chart its form named, which a journal's day is read on (nil for a run of before).
		parts = &Parts{Libraries: []any{}, Inputs: []any{}, Exact: true, Notes: []any{}, Chart: request.In("chart"), HistoryDays: historyDays}
	default:
		return nil, refuse.NotPossiblef("This run's signals came from nowhere WATA can draw")
	}
	parts.Kind, parts.Begin, parts.End, parts.RestartTime, parts.Settings = kind, begin, end, restartTime, settings
	return parts, nil
}

// RunDay is what to draw a run's day with; folder is the run's, its id already checked.
func (s Source) RunDay(ctx context.Context, folder string, day pytime.Date, prices replay.Prices) (*pyjson.Object, error) {
	parts, err := s.Run(folder, day)
	if err != nil {
		return nil, err
	}
	if parts.Script == nil {
		return nil, refuse.NotPossiblef(noScript)
	}
	anchor, err := anchorOf(parts)
	if err != nil {
		return nil, err
	}
	made, decimals, err := Bars(ctx, prices, parts.Chart, anchor, parts.End)
	if err != nil {
		return nil, err
	}
	return drawn(parts, made, decimals, anchor)
}

// RuleDay is a day of a signal rule with its script, as the engine ran it: the engine day holding the day's noon in the
// trading timezone, its bars from the history before its restart (the rule's own, else the engine's), the script,
// libraries and inputs it ran then, and the signals it raised that engine day (raised, the journal's rows, in any order).
func (s Source) RuleDay(ctx context.Context, day pytime.Date, rule *pine.Rule, raised []*pyjson.Object,
	prices replay.Prices, zone, restartTime string, historyDays int) (*pyjson.Object, error) {
	date, err := time.Parse(time.DateOnly, day.String())
	if err != nil {
		return nil, err
	}
	if weekday := date.Weekday(); weekday == time.Saturday || weekday == time.Sunday {
		return nil, refuse.Invalidf("%s is a %s: the market is closed, and the engine has no day", day.String(), weekday.String())
	}
	// Oldest first, as a run keeps them: the latest is the last.
	raised = slices.Clone(raised)
	slices.SortStableFunc(raised, func(a, b *pyjson.Object) int {
		x, _ := pyjson.Number(a.Get("id"))
		y, _ := pyjson.Number(b.Get("id"))
		return cmp.Or(cmp.Compare(barClosed(a), barClosed(b)), cmp.Compare(x, y))
	})
	begin, end, err := Window(day, zone, restartTime)
	if err != nil {
		return nil, err
	}
	made, is := instant(rule.Kept.Get("created_at"))
	if is && made >= float64(end) {
		return nil, refuse.Invalidf("The rule was made on %s: %s comes before it", said(made), day.String())
	}
	// A rule made during the day is drawn as it was made.
	moment := float64(begin)
	if is && made >= float64(begin) {
		moment = math.Trunc(made) + 1
	}
	parts, err := s.RuleParts(Asked{
		RuleID: rule.ID, Raised: raised, Begin: begin, End: end, HistoryDays: historyDays, Moment: moment,
		Chart: pyjson.Obj("asset", rule.Kept.Get("asset"), "side", rule.Kept.Get("side"), "bars", rule.Kept.Get("bars")),
	})
	if err != nil {
		return nil, err
	}
	parts.Kind, parts.RestartTime = "rule", restartTime
	anchor, err := anchorOf(parts)
	if err != nil {
		return nil, err
	}
	candles, decimals, err := Bars(ctx, prices, parts.Chart, anchor, end)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(candles, func(bar bars.Candle) bool { return bar.OpenTime >= begin*1000 }) {
		on := pine.ReadRule(parts.Chart).Asset
		return nil, refuse.NotPossiblef("No bar of %s/%s that engine day: its feed recorded nothing then", on.Provider, on.Key)
	}
	answer, err := drawn(parts, candles, decimals, anchor)
	if err != nil {
		return nil, err
	}
	signals := []any{}
	for _, row := range raised {
		if at := barClosed(row); float64(begin) < at && at <= float64(end) {
			signals = append(signals, row)
		}
	}
	return answer.Set("day", day.String()).Set("signals", signals), nil
}
