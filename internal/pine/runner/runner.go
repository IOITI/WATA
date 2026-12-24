// Package runner drives the program that runs Pine scripts: runner.mjs, one Node process, in lines of JSON over its
// standard input and output.
//
// It is started confined: Node's permissions let it read no file but its own, start no program or worker and load no
// addon; it gets no environment at all, so no secret; its memory is capped; and a request that takes too long ends it. What
// it answers is data for whoever asked to check, never trusted as more.
package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// Command is how Node runs a program confined: it reads no file but those of the program's folder, and its heap holds so
// many megabytes. The answers kept of a script are named after this command.
func Command(node, program string, megabytes int) []string {
	return []string{
		node, fmt.Sprintf("--max-old-space-size=%d", megabytes), "--permission",
		"--allow-fs-read=" + filepath.Dir(program), program,
	}
}

// FindNode is where Node is, since the runner gets no PATH to find it by.
func FindNode(node string) (path string, found bool) {
	path, err := exec.LookPath(node)
	return path, err == nil
}

// Failed is a request the runner refused, and goes on after: a script that does not compile or run, bars out of order.
type Failed struct {
	Said *pyjson.Object // its message and, where they are known, the file, the line and the column it is about
}

func (e *Failed) Error() string {
	text := "The runner failed"
	if message := e.Said.Get("message"); pyjson.Truthy(message) {
		text = pytext.Str(message)
	}
	if line := e.Said.Get("line"); pyjson.Truthy(line) {
		file := e.Said.Get("file")
		if !pyjson.Truthy(file) {
			file = "script"
		}
		text += fmt.Sprintf(" (%s, line %s)", pytext.Str(file), pytext.Str(line))
	}
	return text
}

func refusal(said any) error {
	if object, is := said.(*pyjson.Object); is {
		return &Failed{object}
	}
	return &Failed{pyjson.Obj("message", pytext.Str(said))}
}

// Down is a runner that is not running, ended, or took too long: it is to be started again.
type Down struct{ Why string }

func (e *Down) Error() string { return e.Why }

// Ask is another series than the chart's, which a script reads with request.security().
type Ask struct {
	Ticker, Timeframe string   // as the script names them
	From, To          *float64 // the times its bars open between, both included, in ms; nil for no limit
}

// Series answers an ask. What it refuses, the script is told.
type Series func(ctx context.Context, ask Ask) ([]bars.Candle, error)

func answered(ctx context.Context, ask *pyjson.Object, series Series) *pyjson.Object {
	made, err := series(ctx, readAsk(ask))
	if err != nil {
		return pyjson.Obj("answer", ask.Get("ask"), "error", err.Error())
	}
	return pyjson.Obj("answer", ask.Get("ask"), "bars", made)
}

func readAsk(ask *pyjson.Object) Ask {
	moment := func(name string) *float64 {
		if at, is := pyjson.Number(ask.Get(name)); is {
			return &at
		}
		return nil
	}
	ticker, _ := ask.Get("ticker").(string)
	timeframe, _ := ask.Get("timeframe").(string)
	return Ask{ticker, timeframe, moment("from"), moment("to")}
}

// Options are how a runner is driven.
type Options struct {
	Timeout      time.Duration // of a request, what it asks for included
	StartTimeout time.Duration // of its first words, which say what it is: 15 seconds where it is 0
	Series       Series
	// FirstStopped makes it the first program the kernel stops when the container runs short of memory: the shadow rules'.
	FirstStopped bool
	Log          *slog.Logger
}

// Versions say what the runner is.
type Versions struct{ PineTS, Node string }

// Object is how the versions are kept: with nothing in it for a runner that never ran.
func (v Versions) Object() *pyjson.Object {
	if v == (Versions{}) {
		return &pyjson.Object{}
	}
	return pyjson.Obj("pinets", v.PineTS, "node", v.Node)
}

// Runner is one process of the runner at a time, started again by whoever drives it. Its methods may be called from several
// goroutines: one request is made at a time.
type Runner struct {
	command []string
	options Options
	log     *slog.Logger
	turn    chan struct{} // held during a request
	asked   int64         // the requests made, the turn's

	mu       sync.Mutex
	child    *child // nil while it is stopped
	versions Versions
	starts   int

	stopFirst func(pid int) // asks the kernel to stop a program first
}

