package study

import (
	"context"
	"encoding/base64"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/regimes"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/dayview"
	"github.com/IOITI/wata/internal/research/picture"
)

const (
	usualRows, mostRows           = 180, 400
	usualViewPlots, mostViewPlots = 4, 8
	// The plots it lists with their figures, whatever it tabulates.
	listedPlots = 30
	// What a view says at most, its picture aside: an answer's 32,000 characters, less what the tool adds to it.
	viewCharacters = 31_000
)

// viewed is what a view asks, read.
type viewed struct {
	rows        int
	day         pytime.Date
	zone        *time.Location
	clock       *time.Location // of the rules' trading hours
	open, close int
	history     int
	engineBegin int64
	engineEnd   int64
	from, to    int64 // the hours shown, within the engine day
}

// span reads [begin, end], epoch seconds.
func span(value any, what string) (int64, int64, error) {
	list, is := value.([]any)
	if is && len(list) == 2 {
		begin, first := pyjson.Whole(list[0])
		end, last := pyjson.Whole(list[1])
		if first && last && begin < end {
			return begin, end, nil
		}
	}
	return 0, 0, refuse("The %s is [begin, end], epoch seconds", what)
}

// hourOf is int(hours.get(key, otherwise)).
func hourOf(hours *pyjson.Object, key string, otherwise int) (int, error) {
	value := given(hours, key, otherwise)
	if text, is := value.(string); is {
		number, err := strconv.Atoi(pytext.Strip(text))
		if err != nil {
			return 0, refuse("invalid literal for int() with base 10: %s", pytext.Repr(text))
		}
		return number, nil
	}
	number, is := pyjson.Real(value)
	if !is {
		return 0, &crash{refuse("int() argument must be a string, a bytes-like object or a real number, not '%s'", pyjson.TypeName(value))}
	}
	if math.IsNaN(number) {
		return 0, refused("cannot convert float NaN to integer")
	}
	if math.IsInf(number, 0) {
		return 0, &crash{refused("cannot convert float infinity to integer")}
	}
	return int(number), nil
}

func (s *Study) viewed(request *pyjson.Object) (*viewed, error) {
	wanted := &viewed{}
	var err error
	if wanted.rows, err = wholeWithin(given(request, "rows", usualRows), 20, mostRows, "rows"); err != nil {
		return nil, err
	}
	text, is := request.Get("day").(string)
	if wanted.day, err = pytime.ParseDate(text); !is || err != nil {
		return nil, refused("The day is YYYY-MM-DD")
	}
	if wanted.zone, err = zoneOf(pytext.Str(or(request.Get("timezone"), "Europe/Paris"))); err != nil {
		return nil, err
	}
	hours, _ := or(request.Get("hours"), &pyjson.Object{}).(*pyjson.Object)
	if hours == nil {
		return nil, &crash{refused("The hours are an object")}
	}
	if wanted.clock, err = zoneOf(pytext.Str(or(hours.Get("zone"), or(request.Get("timezone"), "Europe/Paris")))); err != nil {
		return nil, err
	}
	if wanted.open, err = hourOf(hours, "start_hour", 8); err != nil {
		return nil, err
	}
	if wanted.close, err = hourOf(hours, "end_hour", 22); err != nil {
		return nil, err
	}
	if wanted.history, err = s.historyOf(request); err != nil {
		return nil, err
	}
	if engine := request.Get("engine"); engine != nil {
		if wanted.engineBegin, wanted.engineEnd, err = span(engine, "engine day"); err != nil {
			return nil, err
		}
	} else {
		// The engine day a backtest trades the day in: the one holding its noon.
		minute, err := restartMinute(s.Engine.RestartTime)
		if err != nil {
			return nil, err
		}
		noon := wanted.day.Localize(12, 0, 0, wanted.zone).Unix()
		days, err := engineDays(replay.Span{Start: noon, End: noon + 1}, minute)
		if err != nil {
			return nil, err
		}
		wanted.engineBegin, wanted.engineEnd = days[0].Start, days[0].End
	}
	begin, end, err := span(request.Get("view"), "window shown")
	if err != nil {
		return nil, err
	}
	wanted.from, wanted.to = max(begin, wanted.engineBegin), min(end, wanted.engineEnd)
	if wanted.from >= wanted.to {
		return nil, refuse("The hours asked are outside the engine day (%s the day before to %s): the script ran on nothing then",
			wanted.said(wanted.engineBegin), wanted.said(wanted.engineEnd))
	}
	return wanted, nil
}

