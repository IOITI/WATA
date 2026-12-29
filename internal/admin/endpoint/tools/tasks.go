package tools

// The research tasks of AI agent › New research task, worked from outside WATA as Claude's: read, made, noted, taken and
// concluded. A task is worked by one at a time, Claude or the AI agent request after request. Nothing here asks the Claude
// API: Claude spends none of a task's dollars. Its backtests count when backtest_start or backtest_derive names it.

import (
	"context"
	"strings"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
)

// TaskWork is what the AI agent's service does of the research tasks for Claude: they are its conversations. Every refusal
// is a refuse.Error in Claude's words.
type TaskWork interface {
	// Tasks are them all in short, the newest changed first, a page at a time, with what a new one may ask.
	Tasks(offset int) (*pyjson.Object, error)
	// Task is one, a part at a time: task, notes, requests or brief.
	Task(ctx context.Context, id, part string, offset int) (*pyjson.Object, error)
	// New makes one worked by Claude, said on Telegram once it ends when Tell. It gives the task, its id under "id".
	New(ctx context.Context, asked NewTask) (*pyjson.Object, error)
	Note(id, text, via string) (*pyjson.Object, error)
	Take(id, via string) (*pyjson.Object, error)
	// Room says what is left of a task Claude works on, refused unless it is one, and unless so many backtests may be asked
	// for it now.
	Room(id, via string, backtests int) (*pyjson.Object, error)
	// Ran counts a run asked for it, and says what is left.
	Ran(id, run, tool, via string) (*pyjson.Object, error)
	// Done ends it. It gives the task, with "queued" and "not_queued": the titles of its next hypotheses the research
	// queue took, and those it did not.
	Done(id string, ending Ending) (*pyjson.Object, error)
}

// NewTask is a research task of Claude's to begin, its numbers as they were sent.
type NewTask struct {
	Goal                      string
	Backtests, Hours, Dollars any
	Via, Follows              string
	Tell                      bool
}

// Ending is how a task of Claude's ends, as it was sent.
type Ending struct {
	Conclusion, NextSteps    string
	RunsKept, NextHypotheses []any
	Via                      string
}

// taskVia is who works on a task here: the token's name (Claude Desktop's, Claude Code's).
func taskVia(ctx context.Context) (string, error) {
	caller, _ := endpoint.CallerOf(ctx)
	if strings.HasPrefix(caller.Name, "agent:") {
		return "", refuse.NotPossiblef("The AI agent works on its own tasks with its own tools")
	}
	if caller.Name == "" {
		return claude, nil
	}
	return caller.Name, nil
}

func (r *Research) tasksOf() (TaskWork, error) {
	if r.Tasks == nil {
		return nil, refuse.NotPossiblef("Research tasks need WATA's AI agent switched on (Configuration › AI agent): " +
			"they are its conversations")
	}
	return r.Tasks, nil
}

// working is the tasks and who asks, for a tool of theirs.
func (r *Research) working(ctx context.Context) (TaskWork, string, error) {
	work, err := r.tasksOf()
	if err != nil {
		return nil, "", err
	}
	via, err := taskVia(ctx)
	return work, via, err
}

// claudes refuses in words unless the task is one Claude works on now (an experiment is opened for it).
func (r *Research) claudes(ctx context.Context, task string) error {
	if task == "" {
		return nil
	}
	work, via, err := r.working(ctx)
	if err != nil {
		return err
	}
	_, err = work.Room(task, via, 0)
	return err
}

// runFor is so many backtests asked for a task Claude works on: refused in words before they are asked when fewer are left,
// the deadline is past or the task is not Claude's. It gives what counts a run once it is made, and says what is left, and
// what to call once done: one at a time, since two asked at once would both find the last backtest free. Without a task,
// nothing is checked nor counted.
func (r *Research) runFor(ctx context.Context, task, tool string, backtests int) (count func(run string) (*pyjson.Object, error), done func(), err error) {
	if task == "" {
		return func(string) (*pyjson.Object, error) { return nil, nil }, func() {}, nil
	}
	work, via, err := r.working(ctx)
	if err != nil {
		return nil, nil, err
	}
	r.asking.Lock()
	if err := fault.Try(func() error { _, err := work.Room(task, via, backtests); return err }); err != nil {
		r.asking.Unlock()
		return nil, nil, err
	}
	return func(run string) (*pyjson.Object, error) { return work.Ran(task, run, tool, via) }, r.asking.Unlock, nil
}

func (r *Research) taskTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "task_get", Run: r.taskGet},
		{Name: "task_new", Run: r.taskNew},
		{Name: "task_note", Run: r.taskNote},
		{Name: "task_take", Run: r.taskTake},
		{Name: "task_done", Run: r.taskDone},
	}
}

func (r *Research) taskGet(ctx context.Context, a *pyjson.Object) (any, error) {
	work, err := r.tasksOf()
	if err != nil {
		return nil, err
	}
	id, offset := a.Text("task_id"), int(max(0, min(whole(a, "offset"), 1<<31)))
	var found *pyjson.Object
	if id == "" {
		found, err = work.Tasks(offset)
	} else {
		found, err = work.Task(ctx, id, a.Text("part"), offset)
	}
	if err != nil {
		return nil, err
	}
	return compacted(found), nil
}

func (r *Research) taskNew(ctx context.Context, a *pyjson.Object) (any, error) {
	work, via, err := r.working(ctx)
	if err != nil {
		return nil, err
	}
	tell, _ := a.Get("tell").(bool)
	made, err := work.New(ctx, NewTask{Goal: a.Text("goal"), Backtests: a.Get("backtests"), Hours: a.Get("hours"),
		Dollars: a.Get("usd"), Via: via, Follows: a.Text("follows"), Tell: tell})
	if err != nil {
		return nil, err
	}
	return compacted(made), nil
}

func (r *Research) taskNote(ctx context.Context, a *pyjson.Object) (any, error) {
	work, via, err := r.working(ctx)
	if err != nil {
		return nil, err
	}
	noted, err := work.Note(a.Text("task_id"), a.Text("text"), via)
	if err != nil {
		return nil, err
	}
	return compacted(noted), nil
}

func (r *Research) taskTake(ctx context.Context, a *pyjson.Object) (any, error) {
	work, via, err := r.working(ctx)
	if err != nil {
		return nil, err
	}
	taken, err := work.Take(a.Text("task_id"), via)
	if err != nil {
		return nil, err
	}
	return compacted(taken), nil
}

func (r *Research) taskDone(ctx context.Context, a *pyjson.Object) (any, error) {
	work, via, err := r.working(ctx)
	if err != nil {
		return nil, err
	}
	id := a.Text("task_id")
	ended, err := work.Done(id, Ending{Conclusion: a.Text("conclusion"), NextSteps: a.Text("next_steps"),
		RunsKept: listOf(a.Get("runs_kept")), NextHypotheses: listOf(a.Get("next_hypotheses")), Via: via})
	if err != nil {
		return nil, err
	}
	note := "Ended. queued: its next hypotheses the research queue took, as Claude's."
	answer := pyjson.Obj("task", id, "state", ended.Get("state"), "conclusion", ended.Get("conclusion"), "queued", ended.Get("queued"),
		"note", note)
	if pyjson.Truthy(ended.Get("not_queued")) {
		answer.Set("not_queued", ended.Get("not_queued")).Set("note", note+" not_queued: those it did not take (it "+
			"keeps a few of the agent's and Claude's waiting at most): tell the operator, who may file them.")
	}
	return compacted(answer), nil
}
