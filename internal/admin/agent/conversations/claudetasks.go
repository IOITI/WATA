package conversations

// Claude's side of the research tasks, from outside WATA (the MCP endpoint). Claude does the work with the endpoint's
// own tools; the agent runs no loop for it and nothing is asked of the Claude API. What Claude does goes into the
// conversation's journal, "claude". The agent is told what Claude did once, whichever request comes next.

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// Tasks Claude works on at once: another waits for one of them to be concluded.
	maxClaudeWorking  = 5
	maxNote           = 4_000
	maxNotes          = 200
	maxConclusion     = 4_000
	maxNextSteps      = 2_000
	maxRunsKept       = 20
	maxNextHypotheses = 3
	// A task of Claude's past its deadline: no backtest more, and this long to conclude it before it ends by itself.
	claudeGrace = 30 * 60
	// What one answer of task_get holds, under what the endpoint gives: a page of tasks, of notes or of the agent's
	// requests stops at pageChars; a task whole shows its longer texts cut at the first of taskShown with which it holds
	// in taskChars (its goal and its conclusion are never cut).
	tasksListed       = 20
	goalListed        = 200
	pageEntries       = 8
	pageChars         = 26_000
	promptShown       = 500
	answerShown       = 4_000
	taskChars         = 30_000
	runsListed        = 60
	experimentsListed = 12
)

var (
	taskShown = []int{1_500, 400, 100}
	runForm   = regexp.MustCompile(`^\p{Nd}{8}-\p{Nd}{6}-[0-9a-f]{6}$`)
	taskParts = []string{"task", "notes", "requests", "brief"}
)

func claudeBy(via string) string {
	if via == "" {
		via = "claude"
	}
	return "claude:" + via
}

func cut(text any, most int) any {
	if text == nil {
		return nil
	}
	said := pytext.Str(text)
	if utf8.RuneCountInString(said) <= most {
		return said
	}
	return pytext.Head(said, most-1) + "…"
}

func size(value any) int {
	return utf8.RuneCount(pyjson.MustMarshal(value, pyjson.Style{Compact: true, Unicode: true}))
}

// pageOf gives the entries from offset, most at most and pageChars of them (one at least), and where the next page
// starts.
func pageOf(entries []*pyjson.Object, offset, most int) (page []any, following any) {
	page = []any{}
	room := pageChars
	for _, entry := range entries[min(offset, len(entries)):min(offset+most, len(entries))] {
		room -= size(entry)
		if len(page) > 0 && room < 0 {
			break
		}
		page = append(page, entry)
	}
	if next := offset + len(page); next < len(entries) {
		return page, next
	}
	return page, nil
}

func (a *Agent) clean(text, what string) (string, error) {
	if a.Redact(text) != text {
		return "", refuse.Invalidf("%s", what+" holds nothing shaped like a key, a token or a password: it reaches the agent")
	}
	return text, nil
}

func claudeRuns(lines []*pyjson.Object) []any {
	runs := []any{}
	for _, line := range lines {
		if line.Get("event") == "run" && pyjson.Truthy(line.Get("run")) {
			runs = append(runs, line.Get("run"))
		}
	}
	return runs
}

// untold is what Claude did that no request of the agent's was told yet.
func untold(meta *pyjson.Object, lines []*pyjson.Object) []*pyjson.Object {
	told, _ := pyjson.Whole(meta.Get("claude_told"))
	return lines[min(max(int(told), 0), len(lines)):]
}

// taskMeta is a research task's meta and task (a copy), refused in words for an id that names none.
func (a *Agent) taskMeta(id string) (meta, task *pyjson.Object, err error) {
	if !store.IsConversationID(id) {
		return nil, nil, refuse.Invalidf("A task's id is its conversation's (YYYYMMDD-HHMMSS-xxxxxx), as task_get lists them")
	}
	meta, err = a.Store.Meta(id)
	if errors.Is(err, store.ErrUnknown) {
		return nil, nil, refuse.Invalidf("%s", "No research task "+id+": task_get lists them")
	}
	if err != nil {
		return nil, nil, err
	}
	if meta.In("task").Len() == 0 {
		return nil, nil, refuse.Invalidf("%s", id+" is a conversation, not a research task")
	}
	return meta, meta.In("task").Clone(), nil
}

func (a *Agent) claudeLines(id string) ([]*pyjson.Object, error) {
	lines, err := a.Store.Read(id, store.Claude)
	if errors.Is(err, store.ErrUnknown) {
		return nil, nil
	}
	return lines, err
}

// backtestsUsed counts the task's runs, the agent's and Claude's together; lines are Claude's, read when nil.
func (a *Agent) backtestsUsed(id string, lines []*pyjson.Object) (int, error) {
	activity, err := a.Store.Read(id, store.Activity)
	if err != nil {
		return 0, err
	}
	if lines == nil {
		if lines, err = a.claudeLines(id); err != nil {
			return 0, err
		}
	}
	used := len(claudeRuns(lines))
	for _, event := range activity {
		if event.Get("event") == "run" {
			used++
		}
	}
	return used, nil
}

