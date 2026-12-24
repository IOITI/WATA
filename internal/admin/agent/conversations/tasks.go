package conversations

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

func workerOf(task *pyjson.Object) string {
	if worker := task.Text("worker"); worker != "" {
		return worker
	}
	return workerAgent
}

// OnTaskEnded has hook told each time a research task is seen ended (done, ended, stopped, its question unanswered):
// outside the task's lock, an error of it logged, never in the task's way. It may be told twice of one task (a stop, then
// its request's end): it must be idempotent. Said before Run.
func (a *Agent) OnTaskEnded(hook func(id string, task *pyjson.Object) error) {
	a.hooks = append(a.hooks, hook)
}

func (a *Agent) tellEnded(id string, task *pyjson.Object) {
	if task.Len() == 0 || (task.Get("state") != taskDone && task.Get("state") != taskEnded) {
		return
	}
	for _, hook := range a.hooks {
		if err := hook(id, task); err != nil {
			a.Log.Error("AI agent "+id+": what follows a task's end failed", "error", err)
		}
	}
}

// A task's budget, as its meta keeps it.
func budgetOf(task *pyjson.Object) (usd float64, backtests int, hours float64) {
	budget := task.In("budget")
	return orZero(budget.Get("usd")), int(orZero(budget.Get("backtests"))), orZero(budget.Get("hours"))
}

// taskSettings are a task's request's: the agent's own limits, within what is left of the task's.
func (a *Agent) taskSettings(task *pyjson.Object) admin.Settings {
	usd, backtests, _ := budgetOf(task)
	usd = max(0, usd-orZero(task.Get("spent_usd")))
	backtests = max(0, backtests-int(orZero(task.Get("backtests"))))
	settings := a.Settings
	settings.Dollars = pynum.Round(min(settings.Dollars, usd), 2)
	settings.Backtests = min(settings.Backtests, backtests)
	return settings
}

// taskWentOn is wentOn for a caller that does not hold the state.
func (a *Agent) taskWentOn(id string, request int, status, model, effort string) (*pyjson.Object, error) {
	a.state.Lock()
	defer a.state.Unlock()
	return a.wentOn(id, request, status, model, effort)
}

// newest is the last event of a kind that a request wrote.
func newest(events []*pyjson.Object, kind string, request int) *pyjson.Object {
	for _, event := range slices.Backward(events) {
		if event.Get("event") == kind && ofRequest(event, request) {
			return event
		}
	}
	return nil
}

func picked(from *pyjson.Object, keys ...string) *pyjson.Object {
	made := &pyjson.Object{}
	for _, key := range keys {
		made.Set(key, from.Get(key))
	}
	return made
}

func (a *Agent) keptTask(id string, changes *pyjson.Object) (*pyjson.Object, error) {
	meta, err := a.Store.UpdateMeta(id, changes)
	if err != nil {
		return nil, err
	}
	return meta.In("task"), nil
}