// said is a moment (in seconds) as a clock of the view's timezone shows it.
func (v *viewed) said(moment int64) string { return dayview.Clock(float64(moment*1000), v.zone, false) }

// partsProgram is a run's own script, libraries, inputs and bars as it kept them, run as the run ran them.
func partsProgram(request *pyjson.Object) (*pine.Program, error) {
	parts, _ := request.Get("parts").(*pyjson.Object)
	script, chart := parts.In("script"), parts.In("chart")
	for _, needed := range []struct {
		of  *pyjson.Object
		key []string
	}{{parts, []string{"script", "chart"}}, {script, []string{"id", "version", "source"}}, {chart, []string{"asset", "side", "bars"}}} {
		for _, key := range needed.key {
			if !needed.of.Has(key) {
				return nil, &crash{refuse("KeyError: %s", pytext.Repr(key))}
			}
		}
	}
	name := pytext.Str(or(script.Get("name"), "Its script"))
	rule := pine.Rule{
		ID: replay.RuleID, Name: name + " v" + pytext.Str(script.Get("version")), Side: bars.Side(chart.Text("side")),
		Indice: pytext.Str(or(request.Get("indice"), "us100")), Mode: pine.Shadow,
		AlertCalls: pine.Action(pytext.Str(given(request, "alert_calls", string(pine.Ignore)))),
	}
	asset, _ := chart.Get("asset").(*pyjson.Object)
	rule.Asset = pine.Asset{Provider: asset.Text("provider"), Key: asset.Text("key")}
	source := script.Text("source")
	program := &pine.Program{Source: source, LibrarySources: []string{}}
	for _, entry := range parts.Objects("libraries") {
		library := entry.Text("source")
		version, _ := pyjson.Whole(entry.Get("version"))
		rule.Libraries = append(rule.Libraries, pine.Pin{Name: entry.Text("name"), ID: entry.Text("id"), Version: int(version), SHA256: digestOf(library)})
		program.LibrarySources = append(program.LibrarySources, library)
	}
	var err error
	if rule.Bars, err = pine.CheckBars(chart.Get("bars")); err != nil {
		return nil, err
	}
	version, _ := pyjson.Whole(script.Get("version"))
	rule.Script = pine.Pin{ID: script.Text("id"), Version: int(version), SHA256: digestOf(source)}
	if rule.Inputs, err = pine.CheckInputs(parts.List("inputs")); err != nil {
		return nil, err
	}
	alerts, _ := or(request.Get("alerts"), &pyjson.Object{}).(*pyjson.Object)
	var list []any
	for title, action := range alerts.All() {
		list = append(list, pyjson.Obj("title", title, "action", action))
	}
	if rule.Alerts, err = pine.CheckAlerts(list); err != nil {
		return nil, err
	}
	program.Rule = rule
	return program, nil
}

// previousClose is the last price of the trading hours of the weekday before the day (its gap's), read further back when
// needed; 0 and false when there is none.
func previousClose(ctx context.Context, prices *kept, asset pine.Asset, side bars.Side, wanted *viewed, series *recorded.Asset) (float64, bool, error) {
	for back := 1; back <= 5; back++ {
		before := wanted.day.Add(-back)
		if before.Weekend() {
			continue
		}
		hours, err := hoursOf(before, wanted)
		if err != nil {
			return 0, false, err
		}
		found, is := hours.Close(series)
		if !is {
			earlier, err := prices.Bars(ctx, asset.Provider, asset.Key, hours.Start, hours.End)
			if err != nil {
				return 0, false, err
			}
			found, is = hours.Close(recorded.NewAsset(earlier.Rows, side))
		}
		if is {
			return found, true, nil
		}
	}
	return 0, false, nil
}