// said is a task in a few lines: what a list of them says, and the head of one read whole.
func (a *Agent) said(meta, task *pyjson.Object, used int) (*pyjson.Object, error) {
	budget := task.In("budget")
	if budget == nil {
		budget = &pyjson.Object{}
	}
	var hoursLeft any
	if pyjson.Truthy(task.Get("deadline")) {
		deadline, err := seconds(task.Text("deadline"))
		if err != nil {
			return nil, err
		}
		hoursLeft = pynum.Round(max(0.0, deadline-a.clock())/3600, 2)
	}
	by := task.Get("by")
	if !pyjson.Truthy(by) {
		by = meta.Get("by")
	}
	return pyjson.Obj(
		"id", meta.Get("id"), "title", meta.Get("title"), "goal", cut(task.Get("goal"), goalListed),
		"state", task.Get("state"), "worker", workerOf(task),
		"claude", task.Get("claude"), "handover", task.Get("handover"),
		"created_at", meta.Get("created_at"), "by", by,
		"budget", budget, "spent_usd", pynum.Round(orZero(meta.Get("cost_usd")), 4), "backtests_used", used,
		"backtests_left", max(0, int(orZero(budget.Get("backtests")))-used),
		"deadline", task.Get("deadline"),
		"hours_left", hoursLeft,
		"ended_at", task.Get("ended_at"), "ended_because", task.Get("ended_because"),
		"question", task.In("question").Get("question"),
		// The research queue's, which the autopilot's task took.
		"hypothesis", task.In("hypothesis").Get("title"),
		"follows", task.Get("follows"), "followed_by", task.Get("followed_by"),
	), nil
}

// ClaudeTasks are the research tasks, the newest changed first, a page at a time: each in a few lines, with what a new
// one may ask.
func (a *Agent) ClaudeTasks(offset int) (*pyjson.Object, error) {
	offset = max(0, offset)
	metas, err := a.Store.Metas()
	if err != nil {
		return nil, err
	}
	tasks := []*pyjson.Object{}
	for _, meta := range metas {
		task := meta.In("task")
		if task.Len() == 0 {
			continue
		}
		said, err := a.said(meta, task, int(orZero(task.Get("backtests"))))
		if err != nil {
			return nil, err
		}
		kept := &pyjson.Object{}
		for key, value := range said.All() {
			if value != nil {
				kept.Set(key, value)
			}
		}
		tasks = append(tasks, kept)
	}
	listed, following := pageOf(tasks, offset, tasksListed)
	settings := a.Settings
	return pyjson.Obj("total", len(tasks), "offset", offset, "tasks", listed, "next_offset", following,
		"a_task_may_ask", pyjson.Obj("backtests", settings.TaskBacktests, "hours", settings.TaskHours,
			"usd", settings.TaskDollars)), nil
}

// claudeSaid is what Claude did on a task that is over, for the operator's next question in its conversation, and what
// its meta keeps of it: nothing when the agent was told, or when no task is there.
func (a *Agent) claudeSaid(meta *pyjson.Object) (string, *pyjson.Object, error) {
	task := meta.In("task")
	if task.Len() == 0 {
		return "", nil, nil
	}
	lines, err := a.claudeLines(meta.Text("id"))
	if err != nil {
		return "", nil, err
	}
	fresh := untold(meta, lines)
	if len(fresh) == 0 {
		return "", nil, nil
	}
	request, _ := pyjson.Whole(meta.Get("request"))
	return prompts.ClaudeEnded(task, fresh, request < 0), pyjson.Obj("claude_told", len(lines)), nil
}

func (a *Agent) experimentsOf(id string) []any {
	found := []any{}
	if a.Experiments == nil {
		return found
	}
	experiments, err := a.Experiments()
	if err != nil {
		a.Log.Error("Research task "+id+": its experiments could not be read", "error", err)
		return found
	}
	for _, one := range experiments {
		if one.Get("task") != id && one.Get("made_via") != "agent:"+id {
			continue
		}
		found = append(found, picked(one, "id", "title", "family", "verdict", "opened_at").
			Set("runs", len(one.List("runs"))).Set("candidate", one.Get("candidate")))
	}
	return found
}

// briefOf is what the research so far says, as the agent is told it at a task's first request; nil when it cannot be.
func (a *Agent) briefOf(ctx context.Context, meta *pyjson.Object) any {
	if a.Brief == nil {
		return nil
	}
	text, err := a.Brief(ctx, meta)
	if err != nil {
		a.Log.Error("Research task "+meta.Text("id")+": the research brief could not be made", "error", err)
		return nil
	}
	return text
}

