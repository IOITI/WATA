package tools

import (
	"context"
	"fmt"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Sizes makes a run again on bars of other sizes, and compares them.
type Sizes interface {
	Ask(ctx context.Context, id string, sizes []string, by backtests.By) ([]*pyjson.Object, error)
	Family(ctx context.Context, id string) (*pyjson.Object, error)
	Offer(ctx context.Context, id string, sizes []string) (*pyjson.Object, error)
}

// otherSizes asks for a run on each size named: a run of the day's budget and of the task's each, a trial each, all of them
// or none.
func (r *Research) otherSizes(ctx context.Context, a *pyjson.Object, cost int64, by backtests.By,
	counted func(string) (*pyjson.Object, error),
) (any, error) {
	if r.Sizes == nil {
		return nil, errNoBacktests
	}
	names := []string{}
	for _, one := range listOf(a.Get("sizes")) {
		names = append(names, pytext.Str(one))
	}
	if err := r.checkRoomOf(len(names), cost); err != nil {
		return nil, err
	}
	id := a.Text("run_id")
	made, err := r.Sizes.Ask(ctx, id, names, by)
	if err != nil {
		return nil, err
	}
	lines := make([]any, len(made))
	var left *pyjson.Object
	for i, run := range made {
		if left, err = r.journaled(run, by.Experiment, 1, false, counted, backtests.SizeNote(run)); err != nil {
			return nil, err
		}
		lines[i] = runLine(run)
	}
	answer, err := r.withTrials(pyjson.Obj("runs", lines), by.Experiment, int64(len(made)), left)
	if err != nil {
		return nil, err
	}
	return compacted(answer.Set("next", fmt.Sprintf("backtest_wait for the %d of them, then backtest_result part sizes of any", len(made)))), nil
}

// sizesOf is a family of sizes as it stands; a run without another says those it may be made again on.
func (r *Research) sizesOf(ctx context.Context, id string) (any, error) {
	if r.Sizes == nil {
		return nil, errNoBacktests
	}
	family, err := r.Sizes.Family(ctx, id)
	if err != nil {
		return nil, err
	}
	said := sizesSaid(family)
	if len(family.Objects("sizes")) == 1 {
		offered, err := r.Sizes.Offer(ctx, id, nil)
		if err != nil {
			return nil, err
		}
		said.Set("offered", offered.Get("sizes")).
			Set("note", "No other size yet: backtest_derive kind bar_sizes makes the run again on those you name")
	}
	return compacted(said), nil
}

// sizesSaid is a family as Claude reads it: what its page shows, without the day by day of each size nor what a run says of
// itself elsewhere.
func sizesSaid(family *pyjson.Object) *pyjson.Object {
	rows := []any{}
	for _, row := range family.Objects("sizes") {
		run := row.In("run")
		said := pyjson.Obj("bars", row.Get("label"), "base", row.Get("base"), "run", run.Get("id"), "state", run.In("status").Get("state"))
		if why := run.In("status").Get("error"); pyjson.Truthy(why) {
			said.Set("error", why)
		}
		if figures := row.In("figures"); figures != nil {
			said.Set("figures", figures)
		}
		if judged := row.In("judged"); judged != nil {
			unmet := []any{}
			for _, check := range judged.Objects("checks") {
				if check.Get("state") != "pass" {
					unmet = append(unmet, pyjson.Obj("check", check.Get("label"), "state", check.Get("state")))
				}
			}
			said.Set("verdict", judged.In("verdict").Get("sentence")).Set("unmet", unmet)
		}
		if counted := row.In("counted"); counted != nil {
			said.Set("counted", counted)
		}
		if models := row.List("assumed"); len(models) > 0 {
			said.Set("assumed", models)
		}
		rows = append(rows, said)
	}
	answer := pyjson.Obj("base", family.Get("base"), "name", family.Get("name"), "from", family.Get("from"), "to", family.Get("to"),
		"sizes", rows)
	if compared := family.In("compared"); compared != nil {
		compared = compared.Clone()
		compared.Delete("by_day")
		answer.Set("compared", compared)
	}
	return answer
}
