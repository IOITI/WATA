package study

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

const (
	ruleDays = 2
	// How far back the engine's days are looked for, when none are asked.
	lookBack = 12 // days
	// What an engine day must hold to be tested: about eight hours of ten-second quotes.
	leastRows = 3000
	// The bars a run is ended at: a script whose run continues cannot repaint but for its series, a few say it.
	checkpointsWhole     = 40
	checkpointsContinued = 4
	// Kept of the study's time limit for what follows the runs.
	margin     = 10 * time.Second
	usualAsset = "capital/US100"
	usualBars  = "1"
	// What is said at most: the first differences, the warnings.
	mostDifferences = 10
	mostWarnings    = 10
)

// ruleOf is the rule a run test runs, and what it is run with: a rule as it runs (its own pins and settings), a saved
// version with today's libraries, or a source not saved yet. Every alert counts, read as a message.
func (s *Study) ruleOf(request *pyjson.Object) (*pine.Program, *pyjson.Object, error) {
	if named := request.Get("rule"); pyjson.Truthy(named) {
		id, is := named.(string)
		if !is {
			return nil, nil, refuse("No rule %s", pytext.ReprOf(named))
		}
		stored, err := pine.NewRules(s.Scripts).Rule(id)
		if err != nil {
			return nil, nil, err
		}
		rule := stored
		rule.ID, rule.Alerts, rule.AlertCalls = replay.RuleID, nil, pine.Message
		program, err := s.program(rule)
		if err != nil {
			return nil, nil, err
		}
		inputs := &pyjson.Object{}
		for _, input := range stored.Inputs {
			inputs.Set(input.ID, input.Value)
		}
		return program, pyjson.Obj("rule", stored.ID, "asset", stored.Asset.String(), "side", string(stored.Side),
			"bars", stored.Kept.Get("bars"), "inputs", inputs, "history_days", stored.Kept.Get("history_days")), nil
	}
	asked := request.Clone()
	asked.Set("asset", or(request.Get("asset"), usualAsset)).Set("bars", or(request.Get("bars"), usualBars))
	asked.Set("alerts", &pyjson.Object{}).Set("alert_calls", string(pine.Message))
	program, err := s.studied(asked)
	if err != nil {
		return nil, nil, err
	}
	history, err := pine.CheckHistoryDays(request.Get("history_days"))
	if err != nil {
		return nil, nil, err
	}
	return program, pyjson.Obj("rule", nil, "asset", asked.Get("asset"), "side", string(program.Side), "bars", program.Bars.Object(),
		"inputs", or(request.Get("inputs"), &pyjson.Object{}), "history_days", pyjson.OrNull(history)), nil
}

// avoided says whether an engine day touches one of the periods not to test on (the research lock box), each given by its
// first and last day, the last one open when it is not said.
func avoided(day replay.Span, avoid []any) bool {
	touched := [2]pytime.Date{pytime.DateOf(time.Unix(day.Start, 0).UTC()), pytime.DateOf(time.Unix(day.End-1, 0).UTC())}
	date := func(value any) (pytime.Date, bool) {
		text, is := value.(string)
		found, err := pytime.ParseDate(text)
		return found, is && err == nil
	}
	for _, one := range avoid {
		entry, _ := one.([]any)
		if len(entry) < 2 {
			continue
		}
		first, firstRead := date(entry[0])
		last, lastRead := pytime.NewDate(9999, 12, 31), true
		if pyjson.Truthy(entry[1]) {
			last, lastRead = date(entry[1])
		}
		if !firstRead || !lastRead {
			continue
		}
		for _, one := range touched {
			if !one.Before(first) && !one.After(last) {
				return true
			}
		}
	}
	return false
}

// testDay is an engine day of a test, with the period its alerts count in.
type testDay struct{ day, period replay.Span }

