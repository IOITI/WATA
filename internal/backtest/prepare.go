package backtest

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/IOITI/wata/internal/backtest/edge"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// prepare finds the signals of each set of inputs, then makes the accounts that trade them.
func (r *run) prepare(ctx context.Context) error {
	sets := []sweep.Inputs{nil}
	if len(r.axes) > 0 {
		sets = sweep.InputSets(r.axes)
	}
	events, last := make([][]simulated.Event, len(sets)), 0
	for i, inputs := range sets {
		found, notSignals, err := r.signals(ctx, inputs, i, len(sets))
		if err != nil {
			return err
		}
		events[i] = found
		for _, event := range found {
			last = max(last, event.ID)
		}
		for _, one := range notSignals {
			last = max(last, one.ID)
		}
		if len(r.axes) == 0 {
			r.noSignals = notSignals
		}
	}
	closing, err := closes(r.days, &r.settings, last+1)
	if err != nil {
		return err
	}
	if err := r.readExecution(); err != nil {
		return err
	}
	baseline, _ := r.request.Get("baseline").(*pyjson.Object)
	if r.seed = Seed; pyjson.Truthy(baseline.Get("seed")) {
		r.seed, _ = pyjson.Whole(baseline.Get("seed"))
	}
	if err := r.accounts(sets, events, closing, last+1); err != nil {
		return &NotARun{err.Error()}
	}
	if len(r.axes) > 0 {
		return nil
	}
	r.edge = edge.NewMeter(r.zone)
	repetitions, _ := pyjson.Whole(baseline.Get("repetitions"))
	// Without an entry of its own, a strategy has nothing to be set against.
	if hours, entered := entryHours(events[0], r.zone); repetitions > 0 && entered {
		if r.chance, err = newChance(&r.settings, r.zone, int(repetitions), r.seed, hours, r.samples); err != nil {
			return &NotARun{err.Error()}
		}
	}
	return nil
}

// signals are those of a set of inputs: a script's, run as the TA engine runs it, those a rule raised live, as the engine
// journaled them, or those WATA received.
func (r *run) signals(ctx context.Context, inputs sweep.Inputs, set, sets int) ([]simulated.Event, []*simulated.Signal, error) {
	if r.scripts() {
		found, err := r.scripted(ctx, inputs, set, sets)
		if err != nil {
			return nil, nil, err
		}
		if len(r.bars) == 0 {
			r.bars = found.bars
		}
		for _, warning := range found.warnings {
			if !slices.Contains(r.warnings, warning) {
				r.warnings = append(r.warnings, warning)
			}
		}
		spent, _ := pyjson.Whole(r.engine.Get("milliseconds"))
		r.engine = pyjson.Obj(
			"runner", found.versions.Object(), "milliseconds", spent+found.milliseconds, "history_days", r.settings.HistoryDays, "restart_time", r.settings.RestartTime,
		)
		return found.events, found.notSignals, nil
	}
	name, readAs := "journal.json", Received
	if r.source.Get("kind") == "ta_signals" {
		name, readAs = "ta_signals.json", Raised
	}
	rows, err := jsonfile.List(r.folder.path(name))
	if err != nil {
		return nil, nil, err
	}
	return readAs(rows, r.indice, r.settings.SignalDelay.Float(), r.start, r.end), nil, nil
}

func (r *run) readExecution() error {
	execution, err := jsonfile.Object(r.folder.path(executionFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	r.execution = execution
	samples, _ := execution.Get("samples").(*pyjson.Object)
	r.samples = simulated.Samples{}
	for name, values := range samples.All() {
		list, _ := values.([]any)
		for _, value := range list {
			number, _ := pyjson.Number(value)
			r.samples[name] = append(r.samples[name], number)
		}
	}
	return nil
}

const executionFile = "execution.json"

// accounts makes that of the run, or one for each combination of a sweep. The signals are made once for each set of
// inputs: a combination that has them later gets them later, and one that closes the day at another moment has its own closes.
func (r *run) accounts(sets []sweep.Inputs, events [][]simulated.Event, closing []simulated.Event, next int) error {
	seed, everyones := fmt.Sprintf("%d:run", r.seed), byDay(closing, r.zone)
	add := func(s *settings.Settings, values []any, events []simulated.Event, closing map[pytime.Date][]simulated.Event) error {
		fills, err := simulated.FillsFor(s, &r.settings, r.samples, seed)
		if err != nil {
			return err
		}
		account, err := simulated.NewAccount(s, fills)
		if err != nil {
			return err
		}
		r.cells = append(r.cells, &cell{values, account, byDay(events, r.zone), closing})
		return nil
	}
	if len(r.axes) == 0 {
		return add(&r.settings, []any{}, events[0], everyones)
	}
	for _, values := range sweep.Cells(r.axes) {
		its, err := sweep.SettingsOf(r.settings, r.axes, values)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(sets, func(one sweep.Inputs) bool { return one.Equal(sweep.InputsOf(r.axes, values)) })
		own := everyones
		if its.CloseAt != r.settings.CloseAt || its.MarketTimezone != r.settings.MarketTimezone || its.EndHour != r.settings.EndHour || its.Timezone != r.settings.Timezone {
			closing, err := closes(r.days, &its, next)
			if err != nil {
				return err
			}
			own = byDay(closing, r.zone)
		}
		if err := add(&its, values, later(events[at], its.SignalDelay.Float()-r.settings.SignalDelay.Float()), own); err != nil {
			return err
		}
	}
	return nil
}

// later are signals that arrive some seconds later.
func later(events []simulated.Event, seconds float64) []simulated.Event {
	if seconds == 0 {
		return events
	}
	moved := slices.Clone(events)
	for i := range moved {
		moved[i].ArrivedAt += seconds
	}
	return moved
}
