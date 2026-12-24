package replay

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// RuleID is the one rule the runner holds during a replay: each day is loaded again under it.
const RuleID = "replay00000a"

const (
	// Heap is what a backtest gives the runner, in megabytes.
	Heap = 1024
	// longestRun is how long a day may take where the options say nothing of it.
	longestRun = 10 * time.Minute
)

// Command is how the runner found at a path is run, confined in Node, or why it cannot be.
func Command(node, path string, megabytes int) ([]string, error) {
	found, there := runner.FindNode(node)
	if file, err := os.Stat(path); !there || err != nil || !file.Mode().IsRegular() {
		return nil, errors.New("Node, or the Pine runner (npm run build:runner in admin_ui), is missing")
	}
	return runner.Command(found, path, megabytes), nil
}

// Options are how a session runs.
type Options struct {
	Command []string // the runner's
	// HistoryDays are the days of bars before each day that its script is loaded with.
	HistoryDays int
	// Lean makes the runner keep and answer only what the rule reads of its script's runs, as for the engine and the
	// backtests. A study, and a replay asked for its alerts, read every one.
	Lean bool
	// Messages reads each alert the rule says nothing of as a message.
	Messages bool
	Timeout  time.Duration // of a day: ten minutes where it is 0
	// Kept is the folder where the runner's answers are kept, to be read back when the same is run again. Empty for none.
	Kept string
	// Before is told the start of each day, its bars and the most memory the runner has held in megabytes, nil when it is
	// not known, before the runner is given them: what a run that dies died on.
	Before func(start time.Time, bars int, peak *float64) error
	Log    *slog.Logger
}

// Session is a runner, and a rule that it runs day by day. It is one goroutine's.
type Session struct {
	// Program is what runs, and HistoryDays what each day is loaded with before it. They may be changed between two days.
	Program     *pine.Program
	HistoryDays int

	prices  Prices
	options Options
	runner  *runner.Runner
	answers string // what answers, as the files kept are named after it
	loaded  Span   // the day being run, its history included
	asked   bool   // whether its script read another series
	ran     int
	back    int
}

// New makes a session, not started.
func New(program *pine.Program, prices Prices, options Options) (*Session, error) {
	s := &Session{Program: program, HistoryDays: options.HistoryDays, prices: prices, options: options}
	if options.Kept != "" {
		var err error
		if s.answers, err = whatAnswers(options.Command); err != nil {
			return nil, err
		}
	}
	s.runner = runner.New(options.Command, runner.Options{
		Timeout: cmp.Or(options.Timeout, longestRun), Series: s.series, Log: options.Log,
	})
	return s, nil
}

// Start starts the runner, which runs until the session is stopped or ctx ends.
func (s *Session) Start(ctx context.Context) error {
	_, err := s.runner.Start(ctx)
	return err
}

// Stop ends the runner.
func (s *Session) Stop() { s.runner.Stop() }

// Versions are the runner's.
func (s *Session) Versions() runner.Versions { return s.runner.Versions() }

// Runs are the days run, and those whose answer was read back.
func (s *Session) Runs() (ran, readBack int) { return s.ran, s.back }

// Day is a stretch of the engine's time run, most often one of its days.
type Day struct {
	Span
	HistoryFrom int64         // where its bars begin
	Bars        []bars.Candle // those of the chart, its history's too
	Alerts      []Alert       // of the bars that closed in it
	Warnings    []string
	// Milliseconds are what the runner took. Nil for a day without a bar, which is not run.
	Milliseconds *int64
	// Of a study alone: the values of each plot at every bar, and what PineTS warned of as it ran.
	Series          *pyjson.Object
	RuntimeWarnings []any
}

// Alert is one that a script raised.
type Alert struct {
	pine.Alert
	Bar bars.Candle // that it was raised on
	// Candidate is what the rule makes of it, nil when it ignores it.
	Candidate *pine.Candidate
}

// Run runs a day. Its alerts are those of the bars that closed in it and, when within is given, began in within.
func (s *Session) Run(ctx context.Context, day Span, within *Span) (*Day, error) {
	return s.run(ctx, day, within, false)
}

// Study is Run in detail: each plot at every bar comes back too, and every alert. Its answers are never kept.
func (s *Session) Study(ctx context.Context, day Span, within *Span) (*Day, error) {
	return s.run(ctx, day, within, true)
}