// wentOn counts a working task's spending after one of its requests, then asks its next, or ends it with why. A request
// that failed waits for the operator's retry, after which the task goes on. The state is held.
func (a *Agent) wentOn(id string, request int, status, model, effort string) (*pyjson.Object, error) {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, err
	}
	task := meta.In("task").Clone()
	if task == nil {
		return nil, nil
	}
	if task.Get("state") != taskWorking || pyjson.Truthy(task.Get("question")) {
		// Ended, or waiting for the operator's answer to its question (a restart's recovery included).
		return task, nil
	}
	activity, err := a.Store.Read(id, store.Activity)
	if err != nil {
		return nil, err
	}
	task.Set("spent_usd", pynum.Round(orZero(meta.Get("cost_usd")), 6))
	// The agent's runs and Claude's: one budget of backtests.
	used, err := a.backtestsUsed(id, nil)
	if err != nil {
		return nil, err
	}
	task.Set("backtests", used)
	now := a.stamp()
	if workerOf(task) == workerClaude {
		// Claude's: no request of the agent follows (none is asked while Claude works on it).
		return a.keptTask(id, pyjson.Obj("task", task))
	}
	// Claude asked to take it while this request worked.
	handing := pyjson.Truthy(task.Get("handover")) && status != loop.Stopped && now < task.Text("deadline")
	if status == loop.Failed {
		if handing {
			// Claude's at once: nothing is left to take up again.
			return a.handedToClaude(id, task, nil, pyjson.Obj("status", "idle", "error", nil, "retry", false))
		}
		return a.keptTask(id, pyjson.Obj("task", task))
	}
	if done := newest(activity, "task_done", request); done != nil {
		task.Delete("handover")
		task.Set("state", taskDone).Set("ended_at", now).
			Set("conclusion", picked(done, "conclusion", "runs_kept", "next_steps", "next_hypotheses"))
		return a.keptTask(id, pyjson.Obj("task", task))
	}
	asked := newest(activity, "question", request)
	if handing {
		// Before why the agent would stop: Claude spends none of its dollars, and asks its question itself.
		return a.handedToClaude(id, task, asked, nil)
	}
	why, err := a.taskEnds(task, status, now)
	if err != nil {
		return nil, err
	}
	if why != "" {
		task.Delete("handover")
		task.Set("state", taskEnded).Set("ended_at", now).Set("ended_because", why)
		return a.keptTask(id, pyjson.Obj("task", task))
	}
	if asked != nil {
		// It waits for the operator's answer: said on the pages (and on Telegram by the teller), no request asked.
		question := picked(asked, "question", "choices", "why").Set("asked_at", now).Set("request", request)
		task.Set("question", question)
		meta, err := a.Store.UpdateMeta(id, pyjson.Obj("task", task))
		if err != nil {
			return nil, err
		}
		a.asking(id, true)
		a.Publish("agent_question", pyjson.Obj("conversation_id", id, "title", meta.Get("title"),
			"question", question.Get("question")))
		return meta.In("task"), nil
	}
	requests, _ := pyjson.Whole(task.Get("requests"))
	task.Set("requests", max(requests, 1)+1)
	prompt := goingOn(task)
	var updated *pyjson.Object
	err = a.queuing(id, func() error {
		asked, _ := pyjson.Whole(meta.Get("requests"))
		if asked == 0 {
			asked = int64(request) + 1
		}
		updated, err = a.Store.UpdateMeta(id, pyjson.Obj("task", task, "status", "queued", "request", request+1,
			"requests", asked+1, "updated_at", now, "outcome", nil, "error", nil, "retry", false))
		return err
	})
	if err != nil {
		return nil, err
	}
	err = a.askedNow(id, asking{request: request + 1, prompt: prompt, by: "task", model: model, effort: effort})
	return updated.In("task"), err
}

func goingOn(task *pyjson.Object) string {
	usd, backtests, _ := budgetOf(task)
	return prompts.TaskGoingOn(orZero(task.Get("spent_usd")), usd, int(orZero(task.Get("backtests"))), backtests,
		task.Text("deadline"))
}

// taskEnds is why a working task makes no next request, or nothing.
func (a *Agent) taskEnds(task *pyjson.Object, status, now string) (string, error) {
	usd, _, hours := budgetOf(task)
	requests, _ := pyjson.Whole(task.Get("requests"))
	switch {
	case status == loop.Stopped:
		return "stopped by the operator", nil
	case status == loop.Declined:
		return "the model declined to go on", nil
	case orZero(task.Get("spent_usd")) >= usd-taskLeastUSD:
		return "its budget of $" + pynum.Fixed(usd, 2) + " is spent", nil
	case now >= task.Text("deadline"):
		return "its " + pynum.General(hours, 6) + " hours are over", nil
	case max(requests, 1) >= maxTaskRequests:
		return "it made " + strconv.Itoa(maxTaskRequests) + " requests, the most a task makes", nil
	}
	err := a.checkRoom()
	if refuse.Is(err, refuse.NotPossible) {
		return err.Error(), nil
	}
	return "", err
}

// WaitingQuestions are the research tasks that wait for the operator's answer: their conversation, title and question.
func (a *Agent) WaitingQuestions(context.Context) ([]*pyjson.Object, error) {
	a.lock.Lock()
	ids := make([]string, 0, len(a.questions))
	for id := range a.questions {
		ids = append(ids, id)
	}
	a.lock.Unlock()
	slices.Sort(ids)
	var found []*pyjson.Object
	for _, id := range ids {
		meta, err := a.Store.Meta(id)
		if errors.Is(err, store.ErrUnknown) {
			a.asking(id, false)
			continue
		}
		if err != nil {
			return nil, err
		}
		if question := meta.In("task").In("question"); question.Len() > 0 {
			one := pyjson.Obj("conversation", id, "title", meta.Get("title"))
			for key, value := range question.All() {
				one.Set(key, value)
			}
			found = append(found, one)
		}
	}
	return found, nil
}

