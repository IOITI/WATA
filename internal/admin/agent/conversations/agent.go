// Package conversations is the AI agent at work: the conversations asked from the pages, their requests queued and worked
// on max_running at a time, so that a request goes on when its page is closed. One left under way by a restart (a deploy,
// a configuration saved) is taken up again at the next start, from what its files kept.
//
// A research task is a conversation the agent works on alone: once one of its requests ends, the next is queued with what
// is spent and what is left, each within the task's budget, until the agent says it is done (task_done), its dollars or
// hours are spent, it was stopped, or nothing new may start. Claude may work on one instead, from outside WATA.
package conversations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/transcript"
	"github.com/IOITI/wata/internal/admin/agent/uploads"
	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	maxPrompt = 8000
	maxTitle  = 120
	// How often old conversations are looked for, and the Models API asked again of each model, besides the start.
	pruneEvery = 6 * time.Hour
	// A pause that could not be read is read again.
	pauseAgain = time.Minute
	// Token counts kept for the context window's view: one per conversation, model and length of its transcript.
	countsKept = 64
	// MaxAttached is what a conversation holds attached at most, the subject of the page it was asked from counted.
	MaxAttached = 5
	// What a change reviewed before it is saved may hold, as shared; a draft's diff from its version, as shared.
	maxChangeChars = 64_000
	maxDiffChars   = 30_000
	// Requests one task makes at most, whatever is left of its budget: one that never says it is done ends there.
	maxTaskRequests = 30
	// Less than this left of a task's dollars: no request is started, it could do nothing worth its cost.
	taskLeastUSD = 0.10
	// A question a task asks the operator: its wait does not count in the task's hours, two days at most, looked at
	// this often.
	questionWaitHours = 48
	questionLook      = 300 * time.Second
	maxAnswer         = 2000
)

// A research task's states, and who works on it.
const (
	taskWorking = "working"
	taskDone    = "done"
	taskEnded   = "ended"

	workerAgent  = "agent"
	workerClaude = "claude"
)

// Provider is the Claude API: claude.Provider.
type Provider interface {
	loop.Provider
	CountTokens(ctx context.Context, params *pyjson.Object) (*pyjson.Object, error)
	ModelInfo(ctx context.Context, model string) (*pyjson.Object, error)
	Close()
}

// Tools are the agent's tools. A session of them says which it offers (Offers(name) bool).
type Tools interface {
	loop.Tools
	HasLuxAlgo() bool
}

// Proposals are what the conversations proposed, applied or put aside by the operator.
type Proposals interface {
	proposed.Agent
	Apply(ctx context.Context, conversation, id, by string) (*pyjson.Object, error)
	Dismiss(conversation, id, by string) (*pyjson.Object, error)
	IntoEditor(conversation, id, by string) (*pyjson.Object, error)
	PendingSettings(conversation, id string) (*pyjson.Object, error)
	SettingsSaved(conversation, id, by string, saved *pyjson.Object) (*pyjson.Object, error)
}

// Backtests are the console's runs, as far as the agent reads them.
type Backtests interface {
	Get(id string) (*pyjson.Object, error)
	Days(id string) ([]*pyjson.Object, error)
	Paper(withReports bool) *pyjson.Object
}

// Scripts are the Pine scripts: pine.Scripts.
type Scripts interface {
	Script(id string) (pine.Script, error)
	Source(id string, version int) (string, error)
}

// Memory is the agent's memory: memory.Store.
type Memory interface {
	Seq() (int64, error)
	Entries(kind string) ([]*pyjson.Object, error)
	Pause() (any, error)
	ChangesSince(seq int64, conversation string) ([]*pyjson.Object, error)
	Prune(keepDays int) (int, error)
}