// ruleDaysOf are the engine's days a test runs: those asked, or the newest that ended on a weekday's session (Tuesday to
// Friday), outside the days to avoid, with the asset's quotes for most of the day.
func (s *Study) ruleDaysOf(ctx context.Context, request *pyjson.Object, program *pine.Program, prices replay.Prices, minute int) ([]testDay, error) {
	if pyjson.Truthy(request.Get("from")) {
		first, last, err := days(request)
		if err != nil {
			return nil, err
		}
		period, err := periodOf(request, first, last)
		if err != nil {
			return nil, err
		}
		spans, err := engineDays(period, minute)
		if err != nil {
			return nil, err
		}
		found := make([]testDay, len(spans))
		for i, span := range spans {
			found[i] = testDay{span, period}
		}
		return found, nil
	}
	now := time.Now().Unix()
	spans, err := engineDays(replay.Span{Start: now - lookBack*day, End: now}, minute)
	if err != nil {
		return nil, err
	}
	wanted := float64(ruleDays)
	if days := request.Get("days"); pyjson.Truthy(days) {
		asked, is := pyjson.Real(days)
		if !is {
			return nil, &crash{refuse("'>=' not supported between instances of 'int' and '%s'", pyjson.TypeName(days))}
		}
		wanted = asked
	}
	avoid, _ := request.Get("avoid").([]any)
	var chosen []testDay
	for _, span := range slices.Backward(spans) {
		if span.End > now {
			continue
		}
		if weekday := time.Unix(span.End, 0).UTC().Weekday(); weekday < time.Tuesday || weekday > time.Friday || avoided(span, avoid) {
			continue
		}
		recorded, err := prices.Bars(ctx, program.Asset.Provider, program.Asset.Key, span.Start, span.End)
		if err != nil {
			return nil, err
		}
		if recorded.Len() >= leastRows {
			chosen = append(chosen, testDay{span, span})
		}
		if float64(len(chosen)) >= wanted {
			break
		}
	}
	slices.Reverse(chosen)
	return chosen, nil
}

// alertsOf are a day's alerts, each with the confidence its rule would read in it.
func alertsOf(ran *replay.Day) []rulecheck.Alert {
	found := make([]rulecheck.Alert, len(ran.Alerts))
	for i, one := range ran.Alerts {
		found[i] = rulecheck.Alert{
			Open: one.Bar.OpenTime, Close: one.Bar.CloseTime,
			ID: one.Kept.Get("id"), Title: one.Kept.Get("title"), Type: one.Kept.Get("type"), Message: one.Kept.Get("message"),
		}
		if one.Candidate != nil {
			found[i].Confidence = one.Candidate.Confidence
		}
	}
	return found
}

// valuesAt are each plot's values at a bar, by when it opened, of a run in detail.
func valuesAt(times []int64, plots *pyjson.Object, open int64) map[string]any {
	found := map[string]any{}
	at := slices.Index(times, open)
	if at < 0 {
		return found
	}
	for title := range plots.Keys() {
		if values := plots.List(title); at < len(values) {
			found[title] = values[at]
		}
	}
	return found
}

// window runs an engine day of a test, in detail or not.
func window(ctx context.Context, replayed *session, of testDay, end int64, detail bool) (*replay.Day, error) {
	span := replay.Span{Start: of.day.Start, End: end}
	if detail {
		return replayed.Study(ctx, span, &of.period)
	}
	return replayed.Run(ctx, span, &of.period)
}

// judged is what a test reads of the static check.
type judged struct {
	whole, drawn bool
	candidates   map[string]bool // the titles of the events the script only draws
}