// AnswerQuestion takes the operator's answer to a task's question: the task goes on, its next request starting with it,
// its deadline moved by the time it waited.
func (a *Agent) AnswerQuestion(id, answer, by string) (*pyjson.Object, error) {
	if err := a.checkRoom(); err != nil {
		return nil, err
	}
	said := pytext.Strip(answer)
	if said == "" || pytext.Len(answer) > maxAnswer {
		return nil, refuse.Invalidf("An answer is a few words, %s characters at most", pynum.GroupedInt(maxAnswer))
	}
	a.state.Lock()
	defer a.state.Unlock()
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, err
	}
	task := meta.In("task").Clone()
	question := task.In("question")
	if task.Get("state") != taskWorking || question.Len() == 0 {
		return nil, refuse.NotPossiblef("No question of this task waits for an answer")
	}
	now := a.clock()
	stamped := store.Stamp(now)
	since, err := seconds(question.Text("asked_at"))
	if err != nil {
		return nil, err
	}
	deadline, err := seconds(task.Text("deadline"))
	if err != nil {
		return nil, err
	}
	task.Set("deadline", store.Stamp(deadline+max(0, now-since)))
	task.Set("question", nil)
	answered := question.Clone().Set("answer", said).Set("answered_at", stamped).Set("by", pyjson.TextOrNull(by))
	task.Set("answers", append(slices.Clone(task.List("answers")), answered))
	requests, _ := pyjson.Whole(task.Get("requests"))
	task.Set("requests", max(requests, 1)+1)
	prompt := goingOn(task) + "\n\nThe operator answered your question (" + pytext.Str(question.Get("question")) +
		"): " + said
	model, effort := a.keptChoice(meta)
	previous, _ := pyjson.Whole(meta.Get("request"))
	request := int(previous) + 1
	var updated *pyjson.Object
	err = a.queuing(id, func() error {
		count, _ := pyjson.Whole(meta.Get("requests"))
		if count == 0 {
			count = int64(request)
		}
		updated, err = a.Store.UpdateMeta(id, pyjson.Obj("task", task, "status", "queued", "request", request,
			"requests", count+1, "updated_at", stamped, "outcome", nil, "error", nil, "retry", false))
		return err
	})
	if err != nil {
		return nil, err
	}
	a.asking(id, false)
	err = a.askedNow(id, asking{request: request, prompt: prompt, by: "task", model: model, effort: effort})
	return updated, err
}

// questionsKept ends the task of a question unanswered for too long, and Claude's tasks past their deadline and its
// grace, until ctx ends.
func (a *Agent) questionsKept(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(questionLook):
		}
		if _, err := a.ExpireQuestions(); err != nil {
			a.Log.Error("The AI agent could not look at the questions its tasks ask", "error", err)
		}
		if _, err := a.ExpireClaudeTasks(); err != nil {
			a.Log.Error("The AI agent could not look at the tasks Claude works on", "error", err)
		}
	}
}

// ExpireQuestions ends the tasks whose question waited too long, and gives their conversations.
func (a *Agent) ExpireQuestions() ([]string, error) {
	var ended []string
	limit := store.Stamp(a.clock() - questionWaitHours*3600)
	waiting, err := a.WaitingQuestions(context.Background())
	if err != nil {
		return nil, err
	}
	for _, one := range waiting {
		if one.Text("asked_at") > limit {
			continue
		}
		id := one.Text("conversation")
		why := "your answer to its question did not come in " + strconv.Itoa(questionWaitHours) + " hours"
		meta, task, err := a.expireQuestion(id, one.Text("asked_at"), why)
		if err != nil {
			return ended, err
		}
		if task == nil {
			continue
		}
		a.tellEnded(id, task)
		a.Publish("agent_finished", pyjson.Obj("conversation_id", id, "title", meta.Get("title"), "outcome", "done",
			"detail", nil, "cost_usd", 0.0, "task", taskEnded, "task_detail", why))
		ended = append(ended, id)
	}
	return ended, nil
}

func (a *Agent) expireQuestion(id, askedAt, why string) (meta, task *pyjson.Object, err error) {
	a.state.Lock()
	defer a.state.Unlock()
	if meta, err = a.Store.Meta(id); err != nil {
		return nil, nil, err
	}
	task = meta.In("task").Clone()
	if task.Get("state") != taskWorking || task.In("question").Get("asked_at") != askedAt {
		return nil, nil, nil // answered, or stopped, since it was listed
	}
	task.Set("state", taskEnded).Set("ended_at", a.stamp()).Set("ended_because", why)
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("task", task)); err != nil {
		return nil, nil, err
	}
	a.asking(id, false)
	return meta, task, nil
}