// ClaudeTask is a task whole, a part at a time: "task" its brief, budget, worker, runs, experiments, question and
// conclusion with Claude's newest notes and the agent's last answer; "notes" Claude's notes, newest first, a page at a
// time; "requests" the agent's requests with their answers, newest first; "brief" what the research so far says.
func (a *Agent) ClaudeTask(ctx context.Context, id, part string, offset int) (*pyjson.Object, error) {
	if !slices.Contains(taskParts, part) {
		return nil, refuse.Invalidf("%s", "part is one of "+strings.Join(taskParts, ", "))
	}
	meta, task, err := a.taskMeta(id)
	if err != nil {
		return nil, err
	}
	lines, err := a.claudeLines(id)
	if err != nil {
		return nil, err
	}
	offset = max(0, offset)
	if part == "brief" {
		text := a.briefOf(ctx, meta)
		note := "No research brief here."
		if pyjson.Truthy(text) {
			note = "What the research so far says (families, experiments and how they held, the queue), as " +
				"the agent is told it at a task's first request."
		}
		return pyjson.Obj("id", id, "brief", text, "note", note), nil
	}
	notes := []*pyjson.Object{}
	for _, line := range slices.Backward(lines) {
		if line.Get("event") == "note" {
			notes = append(notes, picked(line, "at", "via", "text"))
		}
	}
	if part == "notes" {
		page, following := pageOf(notes, offset, pageEntries)
		return pyjson.Obj("id", id, "total", len(notes), "offset", offset, "notes", page, "next_offset", following), nil
	}
	conversation, err := a.Conversation(ctx, id)
	if err != nil {
		return nil, err
	}
	asked := conversation.Objects("requests")
	requests := []*pyjson.Object{}
	for _, request := range slices.Backward(asked) {
		requests = append(requests, requestSaid(request))
	}
	if part == "requests" {
		page, following := pageOf(requests, offset, pageEntries)
		return pyjson.Obj("id", id, "total", len(requests), "offset", offset, "requests", page, "next_offset", following), nil
	}
	experiments, runs := a.experimentsOf(id), claudeRuns(lines)
	used, err := a.backtestsUsed(id, lines)
	if err != nil {
		return nil, err
	}
	said, err := a.said(meta, task, used)
	if err != nil {
		return nil, err
	}
	// A question the agent asked in the request after which Claude took the task: Claude's to ask in its chat.
	var taken *pyjson.Object
	for _, line := range slices.Backward(lines) {
		if line.Get("event") == "took" {
			taken = line
			break
		}
	}
	var answer *pyjson.Object
	for _, shown := range taskShown {
		var last any
		if len(requests) > 0 {
			last = requests[0].Clone().Set("answer", cut(requests[0].Get("answer"), shown))
		}
		newestNotes := []any{}
		for _, note := range notes[:min(3, len(notes))] {
			newestNotes = append(newestNotes, note.Clone().Set("text", cut(note.Get("text"), shown)))
		}
		answers := []any{}
		given := task.Objects("answers")
		for _, each := range given[max(0, len(given)-3):] {
			answers = append(answers, pyjson.Obj("question", cut(each.Get("question"), shown),
				"answer", cut(each.Get("answer"), shown)))
		}
		answer = said.Clone().Set("goal", task.Get("goal")).
			Set("notes", newestNotes).Set("notes_total", len(notes)).
			Set("claude_runs", runs[max(0, len(runs)-runsListed):]).
			Set("agent", pyjson.Obj("requests", len(requests), "last", last)).
			Set("agent_asked", taken.Get("question")).
			Set("experiments", experiments[max(0, len(experiments)-experimentsListed):]).
			Set("experiments_total", len(experiments)).
			Set("answers", answers).
			Set("conclusion", concluded(task.In("conclusion"), shown)).
			Set("next", nextSaid(task))
		if size(answer) <= taskChars {
			break
		}
	}
	return answer, nil
}

func concluded(conclusion *pyjson.Object, shown int) any {
	if conclusion.Len() == 0 {
		return nil
	}
	hypotheses := []any{}
	for _, each := range conclusion.Objects("next_hypotheses") {
		hypotheses = append(hypotheses, pyjson.Obj("title", each.Get("title"), "family", each.Get("family"),
			"hypothesis", cut(each.Get("hypothesis"), shown)))
	}
	return conclusion.Clone().Set("next_hypotheses", hypotheses)
}

func requestSaid(request *pyjson.Object) *pyjson.Object {
	runs := any(request.List("runs"))
	if len(request.List("runs")) == 0 {
		runs = []any{}
	}
	return pyjson.Obj(
		"asked_at", request.Get("asked_at"), "status", request.Get("status"), "by", request.Get("by"),
		"prompt", cut(request.Get("prompt"), promptShown), "runs", runs,
		"answer", cut(request.In("answer").Get("text"), answerShown),
		"cost_usd", request.Get("cost_usd"),
	)
}

func nextSaid(task *pyjson.Object) string {
	switch {
	case task.Get("state") != taskWorking:
		return "Ended: it is never taken up again. task_new with follows starts one after it."
	case pyjson.Truthy(task.Get("question")):
		return "It waits for the operator's answer to its question, on its page."
	case workerOf(task) == workerAgent && pyjson.Truthy(task.Get("handover")):
		return "Yours once the agent's request under way ends: read it again then."
	case workerOf(task) == workerAgent:
		return "The AI agent works on it: task_take takes it between two of its requests."
	}
	return "Yours: backtest_start and backtest_derive with task_id count against its backtests, task_note after " +
		"each iteration, task_done to conclude it."
}

func endedAlready(task *pyjson.Object) string {
	why := task.Get("ended_because")
	if !pyjson.Truthy(why) {
		why = task.Get("state")
	}
	return "This task ended (" + pytext.Str(why) + ")"
}

// claudes is a working task of Claude's, refused in words otherwise.
func (a *Agent) claudes(id string) (meta, task *pyjson.Object, err error) {
	if meta, task, err = a.taskMeta(id); err != nil {
		return nil, nil, err
	}
	if task.Get("state") != taskWorking {
		return nil, nil, refuse.NotPossiblef("%s",
			endedAlready(task)+": an ended task is never taken up again; task_new with follows starts one after it")
	}
	if workerOf(task) != workerClaude {
		if pyjson.Truthy(task.Get("handover")) {
			return nil, nil, refuse.NotPossiblef("The agent finishes its request under way first: the task is yours once it ends")
		}
		return nil, nil, refuse.NotPossiblef("The AI agent works on this task: take it first (task_take)")
	}
	return meta, task, nil
}