// Config is what the agent is made of. What the console does not have is left nil.
type Config struct {
	Settings  admin.Settings
	Store     *store.Store
	Uploads   *uploads.Uploads
	Provider  Provider
	Tools     Tools
	Proposals Proposals

	Backtests   Backtests                        // nil while backtests are off
	Experiments func() ([]*pyjson.Object, error) // the experiment journal's, with the backtests
	Scripts     Scripts
	Rule        func(id string) (pine.Rule, error)
	Verdicts    *verdicts.Store
	Memory      Memory // nil without admin.ai_agent.memory
	// Position is a position's row, nil when there is none; Journal the signals the trader dealt with on a day. Nil
	// when WATA's positions and signals cannot be read.
	Position func(ctx context.Context, id string) (*pyjson.Object, error)
	Journal  func(ctx context.Context, day pytime.Date) ([]*pyjson.Object, error)
	// LuxAlgo is one of its Library's indicators, nil when it has none of that slug. Nil while its tools are off.
	LuxAlgo func(ctx context.Context, slug string) (*pyjson.Object, error)
	// StrategyName names a strategy whose days are noted, and refuses one that is not there.
	StrategyName func(ctx context.Context, strategy string) (string, error)
	// PortfolioName names a portfolio that is kept, and refuses one that is not; nil while backtests are switched off.
	PortfolioName func(id string) (string, error)
	// Brief is what a research task is told of the research so far, at its first request.
	Brief func(ctx context.Context, meta *pyjson.Object) (string, error)
	// Key opens the Claude API key, empty when none is set: asked, never kept.
	Key func(ctx context.Context) (string, error)
	// Redact takes what is shaped like a secret out of a text.
	Redact func(string) string
	// Publish tells the console's live events.
	Publish func(kind string, data *pyjson.Object)

	Now          func() time.Time
	Log, LoopLog *slog.Logger // of src.admin.agent.service and .loop
}

type queued struct {
	id      string
	resumed bool
}

// Agent is the AI agent. It may be called from several goroutines.
type Agent struct {
	Config

	hub     loop.Hub
	started atomic.Bool

	// lock holds what Python's event loop held: the queue and what is under way. It is never held while a meta is
	// written.
	lock      sync.Mutex
	queue     []queued
	queuedIDs map[string]bool
	stopping  map[string]bool
	working   map[string]bool
	pending   map[string]*loop.Pending
	questions map[string]bool // the research tasks that wait for the operator's answer
	woken     chan struct{}   // closed, then made again, when the queue may have something to take

	// state holds a conversation's meta from its reading to its writing: the worker going on to a task's next request,
	// the operator's stop, answer and requests, Claude's steps. Each wrote back the task it had read, and a stop that
	// came as a request ended was written over.
	state sync.Mutex

	modelsLock sync.Mutex
	models     map[string]*pyjson.Object // what the Models API said of each model for the key
	refreshing bool
	baseCounts map[string]*pyjson.Object
	counts     map[string]*pyjson.Object
	counted    []string // the keys of counts, the oldest first

	hooks []func(id string, task *pyjson.Object) error
}

// New is the agent, which takes nothing until Run has read what the last stop left.
func New(config Config) *Agent {
	if config.Now == nil {
		config.Now = time.Now
	}
	return &Agent{
		Config: config, queuedIDs: map[string]bool{}, stopping: map[string]bool{}, working: map[string]bool{},
		pending: map[string]*loop.Pending{}, questions: map[string]bool{}, woken: make(chan struct{}),
		models: map[string]*pyjson.Object{}, baseCounts: map[string]*pyjson.Object{}, counts: map[string]*pyjson.Object{},
	}
}

// Ready says that its tools started: a conversation may be created.
func (a *Agent) Ready() bool { return a.started.Load() }

func (a *Agent) clock() float64 { return pytime.Timestamp(a.Now()) }

func (a *Agent) stamp() string { return store.Stamp(a.clock()) }

// seconds is a moment as the store writes it, in seconds.
func seconds(moment string) (float64, error) {
	at, err := time.Parse("2006-01-02T15:04:05Z", moment)
	if err != nil {
		return 0, fmt.Errorf("time data %s does not match format '%%Y-%%m-%%dT%%H:%%M:%%SZ'", pytext.Repr(moment))
	}
	return float64(at.Unix()), nil
}

// ── the application task ──