// New makes a runner of a command, not started.
func New(command []string, options Options) *Runner {
	if options.StartTimeout == 0 {
		options.StartTimeout = 15 * time.Second
	}
	return &Runner{command: command, options: options, log: logging.Named(options.Log, "src.ta_engine.runner"), turn: make(chan struct{}, 1), stopFirst: process.Kernel{}.StopFirst}
}

// Start starts the runner, again if it runs. It runs until it is stopped, or ctx ends.
func (r *Runner) Start(ctx context.Context) (Versions, error) {
	if err := r.take(ctx); err != nil {
		return Versions{}, err
	}
	defer r.give()
	r.Stop()
	started, err := begin(ctx, r.command, r.log)
	r.mu.Lock()
	r.child = started
	r.starts++
	r.mu.Unlock()
	if err != nil {
		return Versions{}, err
	}
	if r.options.FirstStopped {
		r.stopFirst(started.cmd.Process.Pid)
	}
	hello, err := r.request(ctx, pyjson.Obj("op", "hello"), r.options.StartTimeout)
	if err != nil {
		return Versions{}, err
	}
	pinets, _ := hello.Get("pinets").(string)
	node, _ := hello.Get("node").(string)
	versions := Versions{pinets, node}
	r.mu.Lock()
	r.versions = versions
	r.mu.Unlock()
	r.log.Info(fmt.Sprintf("Pine runner started: PineTS %s on Node %s.", pinets, node))
	return versions, nil
}

// Stop ends the runner, and the request under way.
func (r *Runner) Stop() { r.End(toEnd) }

// End is Stop for a runner that is given its own time to end by itself: one started with a profiler writes its profile then.
func (r *Runner) End(patience time.Duration) {
	r.mu.Lock()
	running := r.child
	r.child = nil
	r.mu.Unlock()
	if running != nil {
		running.stop(patience)
	}
}

func (r *Runner) now() *child {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.child
}

// Running says whether it runs.
func (r *Runner) Running() bool {
	running := r.now()
	return running != nil && !running.over()
}

// Versions are those it said when it last started.
func (r *Runner) Versions() Versions {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.versions
}

// Starts are how many times it was started.
func (r *Runner) Starts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.starts
}

// PID is its process, while it runs.
func (r *Runner) PID() (pid int, running bool) {
	child := r.now()
	if child == nil || child.over() {
		return 0, false
	}
	return child.cmd.Process.Pid, true
}

// Memory is what it holds, where the kernel says it and while it runs.
func (r *Runner) Memory() (process.Memory, bool) {
	pid, running := r.PID()
	if !running {
		return process.Memory{}, false
	}
	return process.Kernel{}.Memory(pid)
}

func (r *Runner) take(ctx context.Context) error {
	select {
	case r.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *Runner) give() { <-r.turn }

// Request asks the runner one thing and gives its answer, the series that it asks for given meanwhile. The error is a
// *Failed when the runner refuses, and goes on; a *Down when it is gone, or took too long and was stopped. It is killed when
// ctx ends before it answered: what it would answer is nobody's any more.
func (r *Runner) Request(ctx context.Context, message *pyjson.Object) (*pyjson.Object, error) {
	if err := r.take(ctx); err != nil {
		return nil, err
	}
	defer r.give()
	return r.request(ctx, message, r.options.Timeout)
}

func (r *Runner) request(ctx context.Context, message *pyjson.Object, patience time.Duration) (*pyjson.Object, error) {
	running := r.now()
	if running == nil || running.over() {
		return nil, &Down{"The Pine runner is not running"}
	}
	r.asked++
	limited, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	inTime := context.AfterFunc(limited, running.leave)
	answer, err := running.exchange(limited, message.Clone().Set("id", r.asked), r.asked, r.options.Series)
	if refused := (*Failed)(nil); inTime() && (err == nil || errors.As(err, &refused)) {
		return answer, err
	}
	switch {
	case ctx.Err() != nil:
		running.kill()
		return nil, ctx.Err()
	case limited.Err() != nil:
		err = &Down{"The Pine runner took longer than " + pynum.General(patience.Seconds(), 6) + " s: it was stopped"}
	}
	running.stop(toEnd)
	return nil, err
}