// claudeHolds: one worker at a time, no request of the agent's while Claude works on the task from outside WATA.
func claudeHolds(meta *pyjson.Object) error {
	task := meta.In("task")
	if task.Get("state") == taskWorking && workerOf(task) == workerClaude {
		return refuse.NotPossiblef("Claude works on this research task from outside WATA: let the AI agent go on with " +
			"it first, or ask in a new conversation")
	}
	return nil
}

func isNumber(value any) bool {
	_, is := number(value)
	return is
}

// ClaudeNew is a research task of Claude's to begin. Backtests, Hours and Dollars are numbers as they were sent.
type ClaudeNew struct {
	Goal             string
	Backtests, Hours any
	Via              string
	Dollars          any    // what the agent may spend should the operator hand it the task: 0, or nil for 0
	Follows          string // an ended task it follows
}

// NewClaudeTask makes a research task of Claude's from outside WATA: it shows beside the agent's, and nothing is asked
// of the Claude API.
func (a *Agent) NewClaudeTask(ctx context.Context, asked ClaudeNew) (*pyjson.Object, error) {
	goal, err := checkedPrompt(asked.Goal)
	if err != nil {
		return nil, err
	}
	if goal, err = a.clean(goal, "A task's goal"); err != nil {
		return nil, err
	}
	settings := a.Settings
	count := orZero(asked.Backtests)
	if !isWhole(asked.Backtests) || !(0 <= count && count <= float64(settings.TaskBacktests)) {
		return nil, refuse.Invalidf("A task's backtests are from 0 to %d (max_task_backtests)", settings.TaskBacktests)
	}
	hours := orZero(asked.Hours)
	if !isNumber(asked.Hours) || !(0.5 <= hours && hours <= settings.TaskHours) {
		return nil, refuse.Invalidf("%s", "A task's hours are from 0.5 to "+pynum.General(settings.TaskHours, 6)+
			" (max_task_hours)")
	}
	if asked.Dollars == nil {
		asked.Dollars = 0
	}
	usd := orZero(asked.Dollars)
	if !isNumber(asked.Dollars) || !(usd == 0 || (0.5 <= usd && usd <= settings.TaskDollars)) {
		return nil, refuse.Invalidf("%s", "A task's dollars are 0, or from $0.50 to $"+pynum.Fixed(settings.TaskDollars, 2)+
			" (max_task_usd)")
	}
	now := a.clock()
	stamped := store.Stamp(now)
	model, effort := a.keptChoice(nil)
	task := pyjson.Obj(
		"goal", goal, "budget", pyjson.Obj("usd", pynum.Round(usd, 2), "backtests", int(count), "hours", hours),
		"state", taskWorking, "started_at", stamped, "deadline", store.Stamp(now+float64(hours*3600)),
		"spent_usd", 0.0, "backtests", 0, "requests", 0, "by", claudeBy(asked.Via), "ended_at", nil,
		"ended_because", nil, "conclusion", nil, "worker", workerClaude,
		"claude", pyjson.Obj("via", pyjson.TextOrNull(asked.Via), "since", stamped),
	)
	id, err := a.keepNew(asked, task, goal, model, effort, now)
	if err != nil {
		return nil, err
	}
	a.changed(id)
	return a.ClaudeTask(ctx, id, "task", 0)
}

func (a *Agent) keepNew(asked ClaudeNew, task *pyjson.Object, goal, model, effort string, now float64) (string, error) {
	a.state.Lock()
	defer a.state.Unlock()
	metas, err := a.Store.Metas()
	if err != nil {
		return "", err
	}
	working := 0
	for _, listed := range metas {
		if other := listed.In("task"); other.Get("state") == taskWorking && workerOf(other) == workerClaude {
			working++
		}
	}
	if working >= maxClaudeWorking {
		return "", refuse.NotPossiblef("Claude works on %d tasks already: conclude one first (task_done)", working)
	}
	var followed *pyjson.Object
	if asked.Follows != "" {
		if _, followed, err = a.taskMeta(asked.Follows); err != nil {
			return "", err
		}
		if followed.Get("state") == taskWorking {
			return "", refuse.NotPossiblef("That task still works: take it (task_take) rather than follow it")
		}
		if by := followed.Get("followed_by"); pyjson.Truthy(by) {
			return "", refuse.NotPossiblef("%s", "That task is followed already, by "+pytext.Str(by))
		}
		task.Set("follows", asked.Follows)
	}
	id := store.NewID(now)
	stamped := store.Stamp(now)
	meta := pyjson.Obj(
		"id", id, "title", titleOf(goal), "subject", nil, "status", "idle", "model", model, "effort", effort,
		"created_at", stamped, "updated_at", stamped, "by", claudeBy(asked.Via), "request", -1, "requests", 0,
		"cost_usd", 0.0, "usage", pyjson.Obj(), "digest", nil, "outcome", nil, "error", nil, "retry", false, "task", task,
	)
	if err := a.Store.Create(meta); err != nil {
		return "", err
	}
	if err := a.Store.Append(id, store.Claude,
		pyjson.Obj("at", stamped, "event", "took", "via", pyjson.TextOrNull(asked.Via), "from", nil)); err != nil {
		return "", err
	}
	if asked.Follows != "" {
		_, err = a.Store.UpdateMeta(asked.Follows, pyjson.Obj("task", followed.Set("followed_by", id)))
	}
	return id, err
}