// Run works on the requests until ctx ends.
func (a *Agent) Run(ctx context.Context) {
	if err := a.recover(ctx); err != nil {
		a.Log.Error("The AI agent could not take up again what its last stop left under way", "error", err)
	}
	// Ready (a conversation may be created: the daily debrief waits for it) once what a stop left is queued again.
	a.started.Store(true)
	var under sync.WaitGroup
	for range a.Settings.Running {
		under.Go(func() { fault.Keep(ctx, a.Log, "The AI agent's worker failed", a.worker) })
	}
	under.Go(func() {
		fault.Keep(ctx, a.Log, "The questions that wait for an answer could not be looked at", a.questionsKept)
	})
	for ctx.Err() == nil {
		fault.Guard(a.Log, "The conversations past their days could not be removed", a.prune)
		fault.Guard(a.Log, "The Models API could not be read", func() { a.RefreshModels(ctx) })
		select {
		case <-ctx.Done():
		case <-time.After(pruneEvery):
		}
	}
	under.Wait()
}

// Close drops what the agent holds.
func (a *Agent) Close() { a.Provider.Close() }

// recover queues again the requests a stop left queued or under way, to go on from what was kept, and asks the next
// request of a research task stopped between two of its requests.
func (a *Agent) recover(ctx context.Context) error {
	metas, err := a.Store.Metas()
	if err != nil {
		return err
	}
	for _, meta := range slices.Backward(metas) {
		id, task := meta.Text("id"), meta.In("task")
		if pyjson.Truthy(task.Get("question")) && task.Get("state") == taskWorking {
			// Waiting for the operator's answer: nothing to take up.
			a.asking(id, true)
			continue
		}
		underWay := isUnderWay(meta.Get("status"))
		switch {
		case underWay && !a.isQueued(id):
			if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", "queued")); err != nil {
				return err
			}
			a.enqueue(id, true)
		case task.Get("state") == taskWorking && workerOf(task) != workerClaude && meta.Get("status") != loop.Failed && !underWay:
			// Between two of its requests only: one queued or under way goes on from its own end. Not a task Claude
			// works on from outside WATA, which asks nothing of the agent.
			model, effort := a.keptChoice(meta)
			request, _ := pyjson.Whole(meta.Get("request"))
			next, err := a.taskWentOn(id, int(request), loop.Done, model, effort)
			if err != nil {
				return err
			}
			a.tellEnded(id, next)
		}
	}
	return ctx.Err()
}

func isUnderWay(status any) bool {
	text, is := status.(string)
	return is && slices.Contains(transcript.UnderWay, text)
}

func (a *Agent) asking(id string, waits bool) {
	a.lock.Lock()
	defer a.lock.Unlock()
	if waits {
		a.questions[id] = true
		return
	}
	delete(a.questions, id)
}

func (a *Agent) isQueued(id string) bool {
	a.lock.Lock()
	defer a.lock.Unlock()
	return a.queuedIDs[id]
}

func (a *Agent) enqueue(id string, resumed bool) {
	a.lock.Lock()
	defer a.lock.Unlock()
	a.queuedIDs[id] = true
	a.queue = append(a.queue, queued{id, resumed})
	a.wake()
}

// wake has the workers look at the queue again. The lock is held.
func (a *Agent) wake() {
	close(a.woken)
	a.woken = make(chan struct{})
}

// queuing counts a conversation as queued before its meta says so, around the writing of it: the start's recovery reads
// the metas, and one queued without being counted yet was queued a second time there, and its request asked, and paid
// for, twice.
func (a *Agent) queuing(id string, write func() error) error {
	a.lock.Lock()
	a.queuedIDs[id] = true
	a.lock.Unlock()
	err := write()
	if err != nil {
		a.lock.Lock()
		delete(a.queuedIDs, id)
		a.lock.Unlock()
	}
	return err
}

// next waits for a request to work on. One of a conversation still being worked on waits for its turn: one request of a
// conversation at a time. While the agent is paused they all wait, but one that the operator stops, to be ended.
func (a *Agent) next(ctx context.Context) (queued, bool) {
	for ctx.Err() == nil {
		a.lock.Lock()
		woken := a.woken
		a.lock.Unlock()
		// Read once what would wake it is held: SetPause writes the pause, then wakes the queue.
		paused, err := a.paused()
		var again <-chan time.Time
		if err != nil {
			a.Log.Warn("The AI agent's pause could not be read, and what waits is held: " + pytext.OSError(err))
			again = time.After(pauseAgain)
		}
		a.lock.Lock()
		for i, one := range a.queue {
			if a.working[one.id] || paused && !a.stopping[one.id] {
				continue
			}
			a.queue = slices.Delete(a.queue, i, i+1)
			delete(a.queuedIDs, one.id)
			a.working[one.id] = true
			a.lock.Unlock()
			return one, true
		}
		a.lock.Unlock()
		select {
		case <-woken:
		case <-again:
		case <-ctx.Done():
		}
	}
	return queued{}, false
}

