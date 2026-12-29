// Package trials counts the runs that the operator makes from another as tries of the experiment they belong to: that of the
// run they are made from, unless they name another. Claude's tools name theirs themselves.
package trials

import (
	"errors"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Open is the open experiment of the first of the runs that has one, nil when none has: a concluded one takes no more tries.
func Open(journal *experiments.Journal, runs ...*pyjson.Object) *experiments.Experiment {
	for _, run := range runs {
		if id := run.Text("experiment"); id != "" {
			if found, err := journal.Get(id); err == nil && found.Verdict == "" {
				return found
			}
		}
	}
	return nil
}

// Object is an experiment as a page names it, null for none.
func Object(of *experiments.Experiment) any {
	if of == nil {
		return nil
	}
	return pyjson.Obj("id", of.ID, "title", of.Title, "family", of.Family)
}

// Of is the experiment that runs are made for: the one that is named, or that of the runs they are made from, "" without one.
func Of(journal *experiments.Journal, named string, runs ...*pyjson.Object) (string, error) {
	if named == "" {
		if joins := Open(journal, runs...); joins != nil {
			return joins.ID, nil
		}
		return "", nil
	}
	found, err := journal.Get(named)
	if errors.Is(err, experiments.ErrUnknown) {
		return "", refuse.NotFoundf("%s", err)
	}
	if err != nil {
		return "", err
	}
	if found.Verdict != "" {
		return "", refuse.NotPossiblef("The experiment “%s” is concluded: these would be tries of nothing. Open another", found.Title)
	}
	return found.ID, nil
}

// Count writes a run down as a try of an experiment, nothing without one.
func Count(journal *experiments.Journal, experiment string, run *pyjson.Object, tries int64, note string) error {
	if experiment == "" {
		return nil
	}
	_, err := journal.RecordRun(experiment, run.Text("id"), run.Text("kind"), tries, false, note)
	return err
}