// ClaudeTake takes a task of the agent's: at once between two of its requests, or while the pause holds the next one, else once
// the request under way ends.
func (a *Agent) ClaudeTake(id, via string) (*pyjson.Object, error) {
	answer, changed, err := a.takes(id, via)
	if err != nil {
		return nil, err
	}
	if changed {
		a.changed(id)
	}
	return answer, nil
}

func (a *Agent) takes(id, via string) (answer *pyjson.Object, changed bool, err error) {
	a.state.Lock()
	defer a.state.Unlock()
	meta, task, err := a.taskMeta(id)
	if err != nil {
		return nil, false, err
	}
	if task.Get("state") != taskWorking {
		return nil, false, refuse.NotPossiblef("%s", endedAlready(task)+": task_new with follows starts one after it")
	}
	if pyjson.Truthy(task.Get("question")) {
		return nil, false, refuse.NotPossiblef("It waits for the operator's answer to its question: they answer it on its " +
			"page, or stop the task")
	}
	stamped := a.stamp()
	taken := func(now bool) *pyjson.Object { return pyjson.Obj("taken", id, "now", now, "next", nextSaid(task)) }
	if workerOf(task) == workerClaude {
		since := task.In("claude").Get("since")
		if !pyjson.Truthy(since) {
			since = stamped
		}
		task.Set("claude", pyjson.Obj("via", pyjson.TextOrNull(via), "since", since))
		if _, err := a.Store.UpdateMeta(id, pyjson.Obj("task", task)); err != nil {
			return nil, false, err
		}
		return taken(true), false, nil
	}
	withdrawn, err := a.withdrawn(meta)
	if err != nil {
		return nil, false, err
	}
	if isUnderWay(meta.Get("status")) && !withdrawn {
		task.Set("handover", pyjson.Obj("via", pyjson.TextOrNull(via), "asked_at", stamped))
		if _, err := a.Store.UpdateMeta(id, pyjson.Obj("task", task, "updated_at", stamped)); err != nil {
			return nil, false, err
		}
		return taken(false), true, nil
	}
	task.Set("worker", workerClaude).Set("claude", pyjson.Obj("via", pyjson.TextOrNull(via), "since", stamped))
	task.Delete("handover")
	changes := pyjson.Obj("task", task, "updated_at", stamped)
	if withdrawn || meta.Get("status") == loop.Failed {
		changes.Set("status", "idle").Set("error", nil).Set("retry", false)
	}
	if _, err := a.Store.UpdateMeta(id, changes); err != nil {
		return nil, false, err
	}
	if err := a.Store.Append(id, store.Claude,
		pyjson.Obj("at", stamped, "event", "took", "via", pyjson.TextOrNull(via), "from", workerAgent)); err != nil {
		return nil, false, err
	}
	return taken(true), true, nil
}

// withdrawn takes a task's next request out of the queue when the pause holds it, and says whether it did: Claude would wait
// for the resume, then for a request that the agent need not make any more. The state is held.
func (a *Agent) withdrawn(meta *pyjson.Object) (bool, error) {
	if paused, _ := a.paused(); !paused {
		return false, nil
	}
	id, number := meta.Text("id"), meta.Get("request")
	request, _ := pyjson.Whole(number)
	// One that a restart cut goes on from where it was, and is not taken from the agent.
	if begun, err := a.asked(id, int(request)); err != nil || begun {
		return false, err
	}
	a.lock.Lock()
	at := slices.IndexFunc(a.queue, func(one queued) bool { return one.id == id })
	held := at >= 0 && !a.working[id]
	if held {
		a.queue = slices.Delete(a.queue, at, at+1)
		delete(a.queuedIDs, id)
		delete(a.stopping, id)
	}
	a.lock.Unlock()
	if !held {
		return false, nil
	}
	return true, a.Store.Append(id, store.Activity, pyjson.Obj("at", a.stamp(), "event", "ended", "request", number,
		"status", loop.Stopped, "detail", "Claude took the task before it started", "cost_usd", 0.0))
}

// handedToClaude is the hand-over Claude asked for, at the end of the agent's request (the state held). question is one
// the agent asked the operator in it, which is Claude's to ask in its own conversation.
func (a *Agent) handedToClaude(id string, task, question, changes *pyjson.Object) (*pyjson.Object, error) {
	handover := task.In("handover")
	task.Delete("handover")
	stamped := a.stamp()
	task.Set("worker", workerClaude).Set("claude", pyjson.Obj("via", handover.Get("via"), "since", stamped))
	took := pyjson.Obj("at", stamped, "event", "took", "via", handover.Get("via"), "from", workerAgent)
	if question.Len() > 0 {
		took.Set("question", picked(question, "question", "choices", "why"))
	}
	if err := a.Store.Append(id, store.Claude, took); err != nil {
		return nil, err
	}
	kept := pyjson.Obj("task", task, "updated_at", stamped)
	for key, value := range changes.All() {
		kept.Set(key, value)
	}
	meta, err := a.Store.UpdateMeta(id, kept)
	if err != nil {
		return nil, err
	}
	a.changed(id)
	return meta.In("task"), nil
}