// paused says whether what waits its turn is held: a pause that cannot be read holds it, as it lets nothing new be asked.
func (a *Agent) paused() (bool, error) {
	pause, err := a.Store.Pause()
	return err != nil || pause.Len() > 0, err
}

func (a *Agent) worker(ctx context.Context) {
	for {
		one, more := a.next(ctx)
		if !more {
			return
		}
		a.workOn(ctx, one)
	}
}

func (a *Agent) workOn(ctx context.Context, one queued) {
	defer func() {
		a.lock.Lock()
		delete(a.working, one.id)
		if !a.queuedIDs[one.id] {
			// A stop that came once its task's next request was queued is that request's.
			delete(a.stopping, one.id)
		}
		delete(a.pending, one.id)
		a.wake()
		a.lock.Unlock()
		a.changed(one.id)
	}()
	err := fault.Try(func() error { return a.work(ctx, one.id, one.resumed) })
	if err == nil || ctx.Err() != nil || errors.Is(err, store.ErrUnknown) {
		return
	}
	a.Log.Error("The AI agent failed on conversation "+one.id, "error", fault.Told(err))
	_, err = a.Store.UpdateMeta(one.id, pyjson.Obj("status", loop.Failed,
		"error", "Unexpected error: the admin's log has the details", "updated_at", a.stamp()))
	if err != nil && !errors.Is(err, store.ErrUnknown) {
		a.Log.Error("The AI agent failed on conversation "+one.id, "error", err)
	}
}

func orZero(value any) float64 {
	number, _ := pyjson.Number(value)
	return number
}

func (a *Agent) work(ctx context.Context, id string, resumed bool) error {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return err
	}
	number, _ := pyjson.Whole(meta.Get("request"))
	request := int(number)
	model, effort := a.keptChoice(meta)
	task := meta.In("task")
	inTask := task.Get("state") == taskWorking
	settings := a.Settings
	if inTask {
		settings = a.taskSettings(task)
	}
	capped, _ := meta.Get("debrief").(*pyjson.Object)
	if capped == nil {
		capped, _ = meta.Get("job").(*pyjson.Object)
	}
	// A review the console asks to only read (a skeptic's): its first request changes nothing but its verdict.
	readOnly := pyjson.Truthy(meta.In("job").Get("read_only")) && request == 0
	if capped != nil && capped.Len() > 0 && request == 0 {
		// A daily debrief, a briefing, a triage: its own cost, and its backtests (none unless said). A question asked
		// after it has the agent's limits.
		if most, is := pyjson.Number(capped.Get("max_usd")); is {
			settings.Dollars = min(settings.Dollars, most)
		}
		backtests, _ := pyjson.Number(capped.Get("backtests"))
		settings.Backtests = min(settings.Backtests, int(backtests))
	}
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", "running", "model", model, "effort", effort)); err != nil {
		return err
	}
	pending := &loop.Pending{}
	a.lock.Lock()
	a.pending[id] = pending
	a.lock.Unlock()
	run := &loop.Run{
		Conversation: id, Request: request, Store: a.Store, Provider: a.Provider, Tools: a.Tools, Settings: settings,
		Publish: func(event *pyjson.Object) { a.hub.Send(id, event) },
		Stopping: func() bool {
			a.lock.Lock()
			defer a.lock.Unlock()
			return a.stopping[id]
		},
		Room: a.monthOver, Clock: a.clock, Log: a.LoopLog, Pending: pending, Model: model, Effort: effort, Task: inTask,
		ReadOnly: readOnly,
	}
	asked, err := a.asked(id, request)
	if err != nil {
		return err
	}
	if !asked {
		if run.Opening, err = a.opening(meta, request, settings); err != nil {
			return err
		}
	}
	if resumed {
		if err := run.Resume(); err != nil {
			return err
		}
		if err := a.Store.Append(id, store.Activity,
			pyjson.Obj("at", a.stamp(), "event", "resumed", "request", request)); err != nil {
			return err
		}
	}
	outcome, err := run.Do(ctx)
	if err != nil {
		return err
	}
	task, detail, title, err := a.ended(id, request, inTask, model, effort, outcome, run.Used)
	if err != nil {
		return err
	}
	a.tellEnded(id, task)
	said := pyjson.Obj("conversation_id", id, "title", title, "outcome", outcome.Status, "detail", detail,
		"cost_usd", pynum.Round(outcome.USD, 4))
	if task.Len() > 0 {
		said.Set("task", task.Get("state")).Set("task_detail", task.Get("ended_because"))
	}
	a.Publish("agent_finished", said)
	return nil
}

