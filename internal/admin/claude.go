package admin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	agenttools "github.com/IOITI/wata/internal/admin/agent/tools"
	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/docs"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/endpoint/protocol"
	"github.com/IOITI/wata/internal/admin/endpoint/tools"
	"github.com/IOITI/wata/internal/admin/enginemonitor"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/admin/mcptokens"
	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/researchpages"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"golang.org/x/sys/unix"
)

// claudes puts together what Claude reaches of the console: its MCP endpoint on /mcp, and the same tools called in this
// process by the AI agent, under its own name and with a log of its own. It comes after every part whose work the tools
// read, and before the agent, which takes c.agentResearch.
func (c *console) claudes() {
	now := time.Now
	c.memory = memory.New(c.Agent, now, c.log.Secrets.Redact, c.as("agent_memory"))
	c.tokens = mcptokens.New(c.writer, c.FormerTokens, c.as("mcp_server.tokens"))
	c.atEnd(c.tokens.Close)
	c.pause = endpoint.OpenPause(filepath.Join(filepath.Dir(c.FormerTokens), "mcp_pause.json"), c.as("mcp_server.pause"))
	c.calls = endpoint.NewCalls(filepath.Join(c.Logs, ownLog, "mcp.jsonl"), c.as("mcp_server.calls"))
	c.behind(c.tokens.Keep)

	runner := func(calls *endpoint.Calls) *endpoint.Runner {
		return &endpoint.Runner{Calls: calls, Jobs: &endpoint.Jobs{}, Log: c.as("mcp_server.budget")}
	}
	agentCalls := endpoint.NewCalls(filepath.Join(c.Logs, ownLog, "agent.jsonl"), c.as("mcp_server.calls"))
	agents := runner(agentCalls)
	c.agentResearch = agentTools{tools.NewServer(c.reach(), agents), agents}

	// The AI agent's service gives these their tasks (Tasks) once it is made: an agent's own requests never work its
	// tasks through these tools.
	c.claudesResearch = c.reach()
	served := tools.NewServer(c.claudesResearch, runner(c.calls))
	c.add(claudesEndpoint{on: c.EndpointOn, served: served, gate: endpoint.Gate{
		Tokens: c.tokens, Address: c.desk.Proxies.Address, Paused: c.pause.Paused, Log: c.as("mcp_server.gate"),
	}, version: c.version})

	pages := &researchpages.Pages{
		Enabled: c.EndpointOn, Pause: c.pause, Tokens: c.tokens, Limits: c.Endpoint, Calls: c.calls,
		Scripts: c.claudesResearch.Scripts, Rules: c.claudesResearch.Rules.Rules, Studies: c.studies,
		Backtests: c.runs, Journal: c.journal, StrategyName: c.market.StrategyName, Desk: c.desk,
	}
	if c.BacktestsOn {
		pages.Forward = c.forward
	}
	c.add(pages)
}

// reach is what the tools reach: its own for each caller of them, who keeps what it asked for.
func (c *console) reach() *tools.Research {
	runtime := filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs")
	found := &tools.Research{
		Zone: c.Zone, Journal: c.journal, Records: c.book, Assets: c.assets, History: c.prices,
		Execution: c.requests,
		TradeLedger: func(ctx context.Context, from, to *pytime.Date) (*ledger.Ledger, error) {
			return ledger.Read(ctx, c.reader, c.Zone, from, to)
		},
		Scripts: c.scripts, Rules: c.rules, Details: c.details, Origins: c.origins,
		RuleChecks: c.checks, Readiness: c.checks, Studies: c.studies, Config: c.written,
		Drawn:    c.drawn(),
		Limits:   c.Endpoint,
		Requests: c.requests, Bars: minutesOf(c.assets), FreeDisk: func() (float64, bool) { return freeGigabytes(c.Backtests) },
		Now: time.Now, Signals: enginemonitor.Records{DB: c.reader, Zone: c.Zone}, Memory: c.memory, MarketDays: c.market, Guide: docs.Read(),
		Version: c.version, Code: backtests.MadeWith(), Release: c.releaseSummary, Export: c.research,
		PineRunner: func() bool {
			_, there := runner.FindNode("node")
			kept, err := os.Stat(runtime)
			return there && err == nil && kept.Mode().IsRegular()
		},
	}
	if c.BacktestsOn {
		found.Backtests, found.Coverage, found.Forward = c.runs, c.requests, c.forward
		found.EdgeWatch, found.LiveChecks, found.Sizes, found.Twins, found.Portfolios = c.watch, c.live, c.sizes, c.twins, c.portfolios
	}
	return found
}

// releaseSummary is what the Release page says runs, in short: nil while watadeploy has said nothing.
func (c *console) releaseSummary() *pyjson.Object {
	if c.releases == nil {
		return nil
	}
	return c.releases.Summary()
}

// freeGigabytes is what is left of the disk a folder is on, to those who are not root.
func freeGigabytes(folder string) (float64, bool) {
	if folder == "" {
		folder = "."
	}
	var disk unix.Statfs_t
	if err := unix.Statfs(folder, &disk); err != nil {
		return 0, false
	}
	return float64(disk.Bavail) * float64(disk.Bsize) / (1 << 30), true
}

// claudesEndpoint is /mcp, there only while it is switched on.
type claudesEndpoint struct {
	on      bool
	served  *tools.Server
	gate    endpoint.Gate
	version string
}

func (e claudesEndpoint) Routes(doors operator.Doors) {
	if !e.on {
		return
	}
	offer := e.served.Offer()
	offer.Version = e.version
	handler := e.gate.Guard(protocol.Handler(offer))
	doors.Open.Exactly("/mcp", handler)
	doors.Open.Exactly("/mcp/", handler)
}

// agentTools are the endpoint's tools as the AI agent calls them.
type agentTools struct {
	served *tools.Server
	runner *endpoint.Runner
}

func (a agentTools) Call(ctx context.Context, caller, name string, arguments *pyjson.Object) (agenttools.Result, error) {
	answer := a.served.Call(endpoint.WithCaller(ctx, endpoint.Caller{Name: caller, ID: "agent"}), name, arguments)
	return result(answer), ctx.Err()
}

func (a agentTools) Wait(ctx context.Context, caller, name, job string, seconds int) (agenttools.Result, bool, error) {
	answer, running, err := a.runner.Wait(endpoint.WithCaller(ctx, endpoint.Caller{Name: caller, ID: "agent"}), name, job,
		float64(seconds))
	return result(answer), running, err
}

// result is an answer of the endpoint as the agent reads it: its texts, and its first picture.
func result(answer protocol.Answer) agenttools.Result {
	found := agenttools.Result{IsError: answer.IsError}
	texts := []string{}
	for _, block := range answer.Content {
		if block.PNG == nil {
			texts = append(texts, block.Text)
		} else if found.Picture == nil {
			found.Picture = block.PNG
		}
	}
	found.Text = strings.Join(texts, "\n")
	return found
}