// left is what is left of a task, said with every step of Claude's on it.
func (a *Agent) left(id string, task *pyjson.Object, used int) (*pyjson.Object, error) {
	deadline, err := seconds(task.Text("deadline"))
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("task", id, "backtests_used", used,
		"backtests_left", max(0, int(orZero(task.In("budget").Get("backtests")))-used),
		"deadline", task.Get("deadline"),
		"hours_left", pynum.Round(max(0.0, deadline-a.clock())/3600, 2)), nil
}

// ClaudeNote keeps what an iteration found on a task of Claude's, for whoever works on it next.
func (a *Agent) ClaudeNote(id, text, via string) (*pyjson.Object, error) {
	text = pytext.Strip(text)
	if text == "" {
		return nil, refuse.Invalidf("Write what the note says")
	}
	if utf8.RuneCountInString(text) > maxNote {
		return nil, refuse.Invalidf("%s", "A note holds "+pynum.GroupedInt(maxNote)+" characters at most: say the rest in another")
	}
	if _, err := a.clean(text, "A note"); err != nil {
		return nil, err
	}
	task, lines, kept, err := a.noted(id, text, via)
	if err != nil {
		return nil, err
	}
	a.changed(id)
	used, err := a.backtestsUsed(id, lines)
	if err != nil {
		return nil, err
	}
	left, err := a.left(id, task, used)
	if err != nil {
		return nil, err
	}
	return left.Set("notes", kept+1), nil
}

func (a *Agent) noted(id, text, via string) (task *pyjson.Object, lines []*pyjson.Object, kept int, err error) {
	a.state.Lock()
	defer a.state.Unlock()
	if _, task, err = a.claudes(id); err != nil {
		return nil, nil, 0, err
	}
	if lines, err = a.claudeLines(id); err != nil {
		return nil, nil, 0, err
	}
	for _, line := range lines {
		if line.Get("event") == "note" {
			kept++
		}
	}
	if kept >= maxNotes {
		return nil, nil, 0, refuse.NotPossiblef("A task keeps %d notes at most: conclude it, or start one after it", maxNotes)
	}
	stamped := a.stamp()
	if err := a.Store.Append(id, store.Claude,
		pyjson.Obj("at", stamped, "event", "note", "via", pyjson.TextOrNull(via), "text", text)); err != nil {
		return nil, nil, 0, err
	}
	_, err = a.Store.UpdateMeta(id, pyjson.Obj("updated_at", stamped))
	if lines == nil {
		lines = []*pyjson.Object{} // read before the note: an empty one is not read again
	}
	return task, lines, kept, err
}

// ClaudeRoom says whether Claude may ask a backtest for a task of its own now: what is left, refused in words otherwise.
func (a *Agent) ClaudeRoom(id string, backtests int) (*pyjson.Object, error) {
	task, used, err := func() (*pyjson.Object, int, error) {
		a.state.Lock()
		defer a.state.Unlock()
		_, task, err := a.claudes(id)
		if err != nil {
			return nil, 0, err
		}
		used, err := a.backtestsUsed(id, nil)
		return task, used, err
	}()
	if err != nil {
		return nil, err
	}
	budget := task.In("budget")
	left := int(orZero(budget.Get("backtests"))) - used
	if backtests > 0 && a.stamp() >= task.Text("deadline") {
		return nil, refuse.NotPossiblef("%s", "The task's deadline ("+task.Text("deadline")+
			" UTC) is past: no backtest more; conclude it with task_done")
	}
	if backtests > 0 && left <= 0 {
		return nil, refuse.NotPossiblef("%s", "The task's "+pytext.Str(budget.Get("backtests"))+
			" backtests are used: conclude it with task_done, or start a task after it")
	}
	if backtests > left {
		return nil, refuse.NotPossiblef("The task has %d of its backtests left, and this asks for %d: ask for fewer", left, backtests)
	}
	return a.left(id, task, used)
}

// ClaudeRan counts a run Claude asked for a task of its own in its backtests, and says what is left.
func (a *Agent) ClaudeRan(id, run, tool, via string) (*pyjson.Object, error) {
	if !runForm.MatchString(run) {
		return nil, refuse.Invalidf("A run's id is YYYYMMDD-HHMMSS-xxxxxx")
	}
	stamped := a.stamp()
	task, used, err := func() (*pyjson.Object, int, error) {
		a.state.Lock()
		defer a.state.Unlock()
		// Counted whoever works on it now: it was asked for the task (ClaudeRoom said so just before).
		_, task, err := a.taskMeta(id)
		if err != nil {
			return nil, 0, err
		}
		if err := a.Store.Append(id, store.Claude,
			pyjson.Obj("at", stamped, "event", "run", "via", pyjson.TextOrNull(via), "run", run, "tool", tool)); err != nil {
			return nil, 0, err
		}
		used, err := a.backtestsUsed(id, nil)
		if err != nil {
			return nil, 0, err
		}
		_, err = a.Store.UpdateMeta(id, pyjson.Obj("task", task.Set("backtests", used), "updated_at", stamped))
		return task, used, err
	}()
	if err != nil {
		return nil, err
	}
	if err := a.Store.AddArtefact(pyjson.Obj("at", stamped, "kind", "run", "conversation", id, "id", run, "tool", tool,
		"by", claudeBy(via))); err != nil {
		return nil, err
	}
	a.changed(id)
	return a.left(id, task, used)
}