// StopTask ends a task at the operator's word: no request follows; the one under way stops between two tool calls.
func (a *Agent) StopTask(id, by string) (*pyjson.Object, error) {
	meta, err := func() (*pyjson.Object, error) {
		a.state.Lock()
		defer a.state.Unlock()
		meta, err := a.Store.Meta(id)
		if err != nil {
			return nil, err
		}
		task := meta.In("task").Clone()
		if task.Len() == 0 {
			return nil, refuse.Invalidf("This conversation is not a research task")
		}
		if task.Get("state") != taskWorking {
			return nil, refuse.NotPossiblef("This task has ended already")
		}
		task.Set("state", taskEnded).Set("ended_at", a.stamp()).Set("ended_because", "stopped by the operator").
			Set("stopped_by", pyjson.TextOrNull(by)).Set("question", nil).Set("handover", nil)
		if meta, err = a.Store.UpdateMeta(id, pyjson.Obj("task", task)); err != nil {
			return nil, err
		}
		a.asking(id, false)
		if isUnderWay(meta.Get("status")) {
			if _, err := a.Stop(id); err != nil {
				return nil, err
			}
		}
		return meta, nil
	}()
	if err != nil {
		return nil, err
	}
	a.tellEnded(id, meta.In("task"))
	a.changed(id)
	return meta, nil
}

// Task is a research task asked of the agent.
type Task struct {
	Goal, By      string
	Subject       *pyjson.Object // nil for none
	Budget        *pyjson.Object // usd, backtests, hours
	Model, Effort string         // empty for the agent's own
	Attach        []*pyjson.Object
	Hypothesis    *pyjson.Object // the research queue's one it works, nil without one
}

// CreateTask makes a conversation the agent works on alone, request after request, within its budget (dollars,
// backtests, hours: each at most the settings') and the month's.
func (a *Agent) CreateTask(ctx context.Context, task Task) (*pyjson.Object, error) {
	goal, err := checkedPrompt(task.Goal)
	if err != nil {
		return nil, err
	}
	usd, backtests, hours, err := a.taskBudget(task.Budget)
	if err != nil {
		return nil, err
	}
	now := a.clock()
	kept := pyjson.Obj(
		"goal", goal, "budget", pyjson.Obj("usd", usd, "backtests", backtests, "hours", hours), "state", taskWorking,
		"started_at", store.Stamp(now), "deadline", store.Stamp(now+float64(hours*3600)), "spent_usd", 0.0, "backtests", 0,
		"requests", 1, "by", pyjson.TextOrNull(task.By), "ended_at", nil, "ended_because", nil, "conclusion", nil,
	)
	if task.Hypothesis != nil {
		kept.Set("hypothesis", picked(task.Hypothesis, "id", "title", "family"))
	}
	return a.Create(ctx, Ask{
		Subject: task.Subject, Prompt: prompts.TaskOpening(goal, usd, backtests, kept.Text("deadline")), By: task.By,
		Model: task.Model, Effort: task.Effort, Attach: task.Attach, task: kept,
	})
}

// number is a budget's number: a whole one or not, never a yes or a no.
func number(value any) (float64, bool) {
	if _, is := value.(bool); is {
		return 0, false
	}
	return pyjson.Number(value)
}

func isWhole(value any) bool {
	_, yes := value.(bool)
	return !yes && pyjson.IsInt(value)
}

func (a *Agent) taskBudget(budget *pyjson.Object) (usd float64, backtests int, hours float64, err error) {
	settings := a.Settings
	if budget == nil {
		return 0, 0, 0, refuse.Invalidf("A task's budget is its dollars, backtests and hours")
	}
	usd, is := number(budget.Get("usd"))
	if !is || !(0.5 <= usd && usd <= settings.TaskDollars) {
		return 0, 0, 0, refuse.Invalidf("%s", "A task's dollars are from $0.50 to $"+pynum.Fixed(settings.TaskDollars, 2)+
			" (max_task_usd)")
	}
	count, is := number(budget.Get("backtests"))
	if !is || !isWhole(budget.Get("backtests")) || !(0 <= count && count <= float64(settings.TaskBacktests)) {
		return 0, 0, 0, refuse.Invalidf("A task's backtests are from 0 to %d (max_task_backtests)", settings.TaskBacktests)
	}
	hours, is = number(budget.Get("hours"))
	if !is || !(0.5 <= hours && hours <= settings.TaskHours) {
		return 0, 0, 0, refuse.Invalidf("%s", "A task's hours are from 0.5 to "+pynum.General(settings.TaskHours, 6)+
			" (max_task_hours)")
	}
	return pynum.Round(usd, 2), int(count), hours, nil
}