// ended writes what a request came to, then asks a task's next, with the lock held over both: nothing comes between.
func (a *Agent) ended(id string, request int, inTask bool, model, effort string, outcome loop.Outcome, used loop.Used,
) (task *pyjson.Object, detail, title any, err error) {
	a.state.Lock()
	defer a.state.Unlock()
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, nil, nil, err
	}
	usage := meta.In("usage").Clone()
	if usage == nil {
		usage = &pyjson.Object{}
	}
	for _, kind := range []string{"input", "output", "cache_read", "cache_write"} {
		if value, is := used.Tokens[kind]; is {
			before, _ := pyjson.Whole(usage.Get(kind))
			usage.Set(kind, before+value)
		}
	}
	status, said := "idle", any(nil)
	if outcome.Status == loop.Failed {
		status, said = loop.Failed, pyjson.TextOrNull(outcome.Detail)
	}
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", status, "outcome", outcome.Status, "error", said,
		"retry", outcome.Retry, "cost_usd", pynum.Round(float64(orZero(meta.Get("cost_usd"))+outcome.USD), 6),
		"usage", usage, "updated_at", a.stamp())); err != nil {
		return nil, nil, nil, err
	}
	if inTask {
		if task, err = a.wentOn(id, request, outcome.Status, model, effort); err != nil {
			return nil, nil, nil, err
		}
	}
	return task, pyjson.TextOrNull(outcome.Detail), meta.Get("title"), nil
}

func (a *Agent) asked(id string, request int) (bool, error) {
	lines, err := a.Store.Read(id, store.Messages)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(lines, func(line *pyjson.Object) bool {
		return ofRequest(line, request) && line.Get("role") == "user"
	}), nil
}

func ofRequest(line *pyjson.Object, request int) bool {
	number, is := pyjson.Whole(line.Get("request"))
	return is && number == int64(request)
}

// prune removes what is too old. A folder that cannot be is said, and tried again at the next round.
func (a *Agent) prune() {
	if _, err := a.Uploads.Prune(); err != nil {
		a.Log.Warn("The AI agent's files waiting to be sent could not be pruned: " + pytext.OSError(err))
	}
	if a.Memory != nil {
		if _, err := a.Memory.Prune(a.Settings.DaysKept); err != nil {
			a.Log.Warn("The AI agent's memory history could not be pruned: " + pytext.OSError(err))
		}
	}
	removed, err := a.Store.Prune(a.clock(), a.Settings.DaysKept)
	if err == nil && a.Verdicts != nil {
		_, err = a.Verdicts.Forget(removed)
	}
	if err != nil {
		a.Log.Warn("The AI agent's old conversations could not be removed: " + pytext.OSError(err))
		return
	}
	if len(removed) > 0 {
		a.Log.Info(fmt.Sprintf("The AI agent removed %d conversation(s) older than %d days", len(removed), a.Settings.DaysKept))
	}
}

// ── the conversation's stream ──

// Follow gives the events of a conversation as they come, until stop is called.
func (a *Agent) Follow(id string) (events <-chan *pyjson.Object, stop func(), err error) {
	if _, err := a.Store.Meta(id); err != nil {
		return nil, nil, err
	}
	events, stop = a.hub.Follow(id)
	return events, stop, nil
}

func (a *Agent) changed(id string) { a.hub.Send(id, pyjson.Obj("type", "changed")) }

// ── what may start ──

func (a *Agent) checkRoom() error {
	pause, err := a.Store.Pause()
	if err != nil {
		return err
	}
	if pause.Len() > 0 {
		return refuse.NotPossiblef("%s", "The AI agent is paused (since "+pytext.Str(pause.Get("since"))+
			"): resume it from the AI agent page")
	}
	why, err := a.monthOver()
	if err == nil && why != "" {
		err = refuse.NotPossiblef("%s", why)
	}
	return err
}

