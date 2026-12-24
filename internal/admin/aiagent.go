package admin

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/conversations"
	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/uploads"
	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/brief"
	"github.com/IOITI/wata/internal/admin/initiative"
	"github.com/IOITI/wata/internal/admin/luxalgo"
	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/record"
	"github.com/IOITI/wata/internal/admin/routines"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/vault"
)

// claudeAPI is the Claude API with the key sealed for the console, opened as it is asked for.
func (c *console) claudeAPI() (*claude.Provider, error) {
	if c.claude != nil {
		return c.claude, nil
	}
	made, err := claude.New(c.claudeKey, c.log.Secrets.Register)
	if err != nil {
		return nil, err
	}
	if c.looking {
		made.Through(nothingAsked{})
	}
	c.claude = made
	return made, nil
}

// claudeKey is it, "" when none is set.
func (c *console) claudeKey(ctx context.Context) (string, error) {
	value, err := c.vault.Open(ctx, vault.AnthropicAPI)
	if err != nil {
		return "", err
	}
	key, _ := value.Get("key").(string)
	return key, nil
}

// tryClaudeKey asks the API, with a key, for the model the agent is set to use.
func (c *console) tryClaudeKey(ctx context.Context, key string) (bool, string) {
	api, err := c.claudeAPI()
	if err != nil {
		return false, err.Error()
	}
	return api.CheckKey(ctx, key, c.AI.Model)
}

// aiAgent is the agent with what starts by itself around it, nil while it is off.
func (c *console) aiAgent(around *routines.Routines, kept *memory.Store) (*conversations.Agent, *teller.Teller, error) {
	api, err := c.claudeAPI()
	if err != nil {
		return nil, nil, err
	}
	scripts := pine.NewScripts(c.Scripts)
	rules := pine.NewRules(scripts)
	journal := store.New(c.Agent, c.as("agent.store"))
	made := c.agentProposals(journal)
	var remembered *memory.Store
	if c.AI.Memory {
		remembered = kept
	}
	tools, err := c.agentTools(made, remembered, scripts, rules)
	if err != nil {
		return nil, nil, err
	}
	c.proposed.Agent = made
	config := conversations.Config{
		Settings: c.AI, Store: journal,
		Uploads:  uploads.New(filepath.Join(c.Agent, "uploads"), unixNow, c.log.Secrets.Redact),
		Provider: api, Tools: tools, Proposals: made,
		Scripts: scripts, Rule: rules.Rule, Verdicts: verdicts.New(c.Agent),
		Position: c.position, Journal: c.journalOf, Key: c.claudeKey, Redact: c.log.Secrets.Redact,
		Publish: c.hub.Publish, Log: c.as("agent.service"), LoopLog: c.as("agent.loop"),
	}
	if c.BacktestsOn {
		config.Backtests, config.Experiments = c.runs, c.experimentObjects
	}
	if c.AI.Memory {
		config.Memory = kept
	}
	if c.LuxAlgoOn {
		config.LuxAlgo = luxalgo.Reads{Pages: c.library}.Indicator
	}
	var agent *conversations.Agent
	config.Brief = func(ctx context.Context, meta *pyjson.Object) (string, error) {
		return c.researchBrief(ctx, meta, around, agent)
	}
	agent = conversations.New(config)
	c.atEnd(agent.Close)

	told := teller.New(c.Agent, c.telegram.Send, time.Now, c.log.Secrets.Redact, c.as("agent_telegram"))
	told.Read(agent)
	around.Agent, around.Teller = routineAgent{agent}, told
	agent.OnTaskEnded(around.TaskEnded)

	jobs := initiative.Jobs{
		Agent: startingAgent{agent}, Settings: c.AI, Config: c.ConfigPath, Folder: c.Agent, Teller: told, Now: time.Now,
	}
	c.behind(agent.Run)
	c.behind(initiative.NewDebrief(jobs, prompts.Debrief(), initiative.QuietIn(c.book), c.as("agent_debrief")).Keep)
	c.behind(told.Keep)
	c.behind(initiative.NewBriefing(jobs, prompts.Briefing(), c.as("agent_briefing")).Keep)
	if c.AI.Triage.On {
		c.behind(c.triage(jobs, rules))
	}
	c.behind(initiative.NewDossiers(jobs, prompts.Dossier(), func() ([]pine.Rule, error) {
		loaded, err := rules.Load()
		return loaded.Rules, err
	}, c.rules.Unmet, c.as("agent_dossier")).Keep)
	c.behind(around.Keep)
	c.behind(initiative.NewSkeptic(jobs, experiments.Server(c.Backtests), prompts.Skeptic, c.as("agent_skeptic")).Keep)
	return agent, told, nil
}

func unixNow() float64 { return pytime.Timestamp(time.Now()) }

