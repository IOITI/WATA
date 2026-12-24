package backtests

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
)

// research is the finished runs whose figures from the experiment journal are to be worked out beside the rest: a list
// that reads them does not wait for them.
type research struct {
	mu     sync.Mutex
	wanted []string
	tried  map[string]bool // once while the admin runs: one the journal does not name is not looked at at each listing
	woken  chan struct{}
	// working is held while they are worked out, one run at a time: two would write the same file.
	working sync.Mutex
}

func newResearch() research {
	return research{tried: map[string]bool{}, woken: make(chan struct{}, 1)}
}

func (r *Runs) keptResearch(id string) *pyjson.Object { return verdict.Kept(r.runsRoot(), id) }

func (r *Runs) wantResearch(id string) {
	r.research.mu.Lock()
	defer r.research.mu.Unlock()
	if r.research.tried[id] || slices.Contains(r.research.wanted, id) {
		return
	}
	r.research.wanted = append(r.research.wanted, id)
	select {
	case r.research.woken <- struct{}{}:
	default:
	}
}

func (r *Runs) workOutResearch(ctx context.Context) {
	for {
		select {
		case <-r.research.woken:
		case <-ctx.Done():
			return
		}
		for ctx.Err() == nil {
			id, is := r.wantedResearch()
			if !is {
				break
			}
			if _, err := r.researchOf(id); err != nil {
				r.Log.Warn(fmt.Sprintf("Could not work out what the journal adds to backtest %s: %v", id, err))
			}
		}
	}
}

// wantedResearch takes a run to work out.
func (r *Runs) wantedResearch() (id string, is bool) {
	r.research.mu.Lock()
	defer r.research.mu.Unlock()
	if len(r.research.wanted) == 0 {
		return "", false
	}
	id, r.research.wanted = r.research.wanted[0], r.research.wanted[1:]
	r.research.tried[id] = true
	return id, true
}

func (r *Runs) researchOf(id string) (*pyjson.Object, error) {
	r.research.working.Lock()
	defer r.research.working.Unlock()
	if kept := r.keptResearch(id); kept != nil {
		return kept, nil
	}
	if r.LooksOnly {
		return verdict.Found(r.runsRoot(), id, r.journal)
	}
	return verdict.WorkOut(r.runsRoot(), id, r.journal)
}

// Research is what the experiment journal adds to a finished run of one of its experiments, worked out now if need be; nil
// for any other run.
func (r *Runs) Research(id string) (*pyjson.Object, error) {
	if _, err := r.folder(id); err != nil {
		return nil, err
	}
	return r.researchOf(id)
}

// Judging are the runs that the checks of a run read, as the list describes them, the newest first: its stresses, and for
// a run on turbos made up, the model checks.
func (r *Runs) Judging(run *pyjson.Object) []*pyjson.Object {
	id, judges := run.Get("id"), []*pyjson.Object{}
	for _, other := range r.newest() {
		if other.id() == id {
			continue
		}
		request := other.request()
		if request.Get("stress_of") == id || run.Get("turbos") == modelled && pyjson.Truthy(request.Get("model_check_of")) {
			judges = append(judges, r.described(other, r.standing(other)))
		}
	}
	return judges
}

// Judged holds a finished run to the research's bar, as its page does: each check, and what they say together. It is nil
// for a run that is not judged: one that is not done, a stress, a model check, a forward check's or a calibrated one.
func (r *Runs) Judged(id string) (*verdict.Judgement, error) {
	run, err := r.Listed(id)
	if err != nil {
		return nil, err
	}
	if !verdict.IsJudged(run) {
		return nil, nil
	}
	if run.Get("research") == nil && pyjson.Truthy(run.Get("experiment")) && run.Get("kind") == "run" {
		added, err := r.Research(id)
		if err != nil {
			return nil, err
		}
		run.Set("research", orNothing(added))
	}
	return verdict.Judged(run, r.Judging(run)), nil
}
