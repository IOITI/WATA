package study

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	day            = 86_400 // seconds
	mostRunBars    = 50_000
	usualPoints    = 300
	mostPoints     = 2000
	mostPlots      = 20
	mostAlerts     = 500
	mostSignals    = 500
	mostWarmupDays = 30
)

// iso is a moment (in seconds) as the trader reads it: UTC, whole seconds.
func iso(moment int64) string { return time.Unix(moment, 0).UTC().Format(pytime.Zulu) }

// days are those a request names, "from" and "to".
func days(request *pyjson.Object) (first, last pytime.Date, err error) {
	read := func(value any) (pytime.Date, bool) {
		text, is := value.(string)
		if !is {
			return pytime.Date{}, false
		}
		date, err := pytime.ParseDate(text)
		return date, err == nil
	}
	first, firstRead := read(request.Get("from"))
	last, lastRead := read(or(request.Get("to"), request.Get("from")))
	if !firstRead || !lastRead {
		return first, last, refused(`The days are "from" and "to", YYYY-MM-DD`)
	}
	if last.Before(first) || last.Sub(first) >= mostStudyDays {
		return first, last, refuse("A study covers 1 to %d days", mostStudyDays)
	}
	return first, last, nil
}

// periodOf is from the local midnight of the first day to that after the last, in a zone.
func periodOf(request *pyjson.Object, first, last pytime.Date) (replay.Span, error) {
	zone, err := zoneOf(pytext.Str(or(request.Get("timezone"), "Europe/Paris")))
	if err != nil {
		return replay.Span{}, err
	}
	start, _ := recorded.Bounds(first, zone)
	_, end := recorded.Bounds(last, zone)
	return replay.Span{Start: start, End: end}, nil
}

// restartMinute reads a restart time, HH:MM, as the replay does.
func restartMinute(restart any) (int, error) {
	text, is := restart.(string)
	if !is {
		return 0, &crash{refuse("'%s' object is not subscriptable", pyjson.TypeName(restart))}
	}
	part := func(from, to int) (int, error) {
		piece := pytext.Head(text, to)
		piece = piece[len(pytext.Head(piece, from)):]
		number, err := strconv.Atoi(pytext.Strip(piece))
		if err != nil {
			return 0, refuse("invalid literal for int() with base 10: %s", pytext.Repr(piece))
		}
		return number, nil
	}
	hours, err := part(0, 2)
	if err != nil {
		return 0, err
	}
	minutes, err := part(3, 5)
	if err != nil {
		return 0, err
	}
	return hours*60 + minutes, nil
}

// engineDays are the days of the engine that cover a stretch of time.
func engineDays(of replay.Span, restart int) ([]replay.Span, error) {
	if hour := pynum.FloorDivInt(int64(restart), 60); hour < 0 || hour > 23 {
		return nil, refused("hour must be in 0..23")
	}
	return replay.EngineDays(of, restart), nil
}

// session is a runner started for a program over recorded days; close it.
type session struct {
	*replay.Session
	prices *kept
}

func (s *session) Close() {
	s.Stop()
	s.prices.Close()
}

// replayOf opens the prices of a program's asset and starts a runner for it.
func (s *Study) replayOf(ctx context.Context, program *pine.Program, options replay.Options) (*session, error) {
	command := s.Command
	var err error
	if command == nil {
		if command, err = replay.Command(s.Node, s.Runner, s.Memory); err != nil {
			return nil, err
		}
	}
	options.Command, options.Timeout, options.Log = command, s.Timeout, s.Log
	prices, err := s.open(program.Asset.Provider)
	if err != nil {
		return nil, err
	}
	replayed, err := replay.New(program, prices, options)
	if err != nil {
		prices.Close()
		return nil, err
	}
	made := &session{replayed, prices}
	if err := made.Start(ctx); err != nil {
		made.Close()
		return nil, err
	}
	return made, nil
}

// wholeWithin reads a whole number of a request, between two.
func wholeWithin(value any, low, high int, what string) (int, error) {
	number, whole := pyjson.Whole(value)
	if !whole || number < int64(low) || number > int64(high) {
		return 0, refuse("%s is %d to %d", what, low, high)
	}
	return int(number), nil
}

