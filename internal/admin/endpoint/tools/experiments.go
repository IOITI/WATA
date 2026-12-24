package tools

// The experiment journal on the server: what Claude tried, why, how many configurations each family of ideas was tried
// with, and what came of it; and the lock box, the days kept out of every run until a candidate's final check.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/record"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Forward are the forward checks as the tools use them: one started for a kept conclusion, read, and their board against
// the live configuration.
type Forward interface {
	Start(experiment, candidate string, by any) (*pyjson.Object, error)
	OfExperiments() *pyjson.Object
	Board() []any
}

// forwardChecks is each experiment's newest forward check, in short.
func (r *Research) forwardChecks() map[string]*pyjson.Object {
	found := map[string]*pyjson.Object{}
	if r.Forward == nil {
		return found
	}
	for id, check := range r.Forward.OfExperiments().All() {
		if object, is := check.(*pyjson.Object); is {
			found[id] = object
		}
	}
	return found
}

func experimentLine(experiment *experiments.Experiment, forward *pyjson.Object) *pyjson.Object {
	whole := experiment.Object()
	line := pyjson.Obj("id", experiment.ID, "title", experiment.Title, "family", experiment.Family,
		"verdict", whole.Get("verdict"), "trials", experiment.Trials, "runs", len(experiment.Runs),
		"opened_at", experiment.OpenedAt, "concluded_at", experiment.ConcludedAt)
	if pyjson.Truthy(experiment.Candidate) {
		line.Set("candidate", experiment.Candidate).Set("bar", objectOf(experiment.Checks).Get("bar"))
	}
	if forward != nil && forward.Len() > 0 {
		line.Set("forward", picked(forward, []string{"state", "verdict", "trades", "cumulative", "days_tested", "why"}))
	}
	if experiment.Review != nil && experiment.Review.Len() > 0 {
		line.Set("review", picked(experiment.Review, []string{"tone", "line"}))
	}
	return line
}

// checksSaid is how a run stood against the bar, in short: the verdict's tone, and the checks it failed and left open.
func checksSaid(judged *verdict.Judgement) *pyjson.Object {
	if judged == nil {
		return pyjson.Obj("bar", nil, "failed", []any{}, "open", []any{})
	}
	failed, open := []any{}, []any{}
	for _, check := range judged.Checks {
		switch check.State {
		case "fail":
			failed = append(failed, check.ID)
		case "open":
			open = append(open, check.ID)
		}
	}
	return pyjson.Obj("bar", judged.Verdict.Tone, "failed", failed, "open", open)
}

func (r *Research) experimentTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "exp_new", Run: r.expNew},
		{Name: "exp_get", Run: r.expGet},
		{Name: "exp_trials", Run: r.expTrials},
		{Name: "exp_conclude", Run: r.expConclude},
		{Name: "lockbox_set", Run: r.lockboxSet},
	}
}

func (r *Research) expNew(ctx context.Context, a *pyjson.Object) (any, error) {
	title, hypothesis, family := a.Text("title"), a.Text("hypothesis"), a.Text("family")
	figures := verdict.CriteriaFigures()
	for _, one := range listOf(a.Get("criteria")) {
		if criterion, is := one.(*pyjson.Object); is {
			figure := criterion.Get("figure")
			if said, is := figure.(string); !is || !slices.Contains(figures, said) {
				return nil, refuse.NotPossiblef("%s is not a figure criteria take: one of %s", pytext.ReprOf(figure), strings.Join(figures, ", "))
			}
		}
	}
	families, err := r.Journal.Families()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(families))
	for i, one := range families {
		names[i] = one.Name
	}
	newFamily, _ := a.Get("new_family").(bool)
	if closed := experiments.CloseFamily(pytext.Strip(family), names); closed != "" && !newFamily {
		trials, listed := int64(0), []string{}
		for i, one := range families {
			if one.Name == closed {
				trials = one.Trials
			}
			if i < 12 {
				listed = append(listed, fmt.Sprintf("%s (%d)", one.Name, one.Trials))
			}
		}
		return nil, refuse.NotPossiblef("%s looks like the family %s (%d trials): open it in %s, or say new_family true for "+
			"another idea. Families: %s", pytext.Repr(family), pytext.Repr(closed), trials, pytext.Repr(closed), strings.Join(listed, ", "))
	}
	task := a.Text("task_id")
	if err := r.claudes(ctx, task); err != nil {
		return nil, err
	}
	maker := claude
	opened, err := r.Journal.New(experiments.Opening{Title: title, Hypothesis: hypothesis, Family: family, Plan: a.Text("plan"),
		MadeBy: &maker, MadeVia: madeVia(ctx), MotivatedBy: a.Get("motivated_by"), Criteria: a.Get("criteria"), Task: task})
	if err != nil {
		return nil, err
	}
	all, err := r.Journal.Experiments()
	if err != nil {
		return nil, err
	}
	name := opened.Text("family")
	trials, err := r.Journal.FamilyTrials(name)
	if err != nil {
		return nil, err
	}
	return compacted(pyjson.Obj("id", opened.Get("experiment"), "family", name, "family_trials_so_far", trials,
		"family_record", record.Of(all, r.forwardChecks()).Family(name))), nil
}