func hoursOf(day pytime.Date, wanted *viewed) (regimes.Hours, error) {
	if wanted.open < 0 || wanted.open > 23 || wanted.close < 0 {
		return regimes.Hours{}, refused("hour must be in 0..23")
	}
	return regimes.HoursOf(day, wanted.clock, wanted.open, wanted.close), nil
}

// ran is what a view reads of the script's day and of the prices.
type ran struct {
	program  *pine.Program // nil for prices alone
	asset    pine.Asset
	side     bars.Side
	chart    pine.Bars
	day      *replay.Day // nil without a script
	decimals *int
	bars     []bars.Candle
	series   *recorded.Asset
	previous any // the close before, nil when unknown
}

func (s *Study) viewedProgram(request *pyjson.Object) (*ran, error) {
	found := &ran{}
	var err error
	switch {
	case pyjson.Truthy(request.Get("parts")):
		found.program, err = partsProgram(request)
	case request.Get("source") != nil || pyjson.Truthy(request.Get("script")):
		found.program, err = s.studied(request)
	default:
		var side string
		if side, err = sideOf(request); err != nil {
			return nil, err
		}
		found.side = bars.Side(side)
		if found.asset, err = assetOf(request.Get("asset")); err != nil {
			return nil, err
		}
		found.chart, err = BarsOf(given(request, "bars", "1"))
		return found, err
	}
	if err != nil {
		return nil, err
	}
	found.asset, found.side, found.chart = found.program.Asset, found.program.Side, found.program.Bars
	return found, nil
}

func (s *Study) ranDay(ctx context.Context, request *pyjson.Object, wanted *viewed, found *ran) error {
	anchor := wanted.engineBegin - int64(wanted.history)*day
	prices, err := s.open(found.asset.Provider)
	if err != nil {
		return err
	}
	defer prices.Close()
	if found.program != nil {
		command := s.Command
		if command == nil {
			if command, err = replay.Command(s.Node, s.Runner, s.Memory); err != nil {
				return err
			}
		}
		replayed, err := replay.New(found.program, prices, replay.Options{
			Command: command, HistoryDays: wanted.history, Timeout: s.Timeout, Log: s.Log,
		})
		if err != nil {
			return err
		}
		err = func() error {
			defer replayed.Stop()
			if err := replayed.Start(ctx); err != nil {
				return err
			}
			found.day, err = replayed.Study(ctx, replay.Span{Start: wanted.engineBegin, End: wanted.engineEnd}, nil)
			return err
		}()
		if err != nil {
			return err
		}
	}
	recording, err := prices.Bars(ctx, found.asset.Provider, found.asset.Key, anchor, wanted.engineEnd)
	if err != nil {
		return err
	}
	found.decimals = recording.Said
	if recording.Len() > 0 {
		decimals := recording.Decimals()
		found.decimals = &decimals
	}
	if found.day == nil {
		if found.bars, err = replay.Build(found.asset, found.side, found.chart, recording, wanted.engineEnd); err != nil {
			return err
		}
	} else {
		found.bars = found.day.Bars
	}
	found.series = recorded.NewAsset(recording.Rows, found.side)
	previous, is, err := previousClose(ctx, prices, found.asset, found.side, wanted, found.series)
	if is {
		found.previous = previous
	}
	return err
}

// barSeconds is how long a bar of time is; 0 for a range bar.
func barSeconds(chart pine.Bars) int {
	if chart.Kind != pine.TimeBars {
		return 0
	}
	seconds, _ := pine.TimeframeSeconds(chart.Timeframe)
	return int(seconds)
}

func rounded(value float64, decimals *int) float64 {
	if decimals == nil {
		return value
	}
	return pynum.Round(value, *decimals)
}