func (s *Study) rule(ctx context.Context, request *pyjson.Object) (*pyjson.Object, error) {
	started := time.Now()
	deadline := started.Add(max(15*time.Second, s.Timeout-margin))
	program, settings, err := s.ruleOf(request)
	if err != nil {
		return nil, err
	}
	libraries := make([]rulecheck.Library, len(program.Libraries))
	for i, pin := range program.Libraries {
		libraries[i] = rulecheck.Library{ID: pin.ID, Name: pin.Name, Version: pin.Version, Source: program.LibrarySources[i]}
	}
	rules, read, err := s.checkerAnswers(ctx, program.Source, libraries, true)
	if err != nil {
		return nil, err
	}
	if read == nil {
		return nil, refused("The checker is not there: Node 24 and check.mjs (npm run build:checker)")
	}
	if rules == nil {
		rules = []any{}
	}
	check := read.Check
	static := pyjson.Obj("check", check, "tradingview_rules", rules)
	report := func(tested *rulecheck.Tested) *pyjson.Object {
		findings, verdict := rulecheck.Combined(check, tested)
		var made any
		if tested != nil {
			made = tested.Object()
		}
		return pyjson.Obj("ok", true, "format", rulecheck.Format, "static", static, "tested", made, "findings", findings, "verdict", verdict)
	}
	for _, finding := range check.Objects("findings") {
		if id := finding.Text("id"); finding.Text("level") == "blocks" && (id == "version" || id == "library" || id == "library-missing") {
			return report(nil), nil
		}
	}

	history := s.Engine.HistoryDays
	if own, whole := pyjson.Whole(settings.Get("history_days")); whole {
		history = int(own)
	}
	settings.Set("history_days", history)
	minute, err := restartMinute(s.restartOf(request))
	if err != nil {
		return nil, err
	}
	of := judged{
		whole: check.Get("wholeBecause") != nil,
		// A script with no alert of its own is judged on the events it draws: what it would raise once they are added.
		drawn:      !pyjson.Truthy(check.Get("alerts")) && !pyjson.Truthy(check.Get("alertCalls")),
		candidates: map[string]bool{},
	}
	for _, candidate := range check.Objects("candidates") {
		of.candidates[candidate.Text("title")] = true
	}
	tested := &rulecheck.Tested{Settings: settings}
	err = s.test(ctx, request, program, read.Probe, of, history, minute, deadline, tested)
	var failed *runner.Failed
	if errors.As(err, &failed) {
		tested.Failure = &rulecheck.Failure{Message: failed.Said.Get("message"), File: failed.Said.Get("file"), Line: failed.Said.Get("line")}
	} else if err != nil {
		return nil, err
	}
	seconds := pynum.Round(time.Since(started).Seconds(), 1)
	tested.Seconds = &seconds
	return report(tested), nil
}

