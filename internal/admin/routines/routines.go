// Package routines is the research tasks of the AI agent that come back by themselves: a goal and a budget, each trading
// day once its hours are over, or each week at a weekday and time of the trading timezone, max_routines at most. A look
// every five minutes starts the first one due whose last task has ended, the market closed; each look takes one, its
// turn kept so that it starts once a turn. The research autopilot's works the research queue's next hypothesis.
package routines

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// Tick is how often a routine due is looked for.
	Tick = 5 * time.Minute
	// Ready is how long a look waits for the agent's tools to start.
	Ready = 10 * time.Second
	// With the queue empty, a look costs half a dollar and an hour at most of the routine's own.
	fallbackDollars = 0.5
	fallbackHours   = 1.0
)

// Task is a research task asked of the agent.
type Task struct {
	Goal, By      string
	Budget        *pyjson.Object // usd, backtests, hours
	Model, Effort any            // a text, or nil for the agent's own
	Hypothesis    *pyjson.Object // the queue's one it works, nil without one
}

// Agent is what the routines ask of the AI agent. A task refused because nothing new may start (paused, without a key,
// the month spent) is a NotPossible refusal; a conversation that is not there a NotFound one.
type Agent interface {
	Ready() bool
	Conversation(ctx context.Context, id string) (*pyjson.Object, error)
	CreateTask(ctx context.Context, task Task) (string, error)
}

// Routines starts them.
type Routines struct {
	Store  *Store
	Agent  Agent
	Config string // config.json
	Now    func() time.Time
	Log    *slog.Logger // under src.admin.agent_routines

	// Teller says a routine's task at its end; Queue is the research queue the autopilot works. Either may be nil.
	Teller *teller.Teller
	Queue  *queue.Queue
	// Experiments gives the experiment journal's, as the pages read them; nil without a journal.
	Experiments func() ([]*pyjson.Object, error)
	// Tired gives the families tried long with nothing that held, which wait; nil for none.
	Tired func(context.Context) (map[string]bool, error)

	// starting is held from the look at a routine's last task to the writing of its next: asked by hand as its hour comes,
	// Python may start it twice, two paid tasks.
	starting sync.Mutex
}

