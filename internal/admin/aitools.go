package admin

import (
	"context"

	"github.com/IOITI/wata/internal/admin/agent/proposals"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/tools"
	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/admin/agentreads"
	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/luxalgo"
	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/releases"
	"github.com/IOITI/wata/internal/admin/toolbox"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the AI agent may call and what it proposes, made of what the console has.

// noResearch stands for the MCP endpoint until it is served by this console: its tools are listed, and each answers
// that it cannot be called.
type noResearch struct{}

const noResearchYet = "The research tools are not in this console yet"

func (noResearch) Call(context.Context, string, string, *pyjson.Object) (tools.Result, error) {
	return tools.Result{Text: noResearchYet, IsError: true}, nil
}

func (noResearch) Wait(context.Context, string, string, string, int) (tools.Result, bool, error) {
	return tools.Result{Text: noResearchYet, IsError: true}, false, nil
}

// liveRuns are the backtests as the proposals rest on them.
type liveRuns struct{ c *console }

func (r liveRuns) LiveSettings() (settings.Settings, error) { return r.c.runs.Live(nil) }
func (r liveRuns) Get(run string) (*pyjson.Object, error)   { return r.c.runs.Get(run) }

// agentProposals are what the agent proposes, kept with its conversations.
func (c *console) agentProposals(kept *store.Store) *proposals.Proposals {
	made := &proposals.Proposals{
		Store: kept, Scripts: c.shelf.Shelf.Scripts, Rules: c.rules.Rules, Origins: c.shelf.Shelf.Origins,
	}
	if c.BacktestsOn {
		made.Backtests = liveRuns{c}
	}
	return made
}

// agentMemory writes the memory as the agent does, in one of its conversations.
type agentMemory struct{ kept *memory.Store }

func (m agentMemory) Save(conversation string, request int, name, kind, description, body string, revision any,
) (*pyjson.Object, string, error) {
	return m.kept.Save(memory.Agent(conversation, &request), name,
		memory.Change{Kind: kind, Description: description, Body: body, Revision: revision})
}

func (m agentMemory) Forget(conversation string, request int, name string, revision any, why string,
) (*pyjson.Object, error) {
	return m.kept.Forget(memory.Agent(conversation, &request), name, revision, why)
}

// agentTools are the agent's: the endpoint's that it is allowed, its own, and what it reads of the console. kept is nil
// while its memory is off.
func (c *console) agentTools(made *proposals.Proposals, kept *memory.Store, scripts *pine.Scripts, rules *pine.Rules,
) (*tools.Tools, error) {
	listed, err := toolbox.Listed()
	if err != nil {
		return nil, err
	}
	config := tools.Config{
		Listed: listed, Research: noResearch{}, Proposals: made, Position: c.position, Ops: c.agentReads(),
		Verdicts: verdicts.New(c.Agent), Actions: c.AI.Actions, Rules: rules, Scripts: scripts,
		Details: c.shelf.Shelf.Details, Hypothesis: queue.CheckedItem, Redact: c.log.Secrets.Redact,
	}
	if c.BacktestsOn {
		config.Runs = c.runs
	}
	if kept != nil {
		config.Memory = agentMemory{kept}
	}
	if c.LuxAlgoOn {
		reads := luxalgo.Reads{Pages: c.library}
		config.LuxAlgo = &tools.LuxAlgo{
			Tools: reads.Tools, Call: reads.Call, Source: reads.Source, Keep: reads.Keep, Indicator: reads.Indicator,
			Known: func(_ context.Context, slugs []string) (*pyjson.Object, error) { return reads.Known(slugs) },
		}
	}
	all, err := tools.New(config)
	if err != nil {
		return nil, err
	}
	return all, nil
}

// agentReads is what the agent reads of the console itself.
func (c *console) agentReads() *tools.OpsReads {
	sources := agentreads.Sources{
		Health:   func(ctx context.Context) (*pyjson.Object, error) { return c.health.Object(c.health.Look(ctx)) },
		Overview: c.dashboard.Overview,
		Audit:    c.desk.Trail.Read,
		History: func(limit int) ([]*pyjson.Object, error) {
			var entries []*pyjson.Object
			for _, value := range c.editor.History(limit) {
				if entry, is := value.(*pyjson.Object); is {
					entries = append(entries, entry)
				}
			}
			return entries, nil
		},
		Engine:  c.monitor.EngineNow,
		Release: releaseReads{c.releasePages},
	}
	if c.AI.ReadsLogs {
		sources.Log = func(service string, lines int, level, contains string) (*pyjson.Object, error) {
			return logs.Folder(c.Logs).Read(service, logs.Asked{Lines: lines, Level: level, Words: contains},
				c.log.Secrets)
		}
	}
	return agentreads.Reads(sources)
}

// releaseReads is the Release page as the agent reads it.
type releaseReads struct{ pages *releases.Pages }

func (r releaseReads) Status(context.Context) (*pyjson.Object, error) { return r.pages.Status(), nil }
func (r releaseReads) Waiting(status *pyjson.Object) *pyjson.Object   { return releases.Waiting(status) }
func (r releaseReads) Applying(status *pyjson.Object) *pyjson.Object  { return r.pages.Applying(status) }

func (r releaseReads) Held(ctx context.Context, status *pyjson.Object) (map[string]string, error) {
	held, _, err := r.pages.Held(ctx, status)
	if err != nil {
		return nil, err
	}
	why := map[string]string{}
	for name, value := range held.All() {
		why[name], _ = value.(string)
	}
	return why, nil
}