func (s *Session) run(ctx context.Context, day Span, within *Span, detail bool) (*Day, error) {
	made, err := s.chart(ctx, day)
	if err != nil {
		return nil, err
	}
	found := &Day{Span: day, HistoryFrom: s.loaded.Start, Bars: made}
	if len(made) == 0 {
		return found, nil
	}
	if s.options.Before != nil {
		var peak *float64
		if memory, known := s.runner.Memory(); known {
			peak = &memory.Most
		}
		if err := s.options.Before(time.Unix(day.Start, 0).UTC(), len(made), peak); err != nil {
			return nil, err
		}
	}
	answer, err := s.answer(ctx, s.load(made, detail))
	if down := (*runner.Down)(nil); errors.As(err, &down) {
		return nil, &runner.Down{Why: fmt.Sprintf(
			"%s (on the engine day from %s: %s bars of %s)",
			down.Why, moment(day.Start), pynum.GroupedInt(int64(len(made))), s.Program.Bars.Label(),
		)}
	} else if err != nil {
		return nil, err
	}
	if detail {
		found.Series, _ = answer.Said.Get("series").(*pyjson.Object)
		found.RuntimeWarnings, _ = answer.Said.Get("runtimeWarnings").([]any)
	}
	found.Warnings, found.Milliseconds = answer.Warnings, new(answer.Milliseconds)
	found.Alerts = s.alerts(answer, found, within, s.options.Messages)
	return found, nil
}

// chart makes the bars of a day, its history's before them. What its script asks for besides is of the same time.
func (s *Session) chart(ctx context.Context, day Span) ([]bars.Candle, error) {
	s.loaded = Span{day.Start - int64(s.HistoryDays)*secondsOfDay, day.End}
	return s.read(ctx, s.Program.Asset, s.Program.Side, s.Program.Bars)
}

// load is what the runner is asked to run on the bars of a day.
func (s *Session) load(made []bars.Candle, detail bool) *runner.Load {
	load := &runner.Load{Rule: RuleID, Program: s.Program, Bars: made, Detail: detail}
	if s.options.Lean && !detail {
		reads := s.Program.Reads(s.options.Messages)
		load.Reads = &reads
	}
	return load
}

// alerts are those of a day, with what the rule makes of each. With messages, it reads those it says nothing of as such.
func (s *Session) alerts(answer *runner.Answer, day *Day, within *Span, messages bool) []Alert {
	rule := s.Program.Rule
	rule.Alerts = slices.Clip(rule.Alerts) // more are added to these alone
	var found []Alert
	ofBar := map[int64][]*pine.Candidate{}
	for _, alert := range answer.Alerts {
		place, there := slices.BinarySearchFunc(day.Bars, alert.Time, func(bar bars.Candle, at int64) int { return cmp.Compare(bar.OpenTime, at) })
		if !there {
			continue
		}
		bar := day.Bars[place]
		if bar.CloseTime <= day.Start*1000 || bar.CloseTime > day.End*1000 {
			continue // of the history before it
		}
		if within != nil && (bar.OpenTime < within.Start*1000 || bar.OpenTime >= within.End*1000) {
			continue
		}
		if messages && alert.Type == pine.Condition && alert.Title != nil && *alert.Title != "" &&
			!slices.ContainsFunc(rule.Alerts, func(mapped pine.Mapping) bool { return mapped.Title == *alert.Title }) {
			rule.Alerts = append(rule.Alerts, pine.Mapping{Title: *alert.Title, Action: pine.Message})
		}
		candidate := rule.Interpret(alert, bar, answer.Plots, time.UnixMilli(bar.CloseTime).UTC())
		if candidate != nil {
			ofBar[bar.OpenTime] = append(ofBar[bar.OpenTime], candidate)
		}
		found = append(found, Alert{alert, bar, candidate})
	}
	// One trade a bar, as the engine sends them: an entry wins over a close of the same bar.
	for _, candidates := range ofBar {
		pine.Settle(candidates)
	}
	return found
}

// read makes the bars of a chart over the day being run, its history included.
func (s *Session) read(ctx context.Context, asset pine.Asset, side bars.Side, chart pine.Bars) ([]bars.Candle, error) {
	recorded, err := s.prices.Bars(ctx, asset.Provider, asset.Key, s.loaded.Start, s.loaded.End)
	if err != nil {
		return nil, err
	}
	return Build(asset, side, chart, recorded, s.loaded.End)
}

// series gives a script another chart than its own, over the same time.
func (s *Session) series(ctx context.Context, ask runner.Ask) ([]bars.Candle, error) {
	s.asked = true
	ticker, is := pine.ParseTicker(ask.Ticker)
	if !is {
		return nil, fmt.Errorf("No such asset in WATA: %s", pytext.Repr(ask.Ticker))
	}
	chart := pine.Bars{Kind: pine.RangeBars, Ticks: ticker.Ticks}
	if ticker.Ticks == 0 {
		chart = pine.Bars{Kind: pine.TimeBars, Timeframe: ask.Timeframe}
		if _, is := pine.TimeframeSeconds(ask.Timeframe); !is {
			return nil, fmt.Errorf("No bars of %s: from 10 seconds (10S) to a day (1440)", pytext.Repr(ask.Timeframe))
		}
	}
	made, err := s.read(ctx, ticker.Asset, ticker.Side, chart)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(made, func(bar bars.Candle) bool {
		at := float64(bar.OpenTime)
		return ask.From != nil && at < *ask.From || ask.To != nil && at > *ask.To
	}), nil
}