// test runs the days, and ends a run at chosen bars of each.
func (s *Study) test(ctx context.Context, request *pyjson.Object, program *pine.Program, probe any, of judged, history, minute int,
	deadline time.Time, tested *rulecheck.Tested) error {
	replayed, err := s.replayOf(ctx, program, replay.Options{HistoryDays: history, Messages: true})
	if err != nil {
		return err
	}
	defer replayed.Close()
	spans, err := s.ruleDaysOf(ctx, request, program, replayed.prices, minute)
	if err != nil {
		return err
	}
	each := checkpointsContinued
	if of.whole {
		each = checkpointsWhole
	}
	each = max(2, each/max(1, len(spans)))
	// Where live may alert: only a script run whole at each new bar can alert otherwise there.
	var live map[int64]map[int64]bool
	if text, is := probe.(string); is && text != "" && of.whole {
		if live, err = liveBars(ctx, replayed, program, text, spans, of); err != nil {
			return err
		}
	}
	checked := &tested.Checkpoints
	for _, bars := range live {
		checked.Probed += len(bars)
	}
	var run []rulecheck.Day
	var ends []int64
	var seen []string // the plots, in their order
	empty, differ := map[string]bool{}, map[string]bool{}
	var drawn []string // the candidates marked, in their order
	marked := map[string]int{}
	for _, one := range spans {
		ran, err := window(ctx, replayed, one, one.day.End, true)
		if err != nil {
			return err
		}
		pairs := alertsOf(ran)
		var opens []int64
		own := map[int64]bool{}
		var closes []int64
		for _, bar := range ran.Bars {
			if one.period.Start*1000 <= bar.OpenTime && bar.OpenTime < one.period.End*1000 &&
				one.day.Start*1000 < bar.CloseTime && bar.CloseTime <= one.day.End*1000 {
				opens, closes, own[bar.OpenTime] = append(opens, bar.OpenTime), append(closes, bar.CloseTime), true
			}
		}
		if len(opens) == 0 {
			// An engine day the days asked only touch, with no bar of theirs.
			continue
		}
		ends = append(ends, one.day.End)
		run = append(run, rulecheck.Day{Bars: opens, Alerts: pairs})
		tested.Days = append(tested.Days, rulecheck.Run{
			From: iso(one.day.Start), To: iso(one.day.End), Bars: len(opens), Alerts: len(pairs), Milliseconds: ran.Milliseconds,
		})
		times, plots := seriesOf(ran)
		// The day's own bars: those of its history are the day before's, counted with it.
		var inside []int
		for i, moment := range times {
			if own[moment] {
				inside = append(inside, i)
			}
		}
		for title := range plots.Keys() {
			values := plots.List(title)
			studied := make([]any, len(inside))
			na := true
			for i, place := range inside {
				studied[i] = values[place]
				na = na && studied[i] == nil
			}
			if _, is := empty[title]; !is {
				seen, empty[title] = append(seen, title), true
			}
			empty[title] = empty[title] && na
			if of.candidates[title] {
				if _, is := marked[title]; !is {
					drawn = append(drawn, title)
				}
				marked[title] += rulecheck.Marked(studied...)
			}
		}
		for _, warning := range ran.RuntimeWarnings {
			object, _ := warning.(*pyjson.Object)
			if message := object.Get("message"); pyjson.Truthy(message) && len(tested.Warnings) < mostWarnings {
				tested.Warnings = append(tested.Warnings, message)
			}
		}
		alerted := map[int64]bool{}
		closedAlerted := map[int64]bool{}
		for _, alert := range pairs {
			alerted[alert.Open], closedAlerted[alert.Close] = true, true
		}
		plan := rulecheck.Plan(opens, alerted, live[one.day.End], each)
		checked.Planned += len(plan)
		for _, index := range plan {
			if time.Now().After(deadline) {
				checked.Stopped = true
				break
			}
			open, closed := opens[index], closes[index]
			prefix, err := window(ctx, replayed, one, pynum.FloorDivInt(closed, 1000), of.drawn)
			if err != nil {
				return err
			}
			// A range bar cut by a pause is made only when the next quote comes: a run ending at its close lacks it.
			if !hasBar(prefix, open) {
				checked.Skipped++
				continue
			}
			checked.Run++
			ended := alertsOf(prefix)
			compared := rulecheck.CompareAt(pairs, ended, closed)
			raised := closedAlerted[closed]
			for _, alert := range ended {
				raised = raised || alert.Close == closed
			}
			checked.LiveTitles = mergeTitles(checked.LiveTitles, compared.LiveOnly)
			var sentences []string
			for _, entry := range compared.LiveOnly {
				sentences = append(sentences, rulecheck.Said(entry, true))
			}
			for _, entry := range compared.BacktestOnly {
				sentences = append(sentences, rulecheck.Said(entry, false))
			}
			if of.drawn {
				// The events it draws, as the alerts it would have once they are added.
				prefixTimes, prefixPlots := seriesOf(prefix)
				mine, theirs := valuesAt(prefixTimes, prefixPlots, open), valuesAt(times, plots, open)
				for _, title := range slices.Sorted(maps.Keys(mine)) {
					other, there := theirs[title]
					if !there {
						continue
					}
					if !of.candidates[title] {
						if !pyjson.Equal(mine[title], other) {
							differ[title] = true
						}
						continue
					}
					drawnLive, drawnBacktest := rulecheck.Marked(mine[title]), rulecheck.Marked(other)
					raised = raised || drawnLive+drawnBacktest > 0
					if drawnLive != drawnBacktest {
						where := "in the backtest"
						if drawnLive > 0 {
							where = "live"
						}
						sentences = append(sentences, "the event “"+title+"” at "+rulecheck.Moment(open)+" drawn only "+where)
					}
				}
			}
			if raised {
				checked.WithAlerts++
			}
			if len(sentences) > 0 && len(checked.AtTheBar) < mostDifferences {
				checked.AtTheBar = append(checked.AtTheBar, rulecheck.Checkpoint{Bar: iso(open / 1000), Said: strings.Join(sentences, "; ")})
			}
			if count := len(compared.Earlier); count > 0 && len(checked.Earlier) < mostDifferences {
				first := compared.Earlier[0]
				what := first.Title
				if !pyjson.Truthy(what) {
					what = first.Call
				}
				checked.Earlier = append(checked.Earlier, rulecheck.Checkpoint{
					Bar: iso(open / 1000), Count: count,
					Said: "Ended at " + rulecheck.Moment(open) + ", a run gave " + rulecheck.Plural(count, "alert") +
						" otherwise at the bars before, the first “" + pytext.Str(what) + "” at " + rulecheck.Moment(first.Bar),
				})
			}
		}
	}
	checked.PlotsDiffer = head(slices.Sorted(maps.Keys(differ)), mostDifferences)
	tested.Alerts = rulecheck.Stats(run)
	tested.SameBar = head(rulecheck.SameBar(run), 5)
	for _, title := range drawn {
		tested.Candidates = append(tested.Candidates, rulecheck.Candidate{Title: title, Marked: marked[title]})
	}
	var missing []string
	for _, title := range seen {
		if empty[title] {
			missing = append(missing, title)
		}
	}
	slices.Sort(missing)
	tested.NaPlots = head(missing, mostDifferences)
	tested.Spoken = rulecheck.SpokenDays(ends)
	return historyTest(ctx, replayed, spans, ends, run, history, deadline, tested)
}