func (s *Study) view(ctx context.Context, request *pyjson.Object) (*pyjson.Object, error) {
	wanted, err := s.viewed(request)
	if err != nil {
		return nil, err
	}
	found, err := s.viewedProgram(request)
	if err != nil {
		return nil, err
	}
	if err := s.ranDay(ctx, request, wanted, found); err != nil {
		return nil, err
	}
	var inside []bars.Candle
	for _, bar := range found.bars {
		if wanted.from*1000 <= bar.OpenTime && bar.OpenTime < wanted.to*1000 {
			inside = append(inside, bar)
		}
	}
	assetName := found.asset.String()
	if len(inside) == 0 {
		return nil, refuse("No bar of %s in the hours asked: its feed recorded nothing then", assetName)
	}

	var times []int64
	series := &pyjson.Object{}
	if found.day != nil {
		times, series = seriesOf(found.day)
	}
	place := make(map[int64]int, len(times))
	for i, moment := range times {
		place[moment] = i
	}
	all := &pyjson.Object{}
	for name := range series.Keys() {
		values := series.List(name)
		of := make([]any, len(inside))
		for i, bar := range inside {
			if at, there := place[bar.OpenTime]; there && at < len(values) {
				of[i] = values[at]
			}
		}
		all.Set(name, of)
	}
	low, high := inside[0].Low, inside[0].High
	for _, bar := range inside[1:] {
		low, high = min(low, bar.Low), max(high, bar.High)
	}
	over, _ := dayview.Panes(all, low, high)
	listedFigures := []any{}
	var drawable []string
	for name := range all.Keys() {
		values := all.List(name)
		if len(listedFigures) < listedPlots {
			figures := summary(values)
			pane := "own"
			if slices.Contains(over, name) {
				pane = "price"
			}
			listedFigures = append(listedFigures, pyjson.Obj("name", name, "pane", pane, "na_share", figures.Get("na_share"),
				"min", figures.Get("min"), "max", figures.Get("max"), "last", figures.Get("last")))
		}
		if slices.ContainsFunc(values, func(value any) bool { _, is := dayview.Finite(value); return is }) {
			drawable = append(drawable, name)
		}
	}
	var chosen []string
	asked, _ := or(request.Get("plots"), []any{}).([]any)
	for _, one := range asked {
		if name, is := one.(string); is && all.Has(name) && len(chosen) < mostViewPlots {
			chosen = append(chosen, name)
		}
	}
	if len(chosen) == 0 {
		chosen = head(drawable, usualViewPlots)
	}
	// A name asked twice is tabulated once.
	var tabulated []string
	for _, name := range chosen {
		if !slices.Contains(tabulated, name) {
			tabulated = append(tabulated, name)
		}
	}

	// The alerts of the hours shown, with what price did after each.
	var alerts []picture.Alert
	var raised []dayview.Raised
	listed := []any{}
	if found.day != nil {
		for _, one := range found.day.Alerts {
			bar := one.Bar
			if !(wanted.from*1000 <= bar.OpenTime && bar.OpenTime < wanted.to*1000) {
				continue
			}
			title := or(one.Kept.Get("title"), one.Kept.Get("type"))
			action := ""
			if one.Candidate != nil {
				action = string(one.Candidate.Action)
			}
			price := rounded(bar.Close, found.decimals)
			moves := dayview.MovedAt(found.series, float64(bar.CloseTime)/1000, action)
			alerts = append(alerts, picture.Alert{Title: title, Action: action, At: bar.CloseTime})
			raised = append(raised, dayview.Raised{Title: pytext.Str(title), Action: action, Moves: moves})
			var said any
			if action != "" {
				said = action
			}
			line := pyjson.Obj("at", dayview.Clock(float64(bar.CloseTime), wanted.zone, true), "title", title, "action", said, "price", price)
			if moves != nil {
				line.Set("after_bp", moves.After).Set("best", moves.Best).Set("worst", moves.Worst)
			}
			listed = append(listed, line)
		}
	}
	byTitle := dayview.ByTitle(raised)
	// A run's signals of the day that became no trade: why each was refused, failed or found no turbo.
	refusedSignals := []any{}
	signals, _ := or(request.Get("signals"), []any{}).([]any)
	for _, one := range signals {
		signal, _ := one.(*pyjson.Object)
		at, _ := dayview.Epoch(signal.Get("at"))
		line := pyjson.Obj("at", dayview.Clock(at*1000, wanted.zone, true))
		for _, key := range []string{"action", "fate", "rule", "reason"} {
			if value := signal.Get(key); value != nil {
				line.Set(key, value)
			}
		}
		refusedSignals = append(refusedSignals, line)
	}

	hours, err := hoursOf(wanted.day, wanted)
	if err != nil {
		return nil, err
	}
	regime, _ := request.Get("regime").(*pyjson.Object)
	if !pyjson.Truthy(request.Get("regime")) {
		before, _ := found.previous.(float64)
		regime = regimes.Of(found.series, before, wanted.day, hours, market.News().On(wanted.day)).Figures()
	}
	figures := &pyjson.Object{}
	if prices := dayview.Prices(found.series, float64(wanted.from), float64(wanted.to), wanted.zone, found.decimals); prices != nil {
		figures = prices
	}
	closeBefore := found.previous
	if before, is := found.previous.(float64); is {
		closeBefore = rounded(before, found.decimals)
	}
	said := &pyjson.Object{}
	for key, value := range regime.All() {
		list, isList := value.([]any)
		names, isNames := value.([]string)
		if key != "labels" && value != nil && !(isList && len(list) == 0) && !(isNames && len(names) == 0) {
			said.Set(key, value)
		}
	}
	figures.Set("previous_close", closeBefore).
		Set("levels", dayview.Levels(found.series, float64(wanted.engineBegin), float64(wanted.from), float64(regimes.USOpen(wanted.day)), wanted.zone, found.decimals)).
		Set("regime", said)
	swings := dayview.Swings(found.series, float64(wanted.from), float64(wanted.to), wanted.zone, found.decimals)
	var trades []*pyjson.Object
	asks, _ := or(request.Get("trades"), []any{}).([]any)
	for _, one := range asks {
		trade, is := one.(*pyjson.Object)
		if !is {
			return nil, &crash{refused("A trade is an object")}
		}
		trades = append(trades, trade)
	}
	length := barSeconds(found.chart)
	opens := make([]int64, len(inside))
	for i, bar := range inside {
		opens[i] = bar.OpenTime
	}
	step := dayview.StepFor(opens, wanted.rows, length)
	var coarser []int
	for _, candidate := range dayview.Steps {
		if candidate > max(step, length) && (length == 0 || candidate > length) {
			coarser = append(coarser, candidate)
		}
	}
	name := "Prices alone"
	if found.program != nil {
		name = pytext.Str(or(found.program.Name, "Its script"))
	}
	// As the pages say them: a minute's bars are "1 min", others the engine's word (45S, R60, 60).
	barsSaid := found.chart.Label()
	if _, err := strconv.ParseUint(barsSaid, 10, 64); err == nil {
		barsSaid += " min"
	}
	var scripted any
	ruled := &pyjson.Object{}
	var milliseconds any
	warnings, runtime := []any{}, any([]any{})
	if found.program != nil {
		scripted = name
		for _, one := range found.program.Alerts {
			ruled.Set(one.Title, string(one.Action))
		}
	}
	if found.day != nil {
		warnings, runtime = texts(found.day.Warnings), or(found.day.RuntimeWarnings, []any{})
		milliseconds = pyjson.OrNull(found.day.Milliseconds)
	}

	var rows []dayview.Row
	build := func(cut dayview.Cut) *pyjson.Object {
		used := step
		if cut.Coarser > 0 && len(coarser) > 0 {
			used = coarser[min(cut.Coarser, len(coarser))-1]
		}
		kept := tabulated
		if cut.Plots >= 0 {
			kept = head(tabulated, cut.Plots)
		}
		keptValues := &pyjson.Object{}
		for _, plot := range kept {
			keptValues.Set(plot, all.Get(plot))
		}
		rows = dayview.Gather(inside, keptValues, used)
		rowOf := make(map[int]int, len(inside))
		for number, row := range rows {
			for i := row.First; i <= row.Last; i++ {
				rowOf[i] = number
			}
		}
		closes := make(map[int64]int, len(inside))
		for i, bar := range inside {
			closes[bar.CloseTime] = i
		}
		byRow := map[int][]string{}
		for _, alert := range alerts {
			if at, there := closes[alert.At]; there {
				byRow[rowOf[at]] = append(byRow[rowOf[at]], pytext.Str(alert.Title))
			}
		}
		tradesByRow, tradeLines := dayview.Trades(trades, rows)
		seconds := used < 60
		if used == 0 {
			seconds = length == 0 || length < 60
		}
		columns, text := dayview.Table(rows, kept, byRow, tradesByRow, wanted.zone, found.decimals, seconds)
		part := func(list []any, most int) []any {
			if most < 0 {
				return list
			}
			return head(list, most)
		}
		var alertsOfRule any
		if ruled.Len() > 0 {
			alertsOfRule = ruled
		}
		view := pyjson.Obj(
			"ok", true,
			"view", pyjson.Obj(
				"script", scripted, "asset", assetName, "side", string(found.side), "bars", barsSaid, "day", wanted.day.String(),
				"timezone", wanted.zone.String(), "from", wanted.said(wanted.from), "to", wanted.said(wanted.to),
				"engine_day", pyjson.Obj("from", iso(wanted.engineBegin), "to", iso(wanted.engineEnd), "history_days", wanted.history),
				"bars_shown", len(inside), "a_row", dayview.StepSaid(used), "rows", len(rows), "alerts", alertsOfRule,
			),
			"day", figures.Clone().Set("swings", part(swings, cut.Swings)),
			"plots", listedFigures, "plots_total", all.Len(), "tabulated", texts(kept),
			"alerts", pyjson.Obj("by_title", byTitle, "listed", part(listed, cut.Listed), "listed_of", len(listed)),
			"trades", tradeLines,
		)
		if pyjson.Truthy(request.Get("signals_by_fate")) {
			view.Set("signals", pyjson.Obj("by_fate", request.Get("signals_by_fate"), "not_traded", part(refusedSignals, cut.Listed)))
		}
		view.Set("table", pyjson.Obj("columns", texts(columns), "csv", text)).Set("cut", cut.Said()).
			Set("warnings", warnings).Set("runtime_warnings", runtime).Set("milliseconds", milliseconds)
		return view
	}
	var failed error
	answer := dayview.Fit(build, viewCharacters, func(made *pyjson.Object) int {
		written, err := pyjson.Marshal(made, pyjson.Style{Compact: true, Unicode: true})
		if err != nil {
			failed = &crash{err}
		}
		return pytext.Len(string(written))
	})
	if failed != nil {
		return nil, failed
	}
	if pyjson.Truthy(given(request, "picture", true)) {
		if err := draw(answer, wanted, found, inside, all, head(tabulated, picture.MostPlots), alerts, assetName, name, barsSaid); err != nil {
			return nil, &crash{err}
		}
	}
	return answer, nil
}