// monthOver is why nothing starts any more this month, or nothing.
func (a *Agent) monthOver() (string, error) {
	spent, err := a.monthSpent()
	if budget := a.Settings.MonthsDollars; err == nil && spent >= budget {
		return "This month's budget of $" + pynum.Fixed(budget, 2) + " is spent ($" + pynum.Fixed(spent, 2) +
			"): raise it in Configuration › AI agent, or wait for the next month", nil
	}
	return "", err
}

func (a *Agent) checkKey(ctx context.Context) error {
	key, err := a.Key(ctx)
	if err != nil {
		return err
	}
	if key == "" {
		return refuse.NotPossiblef("No Claude API key is set: set it in Configuration › AI agent")
	}
	return nil
}

// HasKey says whether a Claude API key is set; nil when it cannot be told (the database down).
func (a *Agent) HasKey(ctx context.Context) any {
	key, err := a.Key(ctx)
	if err != nil {
		return nil //nolint:nilerr // not told, as Python has it
	}
	return key != ""
}

func (a *Agent) monthSpent() (float64, error) { return a.Store.Spent(store.MonthOf(a.clock())) }

// State is what the pages show of the agent itself.
func (a *Agent) State() (*pyjson.Object, error) {
	settings := a.Settings
	metas, err := a.Store.Metas()
	if err != nil {
		return nil, err
	}
	pause, err := a.Store.Pause()
	if err != nil {
		return nil, err
	}
	spent, err := a.Store.SpentSaid(store.MonthOf(a.clock()))
	if err != nil {
		return nil, err
	}
	underWay, asking := []any{}, []any{}
	for _, meta := range metas {
		if isUnderWay(meta.Get("status")) {
			underWay = append(underWay, meta.Get("id"))
		}
		if task := meta.In("task"); pyjson.Truthy(task.Get("question")) && task.Get("state") == taskWorking {
			// The research tasks waiting for the operator's answer: the sidebar's badge of the agent.
			asking = append(asking, meta.Get("id"))
		}
	}
	models := make([]any, len(admin.Models))
	for i, id := range admin.Models {
		models[i] = a.modelEntry(id)
	}
	var paused any
	if pause != nil {
		paused = pause
	}
	return pyjson.Obj(
		"enabled", true, "started", a.started.Load(), "broken", nil,
		"provider", settings.Provider, "model", settings.Model, "model_label", claude.LabelOf(settings.Model),
		"effort", settings.Effort, "pause", paused,
		"month", pyjson.Obj("month", store.MonthOf(a.clock()), "spent_usd", spent,
			"budget_usd", settings.MonthsDollars),
		"limits", pyjson.Obj("tool_calls", settings.ToolCalls, "backtests", settings.Backtests,
			"request_usd", settings.Dollars, "running", settings.Running),
		"under_way", underWay, "asking", asking,
		"conversations", len(metas), "prices_of", claude.PricesOf,
		"models", models, "efforts", admin.Efforts,
		"tasks", pyjson.Obj("usd", settings.TaskDollars, "backtests", settings.TaskBacktests, "hours", settings.TaskHours),
		"debrief", pyjson.Obj("enabled", settings.Debrief.On, "model", settings.Debrief.Model,
			"effort", settings.Debrief.Effort, "max_usd", settings.Debrief.Dollars, "telegram", settings.Debrief.Telegram),
		"memory", a.Memory != nil,
		// Whether it has LuxAlgo's tools: the pages offer what they make possible.
		"luxalgo", a.Tools.HasLuxAlgo(),
	), nil
}

// UnderWay is the requests worked on, and those about to be: a restart of the console would take them up again at its start.
// Those that the pause holds are not among them: a restart changes nothing for them, and would wait for them without end.
func (a *Agent) UnderWay() int {
	paused, _ := a.paused() // one that cannot be read holds them too
	a.lock.Lock()
	defer a.lock.Unlock()
	if paused {
		return len(a.working)
	}
	return len(a.working) + len(a.queue)
}

// ── the models a request may choose ──

