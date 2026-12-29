// Package tools is what the AI agent may call: the research tools of Claude's MCP endpoint that are allowed it, called
// in process so with the same guards, schemas, answers and refusals, and its own, which propose and write nothing else.
//
// What differs from Claude Code's use of the endpoint:
//   - a study that outlasts its call hands back a job, waited for here, and backtest_wait waits until the runs end, so
//     that no call of the API is spent on waiting;
//   - the export tools answer JSON, never CSV (format is not offered), and an answer over AnswerChars is refused as one
//     asking for less; a script's source passes whole (pine_get), its list of versions cut;
//   - the caller is agent:<conversation> (made_via of its runs);
//   - a tool's picture comes back with its answer as bytes, MaxPictures a request.
//
// It also reads, through what the console gives it, the admin's health and its services' logs (OpsReads), LuxAlgo's tools
// (LuxAlgo) and its memory (Memory): never a service itself. Nothing here sets a rule's mode or reaches what trades.
package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/proposals"
	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// AnswerChars is what an answer may put into the model's context at most, the endpoint's own bound.
	AnswerChars = 32_000
	// MaxPictures is how many pictures one request keeps: each is sent the model again with every later call of the API
	// until the API clears old tool results.
	MaxPictures = 8
)

// The longer answers: one of LuxAlgo's prop-firm tools is described in 33,000 characters.
var longAnswers = map[string]int{"pine_get": 300_000, luxalgoTools: 64_000}

const (
	shownVersions = 20
	// How long one backtest_wait waits for its runs, and each look at them; and each wait for a job.
	waitSeconds     = 90 * 60
	waitStepSeconds = 40
	jobStepSeconds  = 45
)

const (
	proposeScript    = "propose_script_change"
	proposeRule      = "propose_rule_change"
	proposeSettings  = "propose_settings_change"
	proposeNewScript = "propose_new_script"
	proposeNewRule   = "propose_new_rule"
	proposePortfolio = "propose_portfolio"
	proposeAction    = "propose_action"
	taskDone         = "task_done"
	askOperator      = "ask_operator"
	showChart        = "show_chart"
	setVerdict       = "set_verdict"
	describeScript   = "describe_script"
	memorySave       = "memory_save"
	memoryForget     = "memory_forget"

	luxalgoTools = "luxalgo_tools"
	luxalgoCall  = "luxalgo_call"
	luxalgoSave  = "luxalgo_save_script"
	luxalgoKnown = "luxalgo_known"
	luxalgoView  = "luxalgo_view"

	opsHealth  = "ops_health"
	opsLogs    = "ops_logs"
	opsTrading = "ops_trading_now"
	opsChanges = "ops_changes"
	opsEngine  = "ops_engine"
	opsRelease = "ops_release"
)

// Result is what one of the endpoint's tools answered: its text, whether that is a refusal, and its picture.
type Result struct {
	Text    string
	IsError bool
	Picture []byte
}

// Research is Claude's MCP endpoint, called in process by the caller it is given (agent:<conversation>). An error is a
// failure nobody foresaw; a refusal is a Result that says so.
type Research interface {
	Call(ctx context.Context, caller, name string, arguments *pyjson.Object) (Result, error)
	// Wait waits so many seconds at most for the job a call handed back, said as that call's answer would have been.
	// running says it is not done yet.
	Wait(ctx context.Context, caller, name, job string, seconds int) (answer Result, running bool, err error)
}

// Memory is the agent's memory, written as agent:<conversation> by the request of that number. A refusal is an error of
// the refuse package's kinds.
type Memory interface {
	// Save keeps an entry; revision is the one it was read at (nil for a new one). action is what was done, "" when the
	// entry said all of it already.
	Save(conversation string, request int, name, kind, description, body string, revision any) (entry *pyjson.Object, action string, err error)
	Forget(conversation string, request int, name string, revision any, why string) (*pyjson.Object, error)
}

// LuxAlgo are LuxAlgo's tools as the admin calls them (its allowlist, its fixed context, its limits), and the origin of
// an indicator brought in, kept beside the scripts.
type LuxAlgo struct {
	// Tools are each tool WATA calls: its group, description and input schema.
	Tools func(ctx context.Context) (*pyjson.Object, error)
	// Call is LuxAlgo's answer as text; it fails, saying why, on what it refuses.
	Call func(ctx context.Context, tool string, arguments *pyjson.Object) (string, error)
	// Source is an indicator's whole source, its name, licence, owner and chart.
	Source func(ctx context.Context, slug string) (*pyjson.Object, error)
	// Keep records where a script came from: what Source gave, and who brought it in.
	Keep func(ctx context.Context, script string, found *pyjson.Object, by string) (*pyjson.Object, error)
	// Indicator is the indicator as LuxAlgo describes it, nil when it has none; it fails when it cannot be asked.
	Indicator func(ctx context.Context, slug string) (*pyjson.Object, error)
	// Known is what WATA knows of each; nil when it cannot say.
	Known func(ctx context.Context, slugs []string) (*pyjson.Object, error)
}

// Runs are the backtests as a verdict asks for one: refused (refuse.NotFound) when there is none of that id.
type Runs interface {
	Get(run string) (*pyjson.Object, error)
}