// draw adds the picture of the view to its answer.
func draw(answer *pyjson.Object, wanted *viewed, found *ran, inside []bars.Candle, all *pyjson.Object, drawn []string,
	alerts []picture.Alert, assetName, name, barsSaid string) error {
	if found.program == nil {
		name = "Prices"
	}
	view := answer.In("view")
	title := name + " · " + assetName + " " + string(found.side) + " · " + barsSaid + " · " +
		wanted.day.Format("Mon 02 Jan 2006") + ", " + view.Text("from") + "-" + view.Text("to")
	plots := make([]picture.Plot, len(drawn))
	for i, plot := range drawn {
		plots[i] = picture.Plot{Name: plot, Values: all.List(plot)}
	}
	moment := func(value any) *float64 {
		at, is := dayview.Epoch(value)
		if !is {
			return nil
		}
		at *= 1000
		return &at
	}
	var marked []picture.Trade
	for _, line := range answer.Objects("trades") {
		marked = append(marked, picture.Trade{
			ID: line.Get("id"), Direction: line.Get("direction"), Result: line.Get("result_percent"),
			AssetIn: line.Get("asset_in"), AssetOut: line.Get("asset_out"), In: moment(line.Get("in")), Out: moment(line.Get("out")),
		})
	}
	png, err := picture.Draw(picture.Chart{
		Bars: inside, Plots: plots, Begin: wanted.from * 1000, End: wanted.to * 1000, Zone: wanted.zone, Title: title,
		Alerts: alerts, Trades: marked, Decimals: found.decimals,
	})
	if err != nil {
		return err
	}
	answer.Set("picture", pyjson.Obj("png", base64.StdEncoding.EncodeToString(png), "width", picture.Width,
		"height", picture.Height, "plots", texts(drawn), "title", title))
	return nil
}