// Keep looks every five minutes, once the agent's tools started, until ctx is done.
func (r *Routines) Keep(ctx context.Context) {
	for {
		wait := Ready
		if r.Agent.Ready() {
			wait = Tick
			if _, err := r.CatchUp(ctx); err != nil && ctx.Err() == nil {
				r.Log.Warn(fmt.Sprintf("The AI agent's routines could not catch up: %v", err))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func underWay(status any) bool {
	return status == "queued" || status == "running" || status == "waiting"
}

func lastRun(routine *pyjson.Object) *pyjson.Object {
	if runs := routine.List("runs"); len(runs) > 0 {
		run, _ := runs[0].(*pyjson.Object)
		return run
	}
	return nil
}

func (r *Routines) working(ctx context.Context, routine *pyjson.Object) bool {
	last := lastRun(routine).Get("conversation")
	if !pyjson.Truthy(last) {
		return false
	}
	said, err := r.Agent.Conversation(ctx, pytext.Str(last))
	if err != nil {
		return false
	}
	return said.In("task").Get("state") == "working" || underWay(said.Get("status"))
}

func flag(of *pyjson.Object, key string) bool { return !of.Has(key) || pyjson.Truthy(of.Get(key)) }

// CatchUp settles what a restart left taken, then starts the first routine due, the market closed: its conversation, ""
// when none.
func (r *Routines) CatchUp(ctx context.Context) (string, error) {
	if err := r.SettleTaken(ctx); err != nil {
		r.Log.Warn(fmt.Sprintf("The research queue's hypotheses taken could not be settled: %v", err))
	}
	now := r.Now()
	config, err := jsonfile.Object(r.Config)
	if err != nil {
		return "", err
	}
	if hours.MarketOpen(config, now) {
		return "", nil
	}
	for _, one := range r.Store.read() {
		routine, _ := one.(*pyjson.Object)
		if !flag(routine, "enabled") {
			continue
		}
		moment, due, err := DueMoment(routine.In("schedule"), config, now)
		if err != nil {
			return "", err
		}
		if !due {
			continue
		}
		started, err := r.take(ctx, routine.Text("id"), stamp(moment))
		if err != nil || started != "" {
			return started, err
		}
	}
	return "", nil
}

// take starts a routine whose turn has come, unless it had it already or its last task still works.
func (r *Routines) take(ctx context.Context, id, turn string) (string, error) {
	r.starting.Lock()
	defer r.starting.Unlock()
	routine, err := r.Store.Find(id)
	if refuse.Is(err, refuse.NotFound) {
		return "", nil // removed meanwhile
	}
	if err != nil {
		return "", err
	}
	if last, _ := lastRun(routine).Get("turn").(string); last >= turn || !flag(routine, "enabled") || r.working(ctx, routine) {
		return "", nil
	}
	return r.Start(ctx, routine, turn)
}

// hypothesisSaid is the research queue's hypothesis as an autopilot task's goal names it.
func hypothesisSaid(item *pyjson.Object) string {
	whose := "filed by an earlier task"
	if item.Get("by") == queue.Operator {
		whose = "the operator"
	}
	said := []string{fmt.Sprintf("The hypothesis (%s, %s): %s", whose, item.Text("id"), pytext.Str(item.Get("title"))),
		pytext.Str(item.Get("hypothesis")), "Its family: " + pytext.Str(item.Get("family"))}
	if why := item.Get("rationale"); pyjson.Truthy(why) {
		said = append(said, "What it comes from: "+pytext.Str(why))
	}
	var shown []string
	for _, criterion := range item.Objects("criteria") {
		bound := "at most"
		if criterion.Get("bound") == "at_least" {
			bound = "at least"
		}
		shown = append(shown, pytext.Str(criterion.Get("figure"))+" "+bound+" "+pytext.Str(criterion.Get("value")))
	}
	if len(shown) > 0 {
		said = append(said, "What a run must show: "+strings.Join(shown, "; "))
	}
	var days []string
	for _, day := range item.List("motivated_by") {
		days = append(days, pytext.Str(day))
	}
	if len(days) > 0 {
		said = append(said, "The days it came from: "+strings.Join(days, ", "))
	}
	return strings.Join(said, "\n")
}

// fallbackBudget is an empty queue's look: no backtest, half a dollar and an hour at most of the routine's own.
func fallbackBudget(budget *pyjson.Object) *pyjson.Object {
	usd, _ := pyjson.Real(budget.Get("usd"))
	hours, _ := pyjson.Real(budget.Get("hours"))
	var dollars, long any = fallbackDollars, fallbackHours
	// The lesser of the two, as it is written.
	if usd < fallbackDollars {
		dollars = budget.Get("usd")
	}
	if hours < fallbackHours {
		long = budget.Get("hours")
	}
	return pyjson.Obj("usd", dollars, "backtests", int64(0), "hours", long)
}

// Start starts a routine's task now (its turn, or "" for Run now): its conversation, "" when held back. The autopilot's
// works the research queue's next hypothesis, taken before the task is asked and put back if it is refused; with the
// queue empty, a look that runs nothing and fills it.
func (r *Routines) Start(ctx context.Context, routine *pyjson.Object, turn string) (string, error) {
	goal, budget := routine.Text("goal"), routine.In("budget")
	var item *pyjson.Object
	autopilot := routine.Get("kind") == Autopilot && r.Queue != nil
	if autopilot {
		var tired map[string]bool
		var err error
		if r.Tired != nil {
			if tired, err = r.Tired(ctx); err != nil {
				return "", err
			}
		}
		if item, err = r.Queue.TakeNext(tired); err != nil {
			return "", err
		}
		if item != nil {
			// Its first line names the hypothesis: the task's title, on Activity and on Telegram.
			goal = "The research queue's next hypothesis: " + pytext.Str(item.Get("title")) + "\n\n" + goal + "\n\n" +
				hypothesisSaid(item)
		} else {
			goal, budget = fallbackGoal, fallbackBudget(budget)
		}
	}
	id := routine.Text("id")
	conversation, err := r.Agent.CreateTask(ctx, Task{Goal: goal, By: "routine:" + id, Budget: budget,
		Model: routine.Get("model"), Effort: routine.Get("effort"), Hypothesis: item})
	if err != nil {
		if item != nil {
			if back := r.Queue.PutBack(item.Text("id")); back != nil {
				return "", back
			}
		}
		if refuse.Is(err, refuse.NotPossible) {
			// Paused, without a key, the month spent: asked again at the next look.
			r.Log.Info(fmt.Sprintf("The routine %s waits: %v", pytext.Str(routine.Get("name")), err))
			return "", nil
		}
		return "", err
	}
	if item != nil {
		if err := r.Queue.Started(item.Text("id"), conversation); err != nil {
			return "", err
		}
	}
	now := stamp(r.Now())
	if turn == "" {
		turn = stamp(r.Now())
	}
	run := pyjson.Obj("at", now, "conversation", conversation, "turn", turn)
	if autopilot {
		var hypothesis any
		if item != nil {
			hypothesis = pyjson.Obj("id", item.Get("id"), "title", item.Get("title"))
		}
		run.Set("hypothesis", hypothesis)
	}
	if err := r.Store.Ran(id, run); err != nil {
		return "", err
	}
	if flag(routine, "telegram") && r.Teller != nil {
		if _, err := r.Teller.Add(teller.Note{Conversation: conversation, Kind: teller.Routine,
			Label: pytext.Str(routine.Get("name"))}); err != nil {
			return "", err
		}
	}
	return conversation, nil
}

// RunNow starts a routine's task whatever the hour.
func (r *Routines) RunNow(ctx context.Context, id string) (string, error) {
	r.starting.Lock()
	defer r.starting.Unlock()
	routine, err := r.Store.Find(id)
	if err != nil {
		return "", err
	}
	if r.working(ctx, routine) {
		return "", refuse.NotPossiblef("Its last task still works: stop it first, or wait for its end")
	}
	started, err := r.Start(ctx, routine, "")
	if err == nil && started == "" {
		err = refuse.NotPossiblef("The agent cannot start a task now: paused, without a key, or the month's budget spent")
	}
	return started, err
}

// experimentOf is the newest experiment a task opened: made_via its conversation (the agent's), or opened for it by
// Claude from outside WATA (task); nil without one.
func (r *Routines) experimentOf(conversation string) (*pyjson.Object, error) {
	if r.Experiments == nil {
		return nil, nil
	}
	experiments, err := r.Experiments()
	if err != nil {
		return nil, err
	}
	var made *pyjson.Object
	for _, experiment := range experiments {
		if experiment.Get("made_via") == "agent:"+conversation || experiment.Get("task") == conversation {
			made = experiment
		}
	}
	return made, nil
}

// TaskEnded settles the queue's hypothesis a task that ended took, with the experiment it made and what it concluded,
// and files the hypotheses it left as its own. It is told at a task's end, and again at a look that finds one ended:
// a hypothesis is settled once, and one filed again by the same conversation is the one already there.
func (r *Routines) TaskEnded(conversation string, task *pyjson.Object) error {
	if r.Queue == nil {
		return nil
	}
	conclusion := task.In("conclusion")
	experiment, err := r.experimentOf(conversation)
	if err != nil {
		return err
	}
	var said any
	if task.Get("state") == "done" {
		said = conclusion.Get("conclusion")
	} else {
		reason := "ended"
		if why := task.Get("ended_because"); pyjson.Truthy(why) {
			reason = pytext.Str(why)
		}
		said = "The task ended before a conclusion: " + reason
	}
	settled := queue.Settled{Done: true, Experiment: experiment.Text("id")}
	if pyjson.Truthy(said) {
		settled.Conclusion = pytext.Str(said)
	}
	if _, err := r.Queue.Settle(conversation, settled); err != nil {
		return err
	}
	today := pytime.DateOf(r.Now().UTC()).Add(1)
	// Claude's conclusion (claude:<its token>) or the agent's: the hypotheses filed as theirs.
	by := "agent:" + conversation
	if from, is := conclusion.Get("by").(string); is && strings.HasPrefix(from, "claude:") {
		by = from
	}
	for _, one := range conclusion.List("next_hypotheses") {
		fields, _ := one.(*pyjson.Object)
		_, _, err := r.Queue.Add(fields, queue.Filed{By: by, Conversation: conversation, Today: today})
		if refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible) {
			r.Log.Info(fmt.Sprintf("A hypothesis of task %s was not filed: %v", conversation, err))
		} else if err != nil {
			return err
		}
	}
	return nil
}

// SettleTaken is what a restart left: a hypothesis taken whose task never started waits again; one whose task ended (or
// was removed) is settled.
func (r *Routines) SettleTaken(ctx context.Context) error {
	if r.Queue == nil {
		return nil
	}
	if _, err := r.Queue.StaleStarts(); err != nil {
		return err
	}
	for _, item := range r.Queue.Taken() {
		conversation := item.Get("conversation")
		if !pyjson.Truthy(conversation) {
			continue
		}
		said, err := r.Agent.Conversation(ctx, pytext.Str(conversation))
		if refuse.Is(err, refuse.NotFound) {
			// Removed with its conversation: its work is gone, it waits again.
			if err := r.Queue.PutBack(item.Text("id")); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		task := said.In("task")
		if state := task.Get("state"); state == "done" || state == "ended" {
			if err := r.TaskEnded(pytext.Str(conversation), task); err != nil {
				return err
			}
		}
	}
	return nil
}
