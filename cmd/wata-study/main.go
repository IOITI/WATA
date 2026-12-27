// Command wata-study makes one study of a Pine script, in a process of its own that the console starts:
//
//	wata-study check|run|signals|rule|view --request request.json --out answer.json
//
// Everything it needs to know is in the request; it writes nothing but the answer and what the replay keeps of the
// runner's answers. It exits 0 when the answer is a study, 1 when it says why there is none (or when it could say
// nothing), elsewhere.Doubtful when it may be this server's doing, and 2 when it was not asked as above.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/elsewhere"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/rulecheck"
	"github.com/IOITI/wata/internal/research/study"
)

// A study gives way to the trading services, not as far down as a backtest: an answer is being waited for.
const niceness = 10

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

type asked struct {
	mode, request, out, data string
	node, root, prices       string
	cache, runner, checker   string
	command                  []string
	memory, timeout          int
}

func parse(args []string, errout io.Writer) (*asked, error) {
	a := &asked{}
	var command string
	flags := flag.NewFlagSet("wata-study", flag.ContinueOnError)
	flags.SetOutput(errout)
	flags.StringVar(&a.request, "request", "", "the `file` of the request")
	flags.StringVar(&a.out, "out", "", "the `file` the answer is written to")
	flags.IntVar(&a.memory, "memory-mb", study.DefaultMemory, "the runner's memory, in `megabytes`")
	flags.IntVar(&a.timeout, "timeout", int(study.DefaultTimeout/time.Second), "the `seconds` the runner may take over one request")
	flags.StringVar(&a.node, "node", "node", "the `program` that runs the Pine scripts")
	flags.StringVar(&a.root, "root", "", "the Technical Analysis `folder` (the configuration's by default)")
	flags.StringVar(&a.prices, "prices", "", "the price history `folder` (the configuration's by default)")
	flags.StringVar(&a.cache, "signal-cache", "", "the runner's answers kept in a `folder`, shared with the backtests")
	flags.StringVar(&a.data, "data", "database",
		"where Capital.com's and Saxo's bars are read: database (the configuration's), or files:<folder>")
	flags.StringVar(&a.runner, "runner", filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs"), "the Pine runner's `path`")
	flags.StringVar(&a.checker, "checker", rulecheck.CheckerPath(), "the Pine checker's `path`")
	flags.StringVar(&command, "runner-command", "", "a `command` in the place of Node and the Pine runner, its parts separated by U+001F")
	// The mode may stand anywhere among the flags.
	var modes []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			break
		}
		modes, args = append(modes, flags.Arg(0)), flags.Args()[1:]
	}
	switch {
	case len(modes) != 1 || !slices.Contains(study.Modes, modes[0]):
		return nil, fmt.Errorf("a study is one of %s", strings.Join(study.Modes, ", "))
	case a.request == "" || a.out == "":
		return nil, errors.New("--request and --out are asked")
	}
	a.mode = modes[0]
	if command != "" {
		a.command = strings.Split(command, "\x1f")
	}
	return a, nil
}

func run(args []string, errout io.Writer) int {
	a, err := parse(args, errout)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(errout, "wata-study:", err)
		return 2
	}
	process.Yield(niceness)
	runtime.GOMAXPROCS(1)
	log := slog.New(slog.NewTextHandler(errout, &slog.HandlerOptions{Level: slog.LevelWarn}))
	answer, doubt, err := a.study(context.Background(), log)
	if err == nil {
		err = write(a.out, answer)
	}
	switch {
	case err != nil:
		fmt.Fprintf(errout, "The study failed: %v\n", err)
		return 1
	case doubt != nil:
		fmt.Fprintf(errout, "Its answer may be this server's doing: %v\n", doubt)
		return elsewhere.Doubtful
	case !pyjson.Truthy(answer.Get("ok")):
		return 1
	}
	return 0
}

// study makes it. doubt is what may be this server's doing in its answer.
func (a *asked) study(ctx context.Context, log *slog.Logger) (answer *pyjson.Object, doubt, err error) {
	text, err := os.ReadFile(a.request)
	if err != nil {
		return nil, nil, err
	}
	read, err := pyjson.UnmarshalString(string(text))
	if err != nil {
		return nil, nil, err
	}
	request, is := read.(*pyjson.Object)
	if !is {
		return nil, nil, errors.New("the request is not an object")
	}
	config, err := program.Config()
	if err != nil {
		return nil, nil, err
	}
	made := &study.Study{
		Config: config, Engine: pine.DefaultEngineSettings(), Node: a.node, Runner: a.runner, Checker: a.checker,
		Command: a.command, Memory: a.memory, Timeout: time.Duration(a.timeout) * time.Second, Cache: a.cache, Log: log, Fault: fault,
	}
	root, prices := "/app/var/lib/admin/ta", history.Folder
	if config != nil {
		settings, err := admin.SettingsFrom(config)
		if err != nil {
			return nil, nil, err
		}
		root, prices = settings.Scripts, settings.Prices
		if made.Engine, err = pine.ReadEngineSettings(config); err != nil {
			return nil, nil, err
		}
	}
	if a.root != "" {
		root = a.root
	}
	if a.prices != "" {
		prices = a.prices
	}
	made.Scripts, made.Prices = pine.NewScripts(root), prices
	if files, is := strings.CutPrefix(a.data, "files:"); is {
		made.Files = files
	} else if a.data != "database" {
		answer, err = made.Failed(errors.New("--data is database or files:<folder>"))
		return answer, nil, err
	}
	answer, err = made.Do(ctx, a.mode, request)
	return answer, made.Doubt(), err
}

// fault says whether an error is this server's: its database refused, or was lost, or the kernel stopped the runner.
func fault(err error) bool {
	var down *runner.Down
	return postgres.Failed(err) || errors.As(err, &down) && strings.Contains(down.Why, killed)
}

// killed is how the end of a runner that the kernel stopped is said.
var killed = (-process.Exit(syscall.SIGKILL)).Said()

// write puts the answer in place at once: whoever reads it never sees a part of it.
func write(path string, answer *pyjson.Object) error {
	text, err := pyjson.Marshal(answer, pyjson.Style{})
	if err != nil {
		return err
	}
	partial := path + ".part"
	if err := os.WriteFile(partial, text, 0o644); err != nil {
		return err
	}
	return os.Rename(partial, path)
}