// summary says what a plot's values were.
func summary(values []any) *pyjson.Object {
	var numbers []any
	var figures []float64
	var first, last any
	given := 0
	for _, value := range values {
		if value == nil {
			continue
		}
		if given == 0 {
			first = value
		}
		last = value
		given++
		if x, is := pyjson.Number(value); is && !math.IsNaN(x) && !math.IsInf(x, 0) {
			numbers, figures = append(numbers, value), append(figures, x)
		}
	}
	var missing, least, most, mean any
	if len(values) > 0 {
		missing = pynum.Round(1-float64(given)/float64(len(values)), 4)
	}
	if len(numbers) > 0 {
		low, high := 0, 0
		for i, x := range figures {
			if x < figures[low] {
				low = i
			}
			if x > figures[high] {
				high = i
			}
		}
		least, most, mean = numbers[low], numbers[high], pynum.Sum(figures)/float64(len(figures))
	}
	return pyjson.Obj("bars", len(values), "na_share", missing, "min", least, "max", most, "mean", mean, "first", first, "last", last)
}

// sampled are so many points of a plot at most, evenly spaced, the last one among them.
func sampled(times []int64, values []any, points int) []any {
	picked := []any{}
	if len(times) == 0 {
		return picked
	}
	step := max(1, (len(times)+points-1)/points)
	at := func(i int) { picked = append(picked, []any{iso(times[i] / 1000), values[i]}) }
	last := 0
	for i := 0; i < len(times); i += step {
		at(i)
		last = i
	}
	if last != len(times)-1 {
		at(len(times) - 1)
	}
	return picked
}

// series are the times and the plots of a day run in detail.
func seriesOf(ran *replay.Day) (times []int64, plots *pyjson.Object) {
	plots = &pyjson.Object{}
	if ran.Series == nil {
		return nil, plots
	}
	for _, at := range ran.Series.List("times") {
		moment, _ := pyjson.Real(at)
		times = append(times, int64(moment))
	}
	if found := ran.Series.In("plots"); found != nil {
		plots = found
	}
	return times, plots
}

func (s *Study) run(ctx context.Context, request *pyjson.Object) (*pyjson.Object, error) {
	program, err := s.studied(request)
	if err != nil {
		return nil, err
	}
	first, last, err := days(request)
	if err != nil {
		return nil, err
	}
	warmup, err := wholeWithin(given(request, "warmup_days", 1), 0, mostWarmupDays, "warmup_days")
	if err != nil {
		return nil, err
	}
	points, err := wholeWithin(given(request, "points", usualPoints), 2, mostPoints, "points")
	if err != nil {
		return nil, err
	}
	period, err := periodOf(request, first, last)
	if err != nil {
		return nil, err
	}
	if program.Bars.Kind == pine.TimeBars {
		if seconds, _ := pine.TimeframeSeconds(program.Bars.Timeframe); (period.End-period.Start+int64(warmup)*day)/int64(seconds) > mostRunBars {
			return nil, refuse("More than %d bars: fewer days, fewer days of warm-up, or longer bars", mostRunBars)
		}
	}
	replayed, err := s.replayOf(ctx, program, replay.Options{HistoryDays: warmup})
	if err != nil {
		return nil, err
	}
	defer replayed.Close()
	ran, err := replayed.Study(ctx, period, nil)
	if err != nil {
		return nil, err
	}

	times, series := seriesOf(ran)
	var inside []int
	studied := []int64{}
	for i, moment := range times {
		if moment >= period.Start*1000 {
			inside, studied = append(inside, i), append(studied, moment)
		}
	}
	wanted := or(request.Get("plots"), []any{})
	plots := &pyjson.Object{}
	for title := range series.Keys() {
		if pyjson.Truthy(wanted) && !contains(wanted, title) {
			continue
		}
		if plots.Len() >= mostPlots {
			break
		}
		values := series.List(title)
		of := make([]any, len(inside))
		for i, place := range inside {
			of[i] = values[place]
		}
		plots.Set(title, summary(of).Set("points", sampled(studied, of, points)))
	}
	titles := or(request.Get("alert_titles"), []any{})
	byTitle, listed := &pyjson.Object{}, []any{}
	for _, alert := range ran.Alerts {
		title, kind := alert.Kept.Get("title"), alert.Kept.Get("type")
		name := pytext.Str(or(title, kind))
		count, _ := pyjson.Whole(byTitle.Get(name))
		byTitle.Set(name, count+1)
		if text, is := title.(string); !pyjson.Truthy(titles) || is && contains(titles, text) {
			listed = append(listed, pyjson.Obj(
				"bar_time", iso(alert.Bar.OpenTime/1000), "closed_at", iso(alert.Bar.CloseTime/1000),
				"type", kind, "title", title, "message", alert.Kept.Get("message")))
		}
	}
	most := mostAlerts
	if asked, whole := pyjson.Whole(given(request, "max_alerts", mostAlerts)); whole {
		most = max(0, int(min(asked, mostAlerts)))
	}
	return pyjson.Obj(
		"ok", true, "rule", pyjson.Obj("name", program.Name, "asset", program.Asset.String(), "side", string(program.Side),
			"bars", given(request, "bars", "1")),
		"from", first.String(), "to", last.String(), "bars", len(studied), "warmup_bars", len(times)-len(studied),
		"milliseconds", pyjson.OrNull(ran.Milliseconds), "plots", plots, "alerts_by_title", byTitle,
		"alerts", listed[:min(most, len(listed))], "alerts_listed_of", len(listed), "alerts_total", len(ran.Alerts),
		"warnings", texts(ran.Warnings), "runtime_warnings", or(ran.RuntimeWarnings, []any{}),
	), nil
}

