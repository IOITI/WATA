// Package rulecheck says whether a Pine script can become a signal rule as it is: what the checker process reads in its
// source, and what a run test on recorded bars found. A backtest runs a whole engine day at once and takes every bar's
// alerts from that run, while live each new bar is the last of its run: a run ending at a bar is what live had then, and
// its alerts, there and at the bars before, are set against the day's run's.
//
// Everything but the Checker is pure: the study runs the windows, this package says what came of them.
package rulecheck

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	checkerMemory  = 256 // MB
	checkerTimeout = 20 * time.Second
)

// CheckerPath is where check.mjs is: TradingView's rules, WATA's tickers and the rule check, built from the admin's
// TypeScript.
func CheckerPath() string {
	return filepath.Join(program.Root(), "src", "ta_engine", "checker", "check.mjs")
}

// ErrNoChecker is no Node, or no built checker: the rule check of a source cannot be made here.
var ErrNoChecker = errors.New("The checker is not there: Node 24 and check.mjs (npm run build:checker)") //nolint:staticcheck // the sentence of the Python

// Library is one a source imports, as the checker reads it.
type Library struct {
	ID, Name string
	Version  int
	Source   string
}

// Checker is one checker process, started when first asked, one request at a time: a service that checks many sources
// keeps it, a study starts it for its own. It is not for several goroutines at once.
type Checker struct {
	Node, Path string
	Log        *slog.Logger

	running  *runner.Runner
	versions *pyjson.Object
}

// NewChecker is the checker of that Node, "node" for the one of the PATH.
func NewChecker(node string) *Checker { return &Checker{Node: node, Path: CheckerPath()} }

// Versions are those of the validator, the rule check and Node, once it has started.
func (c *Checker) Versions() *pyjson.Object { return c.versions }

// started is the process, started when there is none. It lives until Stop: the console asks for its pages, and one that is
// answered must not take the process along that the next will ask.
func (c *Checker) started(ctx context.Context) (*runner.Runner, error) {
	if c.running != nil && c.running.Running() {
		return c.running, nil
	}
	ctx = context.WithoutCancel(ctx)
	node, found := runner.FindNode(c.Node)
	if info, err := os.Stat(c.Path); !found || err != nil || !info.Mode().IsRegular() {
		return nil, ErrNoChecker
	}
	c.running = runner.New(runner.Command(node, c.Path, checkerMemory), runner.Options{
		Timeout: checkerTimeout, Log: c.Log,
		Series: func(context.Context, runner.Ask) ([]bars.Candle, error) {
			return nil, errors.New("The checker reads no series") //nolint:staticcheck // the sentence of the Python
		},
	})
	if _, err := c.running.Start(ctx); err != nil {
		return nil, err
	}
	hello, err := c.running.Request(ctx, pyjson.Obj("op", "hello"))
	if err != nil {
		return nil, err
	}
	c.versions = pyjson.Obj("validator", hello.Get("validator"), "rule_check", hello.Get("rule_check"), "node", hello.Get("node"))
	return c.running, nil
}

// Read is what the checker reads in a source with its libraries.
type Read struct {
	Check       *pyjson.Object // its findings, alerts and candidates
	TradingView []any          // TradingView's rules
	// Probe is the script with every bar read as the last of its run, for the run test; asked for only, and never kept
	// in a report.
	Probe any
}

// RuleCheck reads a source.
func (c *Checker) RuleCheck(ctx context.Context, source string, libraries []Library, probe bool) (*Read, error) {
	running, err := c.started(ctx)
	if err != nil {
		return nil, err
	}
	given := make([]any, len(libraries))
	for i, one := range libraries {
		given[i] = pyjson.Obj("id", one.ID, "name", one.Name, "version", one.Version, "source", one.Source)
	}
	answer, err := running.Request(ctx, pyjson.Obj("op", "rule_check", "source", source, "libraries", given))
	if err != nil {
		return nil, err
	}
	read := &Read{Check: answer.In("check"), TradingView: answer.List("tradingview_rules")}
	if read.Check == nil {
		read.Check = &pyjson.Object{}
	}
	if read.TradingView == nil {
		read.TradingView = []any{}
	}
	if probe {
		read.Probe = answer.Get("probe")
	}
	return read, nil
}

// Validate is what TradingView's rules (v6) and WATA's tickers say of a source; nil for one the checker refuses, without
// its version.
func (c *Checker) Validate(ctx context.Context, source string) ([]any, error) {
	running, err := c.started(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := running.Request(ctx, pyjson.Obj("op", "validate", "source", source))
	var refused *runner.Failed
	if errors.As(err, &refused) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if found := answer.List("diagnostics"); found != nil {
		return found, nil
	}
	return []any{}, nil
}

// Stop ends the process.
func (c *Checker) Stop() {
	if c.running != nil {
		c.running.Stop()
		c.running = nil
	}
}

// Digest is what a report is kept by: the source and its libraries, as each one's name, version and source.
func Digest(source string, libraries []Library) string {
	sum := func(text []byte) string {
		of := sha256.Sum256(text)
		return hex.EncodeToString(of[:])
	}
	pins := slices.Clone(libraries)
	for i := range pins {
		pins[i].Source = sum([]byte(pins[i].Source))
	}
	slices.SortFunc(pins, func(a, b Library) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Version, b.Version), cmp.Compare(a.Source, b.Source))
	})
	listed := make([]any, len(pins))
	for i, pin := range pins {
		listed[i] = []any{pin.Name, pin.Version, pin.Source}
	}
	return sum(pyjson.MustMarshal([]any{source, listed}, pyjson.Style{}))
}
