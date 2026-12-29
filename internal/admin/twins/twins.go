package twins

import (
	"cmp"
	"errors"
	"hash/fnv"
	"slices"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/trials"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Service makes the twins of a run, and sets them beside it.
type Service struct {
	Runs    *backtests.Runs
	Journal *experiments.Journal
}

// Ask makes a run's twin for the operator: a try of the open experiment that is named, or of the run's own.
func (s *Service) Ask(id string, rule backtests.OwnRule, asked *pyjson.Object, experiment string) (*pyjson.Object, error) {
	run, err := s.Runs.Listed(id)
	if err != nil {
		return nil, err
	}
	if experiment, err = trials.Of(s.Journal, experiment, run); err != nil {
		return nil, err
	}
	made, err := s.Runs.Switched(id, rule, asked, backtests.By{Experiment: experiment})
	if err != nil {
		return nil, err
	}
	return made, trials.Count(s.Journal, experiment, made, backtests.SwitchedTries(made), backtests.SwitchedNote(made))
}

// Around are the twins of a run, the run it is the twin of itself, and what a twin of it may be asked: each rule with its
// settings, and whether the run has it.
func (s *Service) Around(id string) (*pyjson.Object, error) {
	run, err := s.Runs.Listed(id)
	if err != nil {
		return nil, err
	}
	of, err := s.Runs.SwitchedOf(id)
	if err != nil {
		return nil, err
	}
	var from any
	if of != "" {
		if from, err = s.Runs.Listed(of); err != nil {
			return nil, err
		}
	}
	ids, err := s.Runs.Twins(id)
	if err != nil {
		return nil, err
	}
	twins := []any{}
	for _, one := range ids {
		listed, err := s.Runs.Listed(one)
		if errors.Is(err, backtests.ErrUnknown) {
			continue // removed meanwhile
		}
		if err != nil {
			return nil, err
		}
		twins = append(twins, listed)
	}
	made, err := s.Runs.SettingsOf(id)
	if err != nil {
		return nil, err
	}
	offers := make([]*pyjson.Object, len(backtests.OwnRules))
	for i, rule := range backtests.OwnRules {
		offers[i] = pyjson.Obj("rule", string(rule), "on", slices.Contains(run.List("own_rules"), any(string(rule))),
			"harsher", rule == backtests.Limit && made.Get("limit_paid") == "live", "fields", fields(rule))
	}
	return pyjson.Obj("run", id, "of", from, "twins", twins, "rules", offers,
		"experiment", trials.Object(trials.Open(s.Journal, run))), nil
}

// fields are a rule's settings as the form asks for them.
func fields(rule backtests.OwnRule) []*pyjson.Object {
	found := []*pyjson.Object{}
	defaults := settings.Default()
	for _, field := range defaults.Options() {
		if slices.Contains(rule.Settings(), field.Text("name")) {
			found = append(found, field)
		}
	}
	return found
}

// Beside is a run beside one of its twins, or a twin beside the run it was made from: twin is one of the two's ids, "" for the
// newest twin that is done, or for the run that a twin comes from. It is nil when there is none yet.
func (s *Service) Beside(id, twin string) (*pyjson.Object, error) {
	of, err := s.Runs.SwitchedOf(id)
	if err != nil {
		return nil, err
	}
	base := id
	switch {
	case twin == "" && of != "":
		base, twin = of, id
	case twin == "":
		if twin, err = s.newest(id); err != nil || twin == "" {
			return nil, err
		}
	default:
		if other, err := s.Runs.SwitchedOf(twin); err != nil {
			return nil, err
		} else if other == "" {
			return nil, refuse.NotPossiblef("The run it was made from is gone: there is nothing to set beside it")
		} else if s.Runs.NewestOf(id) != other {
			return nil, refuse.NotFoundf("That run is no twin of this one")
		}
	}
	request, err := s.Runs.RequestOf(twin)
	if err != nil {
		return nil, err
	}
	switched := request.In("switched")
	from, err := s.side(base)
	if err != nil {
		return nil, err
	}
	made, err := s.side(twin)
	if err != nil {
		return nil, err
	}
	pair := &Twins{Rule: backtests.OwnRule(switched.Text("rule")), As: switched.Text("as"), With: made, Without: from,
		Motivating: s.motivating(made.Run, from.Run), Seed: seedOf(base, twin)}
	if pair.As == backtests.SwitchedOff {
		pair.With, pair.Without = from, made
	}
	return pair.Object().Set("base", base).Set("twin", twin).Set("values", switched.In("values")).
		Set("from", request.Get("from")).Set("to", request.Get("to")), nil
}

func (s *Service) newest(id string) (string, error) {
	twins, err := s.Runs.Twins(id)
	if err != nil {
		return "", err
	}
	for _, one := range twins {
		if state, err := s.Runs.StateOf(one); err == nil && state.Get("state") == string(backtests.Done) {
			return one, nil
		}
	}
	return "", nil
}

func (s *Service) side(id string) (*Side, error) {
	run, err := s.Runs.Listed(id)
	if err != nil {
		return nil, err
	}
	if run.In("status").Get("state") != string(backtests.Done) {
		return nil, refuse.NotPossiblef("%s is not finished: there is nothing to compare yet", pytext.Str(cmp.Or(run.Get("name"), any(id))))
	}
	side := &Side{Run: run}
	if side.Version, err = s.Runs.MadeWith(id); err != nil {
		return nil, err
	}
	if side.Settings, err = s.Runs.SettingsOf(id); err != nil {
		return nil, err
	}
	for _, one := range []struct {
		into *[]*pyjson.Object
		read func(string) ([]*pyjson.Object, error)
	}{{&side.Days, s.Runs.Days}, {&side.Trades, s.Runs.Trades}, {&side.Signals, s.Runs.Signals}, {&side.Moves, s.Runs.Moves}} {
		if *one.into, err = one.read(id); err != nil {
			return nil, err
		}
	}
	return side, nil
}

// motivating are the days that gave the experiments of these runs their idea.
func (s *Service) motivating(runs ...*pyjson.Object) []string {
	days := []string{}
	for _, run := range runs {
		if id := run.Text("experiment"); id != "" {
			if found, err := s.Journal.Get(id); err == nil {
				for _, day := range found.MotivatedBy {
					days = append(days, pytext.Str(day))
				}
			}
		}
	}
	slices.Sort(days)
	return slices.Compact(days)
}

// seedOf draws the days of two runs the same way each time they are read.
func seedOf(ids ...string) int64 {
	sum := fnv.New64a()
	for _, id := range ids {
		_, _ = sum.Write([]byte(id))
	}
	return int64(sum.Sum64() >> 1) //nolint:gosec // half of it: it stays positive
}