func (c *console) triage(jobs initiative.Jobs, rules *pine.Rules) func(context.Context) {
	watched := &initiative.Triage{
		Jobs: jobs, Log: c.as("agent_triage"), Prompt: prompts.Triage,
		Busy: func() bool { return c.releases.Applying(c.releases.Status()).Len() > 0 || c.plans.Busy() },
		PausedByGuard: func(ctx context.Context) (bool, error) {
			state, err := c.reader.RiskState(ctx)
			return !state.PausedByAccountGuard.IsZero(), err
		},
		LiveRules: func() (bool, error) {
			loaded, err := rules.Load()
			return slices.ContainsFunc(loaded.Rules, func(rule pine.Rule) bool {
				return rule.Mode == pine.Live
			}), err
		},
	}
	return func(ctx context.Context) { watched.Keep(ctx, c.hub) }
}

// journalOf are the signals the trader dealt with on a day.
func (c *console) journalOf(ctx context.Context, day pytime.Date) ([]*pyjson.Object, error) {
	return c.book.Received(ctx, bookDays(day))
}

// researchBrief is what a research task is told of the research so far: the experiment journal, the forward checks with
// their challenger board, the research queue and, for a routine's task, what its routine's task before concluded.
func (c *console) researchBrief(ctx context.Context, meta *pyjson.Object, around *routines.Routines,
	agent *conversations.Agent,
) (string, error) {
	task := meta.In("task")
	journal := experiments.Server(c.Backtests)
	all, err := journal.Experiments()
	if err != nil {
		return "", err
	}
	said := brief.Said{Family: task.In("hypothesis").Text("family"), Checks: pyjson.Obj()}
	checks := map[string]*pyjson.Object{}
	if c.forward != nil {
		said.Checks = c.forward.OfExperiments()
		for id, value := range said.Checks.All() {
			checks[id], _ = value.(*pyjson.Object)
		}
		for _, value := range c.forward.Board() {
			if line, is := value.(*pyjson.Object); is {
				said.Board = append(said.Board, line)
			}
		}
	}
	found := record.Of(all, checks)
	said.Record = found.Object()
	for _, experiment := range all {
		said.Experiments = append(said.Experiments, experiment.Object())
	}
	waiting, err := queue.New(c.Agent, time.Now).Load(queue.Tired(said.Record))
	if err != nil {
		return "", err
	}
	said.Queue = waiting.Objects("items")
	if said.LastTask, err = lastTaskOf(ctx, around, agent, task.Text("by"), meta.Text("id")); err != nil {
		return "", err
	}
	if box := journal.LockBox(); box != nil {
		said.LockBox = box.Object()
	}
	return brief.Of(said), nil
}

// lastTaskOf is what a routine's task before this one concluded, nil for a task of no routine.
func lastTaskOf(ctx context.Context, around *routines.Routines, agent *conversations.Agent, by, conversation string,
) (*pyjson.Object, error) {
	id, is := strings.CutPrefix(by, "routine:")
	if !is {
		return nil, nil
	}
	loaded, err := around.Store.Load()
	if err != nil {
		return nil, err
	}
	for _, routine := range loaded.Objects("routines") {
		if routine.Text("id") != id {
			continue
		}
		for _, run := range routine.Objects("runs") {
			before := run.Get("conversation")
			if before == nil || before == conversation {
				continue
			}
			found, err := agent.Conversation(ctx, run.Text("conversation"))
			if err != nil {
				continue // gone, or unreadable: the one before it says
			}
			task := found.In("task")
			if state := task.Get("state"); state != "done" && state != "ended" {
				continue
			}
			concluded := task.In("conclusion")
			because := "ended: " + cmp.Or(task.Text("ended_because"), "None")
			conclusion := concluded.Get("conclusion")
			if !pyjson.Truthy(conclusion) {
				conclusion = because
			}
			return pyjson.Obj("conclusion", conclusion, "next_steps", concluded.Get("next_steps")), nil
		}
		break
	}
	return nil, nil
}

// routineAgent is the agent as the routines ask it.
type routineAgent struct{ *conversations.Agent }

func (a routineAgent) CreateTask(ctx context.Context, task routines.Task) (string, error) {
	model, _ := task.Model.(string)
	effort, _ := task.Effort.(string)
	meta, err := a.Agent.CreateTask(ctx, conversations.Task{
		Goal: task.Goal, By: task.By, Budget: task.Budget, Model: model, Effort: effort, Hypothesis: task.Hypothesis,
	})
	if err != nil {
		return "", err
	}
	return meta.Text("id"), nil
}

// startingAgent is it as what starts by itself asks it.
type startingAgent struct{ *conversations.Agent }

func (a startingAgent) Create(ctx context.Context, ask initiative.Ask) (string, error) {
	model, _ := ask.Model.(string)
	effort, _ := ask.Effort.(string)
	meta, err := a.Agent.Create(ctx, conversations.Ask{
		Subject: ask.Subject, Prompt: ask.Prompt, By: ask.By, Model: model, Effort: effort, Job: ask.Job, Debrief: ask.Debrief,
	})
	if err != nil {
		return "", err
	}
	return meta.Text("id"), nil
}

func bookDays(day pytime.Date) book.Days { return book.Days{From: &day, To: &day} }
