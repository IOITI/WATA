// Command wata-backtest makes a backtest from its folder, as the admin's service prepared it. It exits 0 when it is done,
// 1 when it failed and 2 when the folder does not hold a run.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/IOITI/wata/internal/backtest"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/program"
)

func main() { os.Exit(run()) }

func run() int {
	asked := backtest.Asked{
		Version: program.Version(), Out: os.Stdout, Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Config: func() (*config.Config, error) {
			path := os.Getenv("WATA_CONFIG_PATH")
			if path == "" {
				return nil, nil
			}
			return config.Load(path)
		},
	}
	flag.StringVar(&asked.Folder, "run", "", "the run's `folder`")
	flag.StringVar(&asked.Data, "data", "database",
		"database (the configuration's), files:<folder>, or model:<calibration.json> (turbos made up from an index)")
	flag.StringVar(&asked.Files, "files", "", "with model:, the `folder` of recorded files the index is read from (else the database)")
	flag.StringVar(&asked.Prices, "prices", "", "the price history `folder` (Dukascopy's days); the admin's by default")
	flag.StringVar(&asked.Node, "node", "node", "the `program` that runs the Pine scripts")
	flag.StringVar(&asked.SignalCache, "signal-cache", "", "a `folder` where the runner's answers are kept, and read back by later runs")
	flag.StringVar(&asked.Code, "code", "", "the `digest` of the code that decides a run's result, which the run is said to be made with")
	flag.StringVar(&asked.Runner, "runner", filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs"), "the Pine runner's `path`")
	command := flag.String("runner-command", "", "a `command` in the place of Node and the Pine runner, its parts separated by U+001F")
	low := flag.Bool("low-priority", false, "give way to everything else on the machine")
	flag.Parse()
	if asked.Folder == "" || flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "wata-backtest: the run's folder is asked with --run")
		return 2
	}
	if *command != "" {
		asked.Command = strings.Split(*command, "\x1f")
	}
	if *low {
		process.Yield(process.LowestPriority)
		// One processor, as the Python's: the trading services share the server's two.
		runtime.GOMAXPROCS(1)
	}
	err := backtest.Run(context.Background(), asked)
	if err == nil {
		return 0
	}
	if none, is := errors.AsType[*backtest.NotARun](err); is {
		fmt.Fprintln(os.Stderr, none)
		return 2
	}
	fmt.Fprintf(os.Stderr, "The backtest failed: %v\n", err)
	return 1
}