func texts(list []string) []any {
	made := make([]any, len(list))
	for i, one := range list {
		made[i] = one
	}
	return made
}

// added is the warnings with those of a day they do not hold yet.
func added(warnings, more []string) []string {
	before := len(warnings)
	for _, warning := range more {
		if !slices.Contains(warnings[:before], warning) {
			warnings = append(warnings, warning)
		}
	}
	return warnings
}

// restartOf is the restart time asked, or the engine's.
func (s *Study) restartOf(request *pyjson.Object) any {
	return or(request.Get("restart_time"), s.Engine.RestartTime)
}

// historyOf are the days of history a request gives of its own, the engine's otherwise.
func (s *Study) historyOf(request *pyjson.Object) (int, error) {
	own, err := pine.CheckHistoryDays(request.Get("history_days"))
	if err != nil || own == nil {
		return s.Engine.HistoryDays, err
	}
	return *own, nil
}

func (s *Study) signals(ctx context.Context, request *pyjson.Object) (*pyjson.Object, error) {
	program, err := s.studied(request)
	if err != nil {
		return nil, err
	}
	first, last, err := days(request)
	if err != nil {
		return nil, err
	}
	history, err := s.historyOf(request)
	if err != nil {
		return nil, err
	}
	restart := s.restartOf(request)
	period, err := periodOf(request, first, last)
	if err != nil {
		return nil, err
	}
	minute, err := restartMinute(restart)
	if err != nil {
		return nil, err
	}
	replayed, err := s.replayOf(ctx, program, replay.Options{HistoryDays: history, Kept: s.Cache})
	if err != nil {
		return nil, err
	}
	defer replayed.Close()
	spans, err := engineDays(period, minute)
	if err != nil {
		return nil, err
	}
	listed, found, warnings, byAction := []any{}, []any{}, []string{}, &pyjson.Object{}
	total := 0
	for _, span := range spans {
		ran, err := replayed.Run(ctx, span, &period)
		if err != nil {
			return nil, err
		}
		warnings = added(warnings, ran.Warnings)
		raised := 0
		for _, alert := range ran.Alerts {
			candidate := alert.Candidate
			if candidate == nil || candidate.Action == "" {
				continue
			}
			raised++
			action := string(candidate.Action)
			count, _ := pyjson.Whole(byAction.Get(action))
			byAction.Set(action, count+1)
			if total++; len(found) < mostSignals {
				found = append(found, pyjson.Obj(
					"bar_time", iso(alert.Bar.OpenTime/1000), "closed_at", iso(alert.Bar.CloseTime/1000),
					"action", action, "confidence", pyjson.OrNull(candidate.Confidence), "title", alert.Kept.Get("title")))
			}
		}
		listed = append(listed, pyjson.Obj("from", iso(span.Start), "to", iso(span.End), "bars", len(ran.Bars),
			"alerts", len(ran.Alerts), "signals", raised,
			// The runner's time for the whole day: about what each of its bars costs the engine at its end.
			"milliseconds", pyjson.OrNull(ran.Milliseconds)))
	}
	mapped := &pyjson.Object{}
	for _, one := range program.Alerts {
		mapped.Set(one.Title, string(one.Action))
	}
	windows, readBack := replayed.Runs()
	return pyjson.Obj(
		"ok", true, "rule", pyjson.Obj("name", program.Name, "asset", program.Asset.String(), "indice", program.Indice, "alerts", mapped),
		"engine", pyjson.Obj("history_days", history, "restart_time", restart),
		"from", first.String(), "to", last.String(), "days", listed, "signals_by_action", byAction,
		"signals", found, "signals_total", total, "warnings", texts(warnings),
		"windows_run", windows, "windows_read_back", readBack,
	), nil
}