// Config is what the tools are made of. What the admin does not have is left nil.
type Config struct {
	// Listed are the endpoint's tools as it lists them (toolbox.Listed).
	Listed    []*pyjson.Object
	Research  Research
	Proposals *proposals.Proposals
	// Position is a position as WATA has it now, nil when it has none of that id.
	Position func(ctx context.Context, id string) (*pyjson.Object, error)
	Ops      *OpsReads
	LuxAlgo  *LuxAlgo
	Memory   Memory
	Verdicts *verdicts.Store
	// Actions is admin.ai_agent.action_proposals.
	Actions bool
	// Runs, Rules and Scripts are what a verdict or a How it works is about; Details writes the latter.
	Runs Runs
	// PortfolioName names a portfolio, and refuses (refuse.NotFound) one that is not kept; nil while backtests are off.
	PortfolioName func(id string) (string, error)
	Rules         Rules
	Scripts       Scripts
	Details       Details
	// Hypothesis checks a hypothesis a task leaves, as the research queue checks one.
	Hypothesis func(fields *pyjson.Object, today pytime.Date) (*pyjson.Object, error)
	// Redact is the admin's cleaning of secrets.
	Redact func(string) string
	Now    func() time.Time
}

// Rules are the signal rules as a verdict asks for one (pine.Rules).
type Rules interface {
	Rule(id string) (pine.Rule, error)
}

// Scripts are the Pine scripts as a How it works asks for one (pine.Scripts).
type Scripts interface {
	Script(id string) (pine.Script, error)
}

// Details writes what the Indicators pages say of a script beside its code.
type Details interface {
	SetFamily(id string, family any, by string) (*pyjson.Object, error)
	SaveHow(id, text string, revision int64, by string) (*pyjson.Object, error)
}

// Tools are the agent's tools: the list the model is given, and the sessions that run them.
type Tools struct {
	config      Config
	definitions []*pyjson.Object
	readOnly    map[string]bool
	// The studies of every request, one at a time.
	study sync.Mutex
}

var _ loop.Tools = (*Tools)(nil)

// New makes the list the model is given, from what the admin has. It fails when the endpoint lacks a tool allowed.
func New(config Config) (*Tools, error) {
	if config.Now == nil {
		config.Now = pytime.Now
	}
	k, err := readKit()
	if err != nil {
		return nil, err
	}
	listed := map[string]*pyjson.Object{}
	for _, tool := range config.Listed {
		listed[tool.Text("name")] = tool
	}
	t := &Tools{config: config, readOnly: map[string]bool{}}
	var missing []string
	for _, name := range k.agentTools {
		if config.Memory == nil && slices.Contains(k.memoryReads, name) {
			continue
		}
		tool, found := listed[name]
		if !found {
			missing = append(missing, name)
			continue
		}
		t.definitions = append(t.definitions, k.offered(tool))
		t.readOnly[name] = pyjson.Truthy(tool.In("annotations").Get("readOnlyHint"))
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("The research tools lack %s", strings.Join(missing, ", ")) //nolint:staticcheck // the sentence of the Python
	}
	t.definitions = append(t.definitions, k.own...)
	if config.Actions {
		t.definitions = append(t.definitions, k.action)
	}
	t.definitions = append(t.definitions, k.chart)
	if config.Verdicts != nil {
		t.definitions = append(t.definitions, k.verdict)
	}
	if config.Details != nil {
		t.definitions = append(t.definitions, k.describeScript)
	}
	if config.Memory != nil {
		t.definitions = append(t.definitions, k.memory...)
	}
	if config.Ops != nil {
		offered := config.Ops.offered()
		for _, own := range k.ops {
			if offered[own.Text("name")] {
				t.definitions = append(t.definitions, own)
			}
		}
	}
	if config.LuxAlgo != nil {
		for _, own := range k.luxalgo {
			if own.Text("name") != luxalgoKnown || config.LuxAlgo.Known != nil {
				t.definitions = append(t.definitions, own)
			}
		}
	}
	return t, nil
}

// Definitions is the list the model is given: each its name, description and input_schema. It is not to be changed.
func (t *Tools) Definitions() []*pyjson.Object { return t.definitions }

// HasLuxAlgo says whether the agent is given LuxAlgo's tools.
func (t *Tools) HasLuxAlgo() bool { return t.config.LuxAlgo != nil }

// ReviewsMay says whether a review that only reads may call a tool: what reads of the research (a study that saves
// nothing included), a chart, its verdict; never a run started, a script saved, a proposal, its memory changed or a
// conclusion written. Nor the admin's own reads or LuxAlgo's: a review's request holds the reviewed party's words, and its
// verdict line goes back to that party through the journal.
func (t *Tools) ReviewsMay(name string) bool {
	return name == showChart || name == setVerdict || t.readOnly[name]
}

func isOps(name string) bool {
	switch name {
	case opsHealth, opsLogs, opsTrading, opsChanges, opsEngine, opsRelease:
		return true
	}
	return false
}

// IsRead says whether a tool only reads, and may run beside others: never a study, which runs one at a time.
func (t *Tools) IsRead(name string) bool {
	return isOps(name) || name == luxalgoTools || name == luxalgoCall || name == luxalgoKnown ||
		t.readOnly[name] && !slices.Contains(studies, name)
}

// Session gives the calls of one request, as agent:<conversation>. task: a request of a research task, which may say it
// is done; readOnly: a review, which changes nothing but its verdict.
func (t *Tools) Session(_ context.Context, conversation string, task, readOnly bool) (loop.Session, error) {
	return &Session{tools: t, conversation: conversation, caller: "agent:" + conversation, task: task, readOnly: readOnly}, nil
}

// Session is the calls of one request. Its reads may run at once.
type Session struct {
	tools                *Tools
	conversation, caller string
	task, readOnly       bool
	// The charts this request drew, and the pictures its tools gave.
	lock             sync.Mutex
	charts, pictures int
}

// Close ends the session.
func (s *Session) Close() error { return nil }

// Offers says whether the agent is given this tool.
func (s *Session) Offers(name string) bool {
	return slices.ContainsFunc(s.tools.definitions, func(one *pyjson.Object) bool { return one.Text("name") == name })
}