// historyTest runs the same days with one more day of history: the same alerts, from an earlier start.
func historyTest(ctx context.Context, replayed *session, spans []testDay, ends []int64, run []rulecheck.Day, history int,
	deadline time.Time, tested *rulecheck.Tested) error {
	if len(spans) == 0 || !time.Now().Before(deadline) {
		return nil
	}
	replayed.HistoryDays = history + 1
	ours, theirs := map[rulecheck.Key]bool{}, map[rulecheck.Key]bool{}
	for _, day := range run {
		for _, alert := range day.Alerts {
			ours[alert.KeyAt(alert.Open)] = true
		}
	}
	for _, one := range spans {
		if !slices.Contains(ends, one.day.End) {
			continue
		}
		ran, err := window(ctx, replayed, one, one.day.End, false)
		if err != nil {
			return err
		}
		for _, alert := range alertsOf(ran) {
			theirs[alert.KeyAt(alert.Open)] = true
		}
	}
	tested.History = &rulecheck.History{
		Days: history + 1, Compared: len(ours),
		Differing: len(rulecheck.Without(ours, theirs)) + len(rulecheck.Without(theirs, ours)),
	}
	return nil
}

func head[T any](items []T, most int) []T { return items[:min(len(items), most)] }

func hasBar(ran *replay.Day, open int64) bool {
	for _, bar := range ran.Bars {
		if bar.OpenTime == open {
			return true
		}
	}
	return false
}

// mergeTitles adds the titles only live raised at a checkpoint that are not listed yet, in order among themselves.
func mergeTitles(titles []string, liveOnly []rulecheck.Key) []string {
	var more []string
	for _, entry := range liveOnly {
		if name := pytext.Str(entry.Title); pyjson.Truthy(entry.Title) && !slices.Contains(titles, name) && !slices.Contains(more, name) {
			more = append(more, name)
		}
	}
	slices.Sort(more)
	return append(titles, more...)
}

// liveBars are where live may alert, by engine day (its end): the bars a run of the probe (the script with every bar read
// as the last of its run) alerted at, or drew one of its events at. Only where runs are ended first: what a run of the
// script ending there raises decides. A probe the runner refuses gives nothing.
func liveBars(ctx context.Context, replayed *session, program *pine.Program, probe string, spans []testDay, of judged) (map[int64]map[int64]bool, error) {
	probed := *program
	// The runner runs only the source its pin names.
	probed.Source, probed.Script.SHA256 = probe, digestOf(probe)
	replayed.Program = &probed
	defer func() { replayed.Program = program }()
	found := map[int64]map[int64]bool{}
	for _, one := range spans {
		ran, err := window(ctx, replayed, one, one.day.End, of.drawn)
		var failed *runner.Failed
		if errors.As(err, &failed) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		bars := map[int64]bool{}
		for _, alert := range ran.Alerts {
			bars[alert.Bar.OpenTime] = true
		}
		if of.drawn && ran.Series != nil {
			times, plots := seriesOf(ran)
			for title := range plots.Keys() {
				if !of.candidates[title] {
					continue
				}
				for i, value := range plots.List(title) {
					if i < len(times) && rulecheck.Marked(value) > 0 {
						bars[times[i]] = true
					}
				}
			}
		}
		found[one.day.End] = bars
	}
	return found, nil
}
