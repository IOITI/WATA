package backtest

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
)

// strategy is what a script gave over the days of a run: its signals, its alerts that are none, and the bars it ran on.
type strategy struct {
	events       []simulated.Event
	notSignals   []*simulated.Signal
	bars         map[string]int // by day
	warnings     []string
	versions     runner.Versions
	milliseconds int64
}

// scripted runs the rule of a request over its days, a day of the engine at a time, with its script as it was when the run
// was asked. set is the number of these inputs among those of a sweep.
func (r *run) scripted(ctx context.Context, inputs sweep.Inputs, set, sets int) (*strategy, error) {
	program, err := r.program(inputs)
	if err != nil {
		return nil, err
	}
	restart, err := pine.RestartMinute(r.settings.RestartTime)
	if err != nil {
		return nil, err
	}
	command := r.asked.Command
	if command == nil {
		if command, err = replay.Command(r.asked.Node, r.asked.Runner, replay.Heap); err != nil {
			return nil, err
		}
	}
	session, err := replay.New(program, r.assets, replay.Options{
		Command: command, HistoryDays: int(r.settings.HistoryDays.Float()), Lean: true, Kept: r.asked.SignalCache, Before: r.progress.running, Log: r.asked.Log,
	})
	if err != nil {
		return nil, err
	}
	if err := session.Start(ctx); err != nil {
		return nil, err
	}
	defer session.Stop()
	found := &strategy{bars: map[string]int{}, versions: session.Versions()}
	days, whole := replay.EngineDays(replay.Span{Start: r.start, End: r.end}, restart), replay.Span{Start: r.start, End: r.end}
	for i, day := range days {
		shown := dayOf(float64(min(max(day.Start, r.start), r.end-1)), r.zone)
		if err := r.progress.at("signals", set*len(days)+i, sets*len(days), shown); err != nil {
			return nil, err
		}
		ran, err := session.Run(ctx, day, &whole)
		if err != nil {
			return nil, err
		}
		r.readScript(found, program, day, ran)
	}
	ran, readBack := session.Runs()
	fmt.Fprintf(r.asked.Out, "Signals of input set %d: %d days run, %d read back\n", set+1, ran, readBack)
	return found, nil
}

func (r *run) readScript(found *strategy, program *pine.Program, day replay.Span, ran *replay.Day) {
	if ran.Milliseconds != nil {
		found.milliseconds += *ran.Milliseconds
	}
	for _, warning := range ran.Warnings {
		if !slices.Contains(found.warnings, warning) {
			found.warnings = append(found.warnings, warning)
		}
	}
	for _, bar := range ran.Bars {
		closed := float64(bar.CloseTime) / 1000
		if float64(day.Start) < closed && closed <= float64(day.End) && r.start*1000 <= bar.OpenTime && bar.OpenTime < r.end*1000 {
			found.bars[dayOf(float64(bar.OpenTime)/1000, r.zone).String()]++
		}
	}
	for _, alert := range ran.Alerts {
		if alert.Candidate == nil {
			continue // the rule ignores it
		}
		id, closed := 1+len(found.events)+len(found.notSignals), float64(alert.Bar.CloseTime)/1000
		detail := pyjson.Obj(
			"bar_time", recorded.UTC(float64(alert.Bar.OpenTime)/1000), "bar_closed_at", recorded.UTC(closed),
			"alert", pyjson.Obj("type", alert.Kept.Get("type"), "title", alert.Kept.Get("title"), "message", alert.Candidate.Message),
			"note", nil,
		)
		reason := "The alert's message is not a signal"
		if alert.Candidate.Detail != "" {
			reason = alert.Candidate.Detail
			detail.Set("note", reason)
		}
		if alert.Candidate.Action == "" {
			found.notSignals = append(found.notSignals, &simulated.Signal{
				ID: id, Day: dayOf(closed, r.zone).String(), Source: simulated.FromPine, Indice: program.Indice, Fate: simulated.NotASignal, Rule: simulated.NotASignal,
				Reason: reason, Detail: detail,
			})
			continue
		}
		found.events = append(found.events, simulated.Event{
			ID: id, Source: simulated.FromPine, Action: string(alert.Candidate.Action), ArrivedAt: closed + r.settings.SignalDelay.Float(), AlertAt: closed,
			Indice: program.Indice, Confidence: alert.Candidate.Confidence, Detail: detail,
		})
	}
}

// program is the request's rule with some inputs of its own, and the sources kept in the run's folder.
func (r *run) program(inputs sweep.Inputs) (*pine.Program, error) {
	object, _ := r.source.Get("rule").(*pyjson.Object)
	rule := pine.ReadRule(object)
	changed := make([]pine.Input, len(inputs))
	for i, one := range inputs {
		changed[i] = pine.Input{ID: one.Name, Value: one.Value}
	}
	if len(changed) > 0 {
		rule = rule.WithInputs(changed...)
	}
	program := &pine.Program{Rule: rule}
	source := func(pin pine.Pin) (string, error) {
		content, err := os.ReadFile(r.folder.path(fmt.Sprintf("sources/%s-v%d.pine", pin.ID, pin.Version)))
		return string(content), err
	}
	var err error
	if program.Source, err = source(rule.Script); err != nil {
		return nil, err
	}
	for _, pin := range rule.Libraries {
		library, err := source(pin)
		if err != nil {
			return nil, err
		}
		program.LibrarySources = append(program.LibrarySources, library)
	}
	return program, nil
}
