package tools

import (
	"context"
	"errors"
	"math"
	"math/big"
	"strconv"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/autopsy"
	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/dayindicator"
	"github.com/IOITI/wata/internal/admin/docs"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/endpoint/protocol"
	"github.com/IOITI/wata/internal/admin/endpoint/pydantic"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Research is everything the tools may reach: what they read, and the little they do. Nothing that trades, edits the
// configuration or speaks for the operator is among it (boundary_test.go).
type Research struct {
	Zone    *time.Location // the trading timezone
	Journal Journal

	// The data tools.
	Records     Records
	Assets      Assets
	History     History // nil when there is none
	Coverage    Coverer // nil while backtests are switched off
	Execution   Executed
	TradeLedger Ledger

	// The Pine tools.
	Scripts    *pine.Scripts
	Rules      *rulehistory.Store // nil without signal rules
	Details    Details            // nil when there are none
	Origins    Origins
	RuleChecks RuleChecks                     // nil when there is none
	Studies    Studies                        // nil when there are none
	Config     func() (*pyjson.Object, error) // config.json as it is now
	Drawn      dayindicator.Source
	Limits     endpoint.Limits

	// The backtests' tools.
	Backtests Backtests // nil while backtests are switched off
	Requests  Requester
	Bars      autopsy.Bars
	FreeDisk  func() (gigabytes float64, known bool)
	Now       func() time.Time

	Tasks TaskWork // nil while the AI agent is off

	// The experiments' and the rules' tools, and the memory's.
	Forward    Forward // nil while backtests are off
	Signals    Engine
	EdgeWatch  EdgeWatch  // nil while backtests are off
	LiveChecks LiveChecks // nil while backtests are off
	Sizes      Sizes      // nil while backtests are off
	Twins      Twins      // as Sizes
	Portfolios Portfolios // as Sizes
	Readiness  Readiness  // nil without the rule checks
	Memory     Memory
	MarketDays MarketDays // nil when the admin has none
	Guide      *docs.Guide

	// What status alone reads.
	Version    string
	Code       string                // the digest of the code a run made now is made with
	Release    func() *pyjson.Object // what runs and what waits, in short; nil for none
	Export     Exported
	PineRunner func() bool // whether the runner and Node are there

	mu     sync.Mutex
	asked  map[string]string // the runs asked for under an idempotency key
	asking sync.Mutex        // one backtest asked for a task at a time
}

// Journal is the experiment journal as the tools use it.
type Journal interface {
	lockBox
	Get(id string) (*experiments.Experiment, error)
	New(opening experiments.Opening) (*pyjson.Object, error)
	Experiments() ([]*experiments.Experiment, error)
	Families() ([]experiments.Family, error)
	RecordTrials(id string, trials int64, note string) (*pyjson.Object, error)
	Conclude(id, verdict, notes, candidate string, checks *pyjson.Object) (*pyjson.Object, error)
	SetLockBox(first pytime.Date, last *pytime.Date, setBy *string, onlyWider bool) (*experiments.LockBox, error)
	RecordRun(id, run, kind string, trials int64, lockbox bool, note string) (*pyjson.Object, error)
	FamilyTrials(family string) (int64, error)
}

// Server runs the tools: what /mcp calls, and the AI agent in this process.
type Server struct {
	research *Research
	runner   *endpoint.Runner
	tools    map[string]endpoint.Tool
}

// NewServer gives the tools what they reach.
func NewServer(research *Research, runner *endpoint.Runner) *Server {
	s := &Server{research: research, runner: runner, tools: map[string]endpoint.Tool{}}
	for _, family := range [][]endpoint.Tool{s.research.data(), s.research.pineTools(), s.research.backtestTools(), s.research.taskTools(),
		s.research.experimentTools(), s.research.ruleTools(), s.research.memoryTools(),
		s.research.dayMapTools(), s.research.marketTools(), s.research.portfolioTools(), s.research.docsTools(), s.statusTools()} {
		for _, tool := range family {
			s.tools[tool.Name] = tool
		}
	}
	return s
}

// Call carries out a call: its arguments checked against the tool's schema, then the tool. The context says who calls
// (endpoint.WithCaller).
func (s *Server) Call(ctx context.Context, name string, given *pyjson.Object) protocol.Answer {
	tool, has := s.tools[name]
	listed := Offer().Tool(name)
	if !has || listed == nil {
		return protocol.Refusal("Unknown tool: " + name)
	}
	arguments, wrong := pydantic.Arguments(listed.In("inputSchema"), given)
	if len(wrong) > 0 {
		return protocol.Refusal("Error executing tool " + name + ": " + pydantic.Text(name+"Arguments", wrong))
	}
	return s.runner.Call(ctx, tool, arguments)
}

// Offer is what the endpoint serves.
func (s *Server) Offer() protocol.Offer {
	offered := Offer()
	return protocol.Offer{Name: offered.Name, Title: offered.Title, Instructions: offered.Instructions,
		Tools: offered.List(), Prompts: offered.Prompts, Call: s.Call}
}

// ── the arguments, once checked against the schema ──

// whole is a whole number; one too large for an int64 is the largest there is, which every bound refuses.
func whole(arguments *pyjson.Object, name string) int64 {
	switch value := arguments.Get(name).(type) {
	case *big.Int:
		if value.Sign() < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	default:
		n, _ := pyjson.Whole(value)
		return n
	}
}

// day is a day given, nil for none.
func day(arguments *pyjson.Object, name string) *pytime.Date {
	text, is := arguments.Get(name).(string)
	if !is {
		return nil
	}
	date, err := pytime.ParseDate(text)
	if err != nil {
		return nil
	}
	return &date
}

// oneDecimal is a number written with one decimal.
func oneDecimal(x float64) string { return strconv.FormatFloat(x, 'f', 1, 64) }

// unknownRun names the run that is not there, as the Python's tools do.
func unknownRun(err error, id string) error {
	if errors.Is(err, backtests.ErrUnknown) {
		return refuse.NotFoundf("No such backtest: %s", id)
	}
	return err
}

func asRefused(err error) (*refuse.Error, bool) { return errors.AsType[*refuse.Error](err) }