// Done is a task of Claude's to end, as it was sent.
type Done struct {
	Conclusion, NextSteps string
	RunsKept              []any
	NextHypotheses        any
	Via                   string
}

// ClaudeDone ends a task of Claude's as the agent ends one: its conclusion, the runs that show it, what comes next.
func (a *Agent) ClaudeDone(id string, done Done) (*pyjson.Object, error) {
	conclusion := pytext.Strip(done.Conclusion)
	if conclusion == "" || utf8.RuneCountInString(conclusion) > maxConclusion {
		return nil, refuse.Invalidf("%s", "A conclusion says what the task found, in "+pynum.GroupedInt(maxConclusion)+
			" characters at most")
	}
	runsKept := []any{}
	seen := map[string]bool{}
	for _, run := range done.RunsKept {
		key := pytext.ReprOf(run)
		if !seen[key] {
			seen[key] = true
			runsKept = append(runsKept, run)
		}
	}
	if len(runsKept) > maxRunsKept || slices.ContainsFunc(runsKept, func(run any) bool {
		return !runForm.MatchString(pytext.Str(run))
	}) {
		return nil, refuse.Invalidf("runs_kept: up to %d runs' ids (YYYYMMDD-HHMMSS-xxxxxx)", maxRunsKept)
	}
	nextSteps := pytext.Strip(done.NextSteps)
	if utf8.RuneCountInString(nextSteps) > maxNextSteps {
		return nil, refuse.Invalidf("%s", "next_steps: "+pynum.GroupedInt(maxNextSteps)+" characters at most")
	}
	if _, err := a.clean(conclusion+"\n"+nextSteps, "A conclusion"); err != nil {
		return nil, err
	}
	var given []any
	if pyjson.Truthy(done.NextHypotheses) {
		list, is := done.NextHypotheses.([]any)
		if !is || len(list) > maxNextHypotheses {
			return nil, refuse.Invalidf("next_hypotheses: up to %d", maxNextHypotheses)
		}
		given = list
	}
	today := pytime.DateOf(time.Unix(int64(a.clock()), 0).UTC()).Add(1)
	hypotheses := []any{}
	for i, one := range given {
		fields, is := one.(*pyjson.Object)
		if !is {
			return nil, refuse.Invalidf("Next hypothesis %d is an object: title, hypothesis, family...", i+1)
		}
		item, err := queue.CheckedItem(fields, today)
		if refuse.Is(err, refuse.Invalid) {
			return nil, refuse.Invalidf("Next hypothesis %d: %s. Nothing was noted", i+1, err.Error())
		}
		if err != nil {
			return nil, err
		}
		hypotheses = append(hypotheses, item)
	}
	meta, err := func() (*pyjson.Object, error) {
		a.state.Lock()
		defer a.state.Unlock()
		_, task, err := a.claudes(id)
		if err != nil {
			return nil, err
		}
		used, err := a.backtestsUsed(id, nil)
		if err != nil {
			return nil, err
		}
		stamped := a.stamp()
		task.Set("state", taskDone).Set("ended_at", stamped).Set("backtests", used).
			Set("conclusion", pyjson.Obj("conclusion", conclusion, "runs_kept", runsKept, "next_steps", pyjson.TextOrNull(nextSteps),
				"next_hypotheses", hypotheses, "by", claudeBy(done.Via)))
		meta, err := a.Store.UpdateMeta(id, pyjson.Obj("task", task, "updated_at", stamped))
		if err != nil {
			return nil, err
		}
		return meta, a.Store.Append(id, store.Claude, pyjson.Obj("at", stamped, "event", "done", "via", pyjson.TextOrNull(done.Via)))
	}()
	if err != nil {
		return nil, err
	}
	a.tellEnded(id, meta.In("task"))
	a.Publish("agent_finished", pyjson.Obj("conversation_id", id, "title", meta.Get("title"), "outcome", "done",
		"detail", nil, "cost_usd", 0.0, "task", taskDone, "task_detail", nil, "by", workerClaude))
	a.changed(id)
	return meta.In("task"), nil
}

// ExpireClaudeTasks ends Claude's tasks past their deadline and its grace, as the agent's are when their hours are over.
func (a *Agent) ExpireClaudeTasks() ([]string, error) {
	metas, err := a.Store.Metas()
	if err != nil {
		return nil, err
	}
	var ended []string
	for _, listed := range metas {
		task := listed.In("task")
		if task.Get("state") != taskWorking || workerOf(task) != workerClaude {
			continue
		}
		deadline, err := seconds(task.Text("deadline"))
		if err != nil {
			return ended, err
		}
		if a.clock() < deadline+claudeGrace {
			continue
		}
		id := listed.Text("id")
		meta, why, err := a.expireClaude(id)
		if err != nil {
			return ended, err
		}
		if meta == nil {
			continue
		}
		a.tellEnded(id, meta.In("task"))
		a.Publish("agent_finished", pyjson.Obj("conversation_id", id, "title", meta.Get("title"), "outcome", "done",
			"detail", nil, "cost_usd", 0.0, "task", taskEnded, "task_detail", why, "by", workerClaude))
		ended = append(ended, id)
	}
	return ended, nil
}