func (a *Agent) modelEntry(id string) *pyjson.Object {
	model, _ := claude.ModelOf(id)
	a.modelsLock.Lock()
	said := a.models[id]
	a.modelsLock.Unlock()
	or := func(key string, fallback any) any {
		if value := said.Get(key); pyjson.Truthy(value) {
			return value
		}
		return fallback
	}
	return pyjson.Obj(
		"id", id, "label", model.Label, "window", or("window", model.Window), "max_output", or("max_output", model.MaxOutput),
		"prices", pyjson.Obj("input", model.Input, "output", model.Output, "cache_read", model.CacheRead),
		"efforts", or("efforts", admin.Efforts),
		// None until the Models API answered for the key.
		"available", said.Get("available"),
		// Whose notes it reads: the pages say which a switch to it leaves out.
		"reads", model.Reads,
		// Whether it reads the images and the PDFs attached: None until the Models API says.
		"images", said.Get("images"), "pdfs", said.Get("pdfs"),
	)
}

// RefreshModels asks the Models API of each model for the key: its window, its efforts, whether the key may use it.
func (a *Agent) RefreshModels(ctx context.Context) {
	for _, id := range admin.Models {
		said, err := a.Provider.ModelInfo(ctx, id)
		var status *claude.StatusError
		switch {
		case errors.Is(err, claude.ErrNoKey):
			return
		case ctx.Err() != nil:
			return
		case errors.As(err, &status) && (status.Status == 403 || status.Status == 404):
			// Not found, or refused this key: no request is sent to it.
			said = pyjson.Obj("available", false)
		case err != nil:
			a.Log.Info("The AI agent could not read " + id + " from the Models API: " + claude.Repr(err))
			continue
		default:
			kept := &pyjson.Object{}
			for key, value := range said.All() {
				if value != nil {
					kept.Set(key, value)
				}
			}
			said = kept.Set("available", true)
		}
		a.modelsLock.Lock()
		a.models[id] = said
		a.modelsLock.Unlock()
	}
}

// refreshSoon asks the Models API in the background once a key is there: it may have been set since the start.
func (a *Agent) refreshSoon(ctx context.Context) {
	a.modelsLock.Lock()
	defer a.modelsLock.Unlock()
	if len(a.models) > 0 || a.refreshing {
		return
	}
	a.refreshing = true
	ctx = context.WithoutCancel(ctx) // it goes on once the request that asked for it is answered
	go func() {
		fault.Guard(a.Log, "The Models API could not be read", func() { a.RefreshModels(ctx) })
		a.modelsLock.Lock()
		a.refreshing = false
		a.modelsLock.Unlock()
	}()
}

// choice is a request's model and effort: those asked, else the conversation's last, else the settings'.
func (a *Agent) choice(model, effort string, meta *pyjson.Object) (string, string, error) {
	keptModel, keptEffort := a.keptChoice(meta)
	if model == "" {
		model = keptModel
	}
	if effort == "" {
		effort = keptEffort
	}
	if !slices.Contains(admin.Models, model) {
		return "", "", refuse.Invalidf("%s", "The model is one of "+strings.Join(admin.Models, ", "))
	}
	entry := a.modelEntry(model)
	label := entry.Text("label")
	if entry.Get("available") == false {
		return "", "", refuse.NotPossiblef("%s", label+" cannot be used with this Claude API key: choose another model")
	}
	efforts := texts(entry.Get("efforts"))
	if !slices.Contains(efforts, effort) {
		return "", "", refuse.Invalidf("%s", label+" takes the effort "+strings.Join(efforts, ", "))
	}
	return model, effort, nil
}

func texts(value any) []string {
	if list, is := value.([]string); is {
		return list
	}
	list, _ := value.([]any)
	out := make([]string, 0, len(list))
	for _, one := range list {
		out = append(out, pytext.Str(one))
	}
	return out
}

// keptChoice is the model and effort a conversation goes on with: its last, or the settings' for one begun before.
func (a *Agent) keptChoice(meta *pyjson.Object) (string, string) {
	model, effort := meta.Text("model"), meta.Text("effort")
	if !slices.Contains(admin.Models, model) {
		model = a.Settings.Model
	}
	if !slices.Contains(admin.Efforts, effort) {
		effort = a.Settings.Effort
	}
	return model, effort
}
