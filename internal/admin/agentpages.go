package admin

import (
	"context"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/conversations"
	"github.com/IOITI/wata/internal/admin/agent/proposals"
	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/record"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/routines"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

// noAgent stands where the AI agent is off: nothing starts, and a routine run by hand is refused.
type noAgent struct{}

func (noAgent) Ready() bool { return false }

func (noAgent) Conversation(_ context.Context, id string) (*pyjson.Object, error) {
	return nil, refuse.NotFoundf("No conversation %s", id)
}

func (noAgent) CreateTask(context.Context, routines.Task) (string, error) {
	return "", refuse.NotPossiblef("The AI agent is off: switch it on in Configuration › AI agent")
}

// agentPages are the AI agent's pages and those of what stands around it: its memory, the research queue and the
// routines. The memory and the queue are kept whether the agent is on or not.
func (c *console) agentPages() error {
	now := time.Now
	waiting := queue.New(c.Agent, now)
	around := &routines.Routines{
		Store: routines.NewStore(c.Agent, now), Agent: noAgent{}, Config: c.ConfigPath, Now: now,
		Log: c.as("agent_routines"), Queue: waiting, Experiments: c.experimentObjects, Tired: c.tired,
	}
	agentPages := &conversations.Pages{
		Model: c.AI.Model, Desk: c.desk, TelegramSet: c.vault.TelegramSet, Editor: c.editor, Live: c.indicesLive,
		Testable: proposals.Testable, SettingsConfig: proposals.SettingsConfig,
	}
	memoryPages := &memory.Pages{Store: c.memory, Agent: c.AI.On, Used: c.AI.Memory, Desk: c.desk}
	if c.AI.On {
		agent, told, err := c.aiAgent(around, c.memory)
		if err != nil {
			return err
		}
		scripts := pine.NewScripts(c.Scripts)
		c.agent = agent
		agentPages.Agent, agentPages.Teller = agent, told
		agentPages.Scripts, agentPages.Rules = scripts, pine.NewRules(scripts)
		c.claudesResearch.Tasks = claudesTasks{agent: agent, teller: told, queue: waiting}
		memoryPages.Titles = func(context.Context) (map[string]any, error) { return agent.Titles() }
	}
	c.add(agentPages)
	c.add(memoryPages)
	queuePages := &queue.Pages{Queue: waiting, Agent: c.AI.On, Tired: c.tired}
	routinePages := &routines.Pages{Settings: c.AI, LuxAlgo: c.LuxAlgoOn, Desk: c.desk}
	if c.AI.On {
		routinePages.Routines = around
		queuePages.Autopilot = func() (*pyjson.Object, error) {
			loaded, err := around.Store.Load()
			if err != nil {
				return nil, err
			}
			for _, routine := range loaded.Objects("routines") {
				if routine.Get("kind") == "autopilot" {
					return routine, nil
				}
			}
			return nil, nil
		}
	}
	c.add(queuePages)
	c.add(routinePages)
	return nil
}

func (c *console) experimentObjects() ([]*pyjson.Object, error) {
	found, err := experiments.Server(c.Backtests).Experiments()
	if err != nil {
		return nil, err
	}
	objects := make([]*pyjson.Object, len(found))
	for i, experiment := range found {
		objects[i] = experiment.Object()
	}
	return objects, nil
}

// tired are the families whose hypotheses wait behind the others, from the track record.
func (c *console) tired(context.Context) (map[string]bool, error) {
	all, err := experiments.Server(c.Backtests).Experiments()
	if err != nil {
		return nil, err
	}
	var checks map[string]*pyjson.Object
	if c.BacktestsOn {
		checks = forwardChecks(filepath.Join(c.Backtests, "_research", "forward", "checks.json"))
	}
	return queue.Tired(record.Of(all, checks).Object()), nil
}

// forwardChecks are the newest forward check of each experiment, as far as the track record reads it.
func forwardChecks(path string) map[string]*pyjson.Object {
	kept, err := jsonfile.Object(path)
	if err != nil {
		return nil //nolint:nilerr // none are read then, as Python reads none
	}
	found, started := map[string]*pyjson.Object{}, map[string]string{}
	for _, value := range kept.In("checks").All() {
		entry, _ := value.(*pyjson.Object)
		experiment, at := entry.Text("experiment"), entry.Text("started_at")
		if _, known := found[experiment]; known && at <= started[experiment] {
			continue
		}
		judged := entry.In("judgement")
		found[experiment] = pyjson.Obj("state", entry.Get("state"), "verdict", judged.Get("verdict"),
			"cumulative", judged.Get("cumulative"), "days_tested", len(entry.List("days")))
		started[experiment] = at
	}
	return found
}