func (r *Research) expGet(_ context.Context, a *pyjson.Object) (any, error) {
	checks := r.forwardChecks()
	if id := a.Text("experiment_id"); id != "" {
		found, err := r.Journal.Get(id)
		if err != nil {
			return nil, err
		}
		trials, err := r.Journal.FamilyTrials(found.Family)
		if err != nil {
			return nil, err
		}
		answer := found.Object().Set("family_trials", trials)
		if check := checks[id]; check != nil && check.Len() > 0 {
			merged := &pyjson.Object{}
			for _, part := range []*pyjson.Object{found.Forward, check} {
				for key, value := range part.All() {
					merged.Set(key, value)
				}
			}
			answer.Set("forward", merged)
		}
		return compacted(answer), nil
	}
	all, err := r.Journal.Experiments()
	if err != nil {
		return nil, err
	}
	families := &pyjson.Object{}
	for _, one := range all {
		before, _ := families.Get(one.Family).(int64)
		families.Set(one.Family, before+one.Trials)
	}
	box := r.Journal.LockBox()
	ordered := slices.Clone(all)
	slices.SortStableFunc(ordered, func(a, b *experiments.Experiment) int {
		concluded := func(e *experiments.Experiment) int {
			if e.Verdict != "" {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(concluded(a), concluded(b)), cmp.Compare(a.OpenedAt, b.OpenedAt))
	})
	var board []any
	if r.Forward != nil {
		board = r.Forward.Board()
	}
	lines, challengers := []any{}, []any{}
	for _, one := range ordered {
		lines = append(lines, experimentLine(one, checks[one.ID]))
	}
	for _, line := range objectsOf(board) {
		challengers = append(challengers, picked(line, []string{"check", "experiment", "title", "state", "days", "better_days",
			"worse_days", "sign_p", "interval", "challenger_percent", "champion_percent", "verdict"}))
	}
	var kept any
	if box != nil {
		kept = box.Object()
	}
	return compacted(pyjson.Obj("experiments", lines, "trials_by_family", families, "track_record", record.Of(all, checks).Object(),
		"challengers", challengers, "lockbox", kept)), nil
}

func (r *Research) expTrials(_ context.Context, a *pyjson.Object) (any, error) {
	id := a.Text("experiment_id")
	if _, err := r.Journal.RecordTrials(id, whole(a, "trials"), a.Text("note")); err != nil {
		return nil, err
	}
	found, err := r.Journal.Get(id)
	if err != nil {
		return nil, err
	}
	trials, err := r.Journal.FamilyTrials(found.Family)
	if err != nil {
		return nil, err
	}
	return compacted(experimentLine(found, nil).Set("elsewhere", found.Object().Get("elsewhere")).Set("family_trials", trials)), nil
}

// candidateChecks are what a conclusion keeps of its candidate: the bar, the experiment's criteria, and what its family
// and its motivating days say of it.
func (r *Research) candidateChecks(found *experiments.Experiment, candidate string) (*pyjson.Object, error) {
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	belongs := slices.ContainsFunc(found.Runs, func(run experiments.Run) bool { return run.Run == candidate })
	if !belongs {
		request, err := runs.RequestOf(candidate)
		if err != nil {
			return nil, unknownRun(err, candidate)
		}
		belongs = request.Get("experiment") == found.ID
	}
	if !belongs {
		return nil, refuse.NotPossiblef("Backtest %s is not one of experiment %s's runs", candidate, found.ID)
	}
	judged, err := runs.Judged(candidate)
	if err != nil {
		return nil, unknownRun(err, candidate)
	}
	run, err := runs.Get(candidate)
	if err != nil {
		return nil, unknownRun(err, candidate)
	}
	added, err := runs.Research(candidate)
	if err != nil {
		return nil, unknownRun(err, candidate)
	}
	chosen, err := runs.ChosenIn(candidate)
	if err != nil {
		return nil, unknownRun(err, candidate)
	}
	run.Set("research", orNothing(added)).Set("chosen_in", orNothing(chosen))
	criteria := found.Criteria
	if criteria == nil {
		criteria = []any{}
	}
	return checksSaid(judged).Set("criteria", verdict.CriteriaMet(criteria, run)).Set("family", added.Get("family")).
		Set("motivated", added.Get("motivated")), nil
}

func (r *Research) expConclude(ctx context.Context, a *pyjson.Object) (any, error) {
	id, said, candidate := a.Text("experiment_id"), a.Text("verdict"), a.Text("candidate")
	found, err := r.Journal.Get(id)
	if err != nil {
		return nil, err
	}
	if said == experiments.Kept && candidate == "" {
		return nil, refuse.NotPossiblef("A kept conclusion names its candidate: the run it keeps, which later days will judge")
	}
	var checks *pyjson.Object
	if candidate != "" {
		if checks, err = r.candidateChecks(found, candidate); err != nil {
			return nil, err
		}
	}
	if _, err := r.Journal.Conclude(id, said, a.Text("notes"), candidate, checks); err != nil {
		return nil, err
	}
	after, err := r.Journal.Get(id)
	if err != nil {
		return nil, err
	}
	answer := experimentLine(after, nil).Set("checks", orNothing(checks))
	if said == experiments.Kept && r.Forward != nil {
		var by any
		if via := madeVia(ctx); via != "" {
			by = via
		}
		started, err := r.Forward.Start(id, candidate, by)
		if refused, is := errors.AsType[*refuse.Error](err); is && refused.Kind == refuse.NotPossible {
			answer.Set("forward", pyjson.Obj("refused", refused.Said))
		} else if err != nil {
			return nil, err
		} else {
			answer.Set("forward", pyjson.Obj("started", started.Get("id"), "from", started.Get("start")))
		}
	}
	return compacted(answer), nil
}

func (r *Research) lockboxSet(_ context.Context, a *pyjson.Object) (any, error) {
	setBy := claude
	box, err := r.Journal.SetLockBox(*day(a, "start_day"), day(a, "end_day"), &setBy, true)
	if err != nil {
		return nil, err
	}
	var kept any
	if box != nil {
		kept = box.Object()
	}
	return compacted(pyjson.Obj("lockbox", kept)), nil
}