func (a *Agent) expireClaude(id string) (*pyjson.Object, string, error) {
	a.state.Lock()
	defer a.state.Unlock()
	_, task, err := a.taskMeta(id)
	if err != nil {
		return nil, "", err
	}
	if task.Get("state") != taskWorking || workerOf(task) != workerClaude {
		return nil, "", nil // concluded, stopped or handed over since it was listed
	}
	why := "its " + pynum.General(orZero(task.In("budget").Get("hours")), 6) + " hours are over"
	used, err := a.backtestsUsed(id, nil)
	if err != nil {
		return nil, "", err
	}
	task.Set("state", taskEnded).Set("ended_at", a.stamp()).Set("ended_because", why).Set("backtests", used)
	meta, err := a.Store.UpdateMeta(id, pyjson.Obj("task", task))
	return meta, why, err
}

// HandToAgent hands a task of Claude's to the agent, with the dollars it may spend from now: its next request is asked,
// told what Claude noted and ran since it last took the task.
func (a *Agent) HandToAgent(ctx context.Context, id string, usd any, by, model, effort string) (*pyjson.Object, error) {
	if err := a.checkRoom(); err != nil {
		return nil, err
	}
	if err := a.checkKey(ctx); err != nil {
		return nil, err
	}
	dollars := orZero(usd)
	if !isNumber(usd) || !(0.5 <= dollars && dollars <= a.Settings.TaskDollars) {
		return nil, refuse.Invalidf("%s", "The agent's dollars are from $0.50 to $"+pynum.Fixed(a.Settings.TaskDollars, 2)+
			" (max_task_usd)")
	}
	a.state.Lock()
	defer a.state.Unlock()
	meta, task, err := a.taskMeta(id)
	if err != nil {
		return nil, err
	}
	if task.Get("state") != taskWorking {
		return nil, refuse.NotPossiblef("This task has ended: start a task after it instead")
	}
	if workerOf(task) != workerClaude {
		return nil, refuse.NotPossiblef("The AI agent works on this task already")
	}
	model, effort, err = a.choice(model, effort, meta)
	if err != nil {
		return nil, err
	}
	stamped := a.stamp()
	if stamped >= task.Text("deadline") {
		return nil, refuse.NotPossiblef("%s", "Its deadline ("+task.Text("deadline")+
			" UTC) is past: start a task after it instead")
	}
	lines, err := a.claudeLines(id)
	if err != nil {
		return nil, err
	}
	used, err := a.backtestsUsed(id, lines)
	if err != nil {
		return nil, err
	}
	task.Set("backtests", used)
	spent := pynum.Round(orZero(meta.Get("cost_usd")), 6)
	task.Set("spent_usd", spent)
	budget := task.In("budget").Clone().Set("usd", pynum.Round(float64(spent+dollars), 2))
	task.Set("budget", budget)
	requests, _ := pyjson.Whole(task.Get("requests"))
	task.Set("worker", workerAgent).Set("requests", requests+1)
	task.Delete("handover")
	previous, _ := pyjson.Whole(meta.Get("request"))
	request := int(previous) + 1
	total, backtests, _ := budgetOf(task)
	var prompt string
	if request == 0 {
		prompt = prompts.TaskOpening(task.Text("goal"), total, backtests, task.Text("deadline"))
	} else {
		prompt = prompts.TaskGoingOn(spent, total, used, backtests, task.Text("deadline"))
	}
	parts := []string{prompt}
	if request == 0 && pyjson.Truthy(task.Get("follows")) {
		followed, err := a.followed(ctx, task.Text("follows"))
		if err != nil {
			return nil, err
		}
		parts = append(parts, followed)
	}
	parts = append(parts, prompts.ClaudeWork(untold(meta, lines), used, backtests))
	prompt = strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), "\n\n")
	var updated *pyjson.Object
	err = a.queuing(id, func() error {
		count, _ := pyjson.Whole(meta.Get("requests"))
		changes := pyjson.Obj("task", task, "status", "queued", "request", request, "requests", count+1,
			"updated_at", stamped, "outcome", nil, "error", nil, "retry", false, "model", model, "effort", effort,
			// Told all of them, and the line written next.
			"claude_told", len(lines)+1)
		if request == 0 {
			changes.Set("digest", loop.DigestOf(a.Tools.Definitions()))
		}
		updated, err = a.Store.UpdateMeta(id, changes)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := a.Store.Append(id, store.Claude, pyjson.Obj("at", stamped, "event", "handed", "to", workerAgent,
		"by", pyjson.TextOrNull(by), "usd", pynum.Round(dollars, 2))); err != nil {
		return nil, err
	}
	err = a.askedNow(id, asking{request: request, prompt: prompt, by: "task", model: model, effort: effort})
	return updated, err
}

// followed is what the task this one follows found, for the agent's first request on it; nothing once it was removed.
func (a *Agent) followed(ctx context.Context, id string) (string, error) {
	_, task, err := a.taskMeta(id)
	var conversation *pyjson.Object
	if err == nil {
		conversation, err = a.Conversation(ctx, id)
	}
	if refuse.Is(err, refuse.Invalid) || errors.Is(err, store.ErrUnknown) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	last := ""
	if requests := conversation.Objects("requests"); len(requests) > 0 {
		last, _ = requests[len(requests)-1].In("answer").Get("text").(string)
	}
	lines, err := a.claudeLines(id)
	if err != nil {
		return "", err
	}
	return prompts.Followed(id, task, lines, last), nil
}
