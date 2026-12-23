// Command wata-turbo-model measures the recorded turbos against an index, for the turbos that a backtest makes up from it
// where none was recorded:
//
//	wata-turbo-model calibrate --from 2026-10-13 --to 2026-10-19 --out calibration.json
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/backtest"
	"github.com/IOITI/wata/internal/backtest/modelled"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func main() { os.Exit(run()) }

func run() int {
	if len(os.Args) < 2 || os.Args[1] != "calibrate" {
		fmt.Fprintln(os.Stderr, "wata-turbo-model: the command is calibrate")
		return 2
	}
	from, asked := backtest.Prices{Config: program.Config}, modelled.Asked{}
	flags := flag.NewFlagSet("calibrate", flag.ExitOnError)
	first, last := flags.String("from", "", "the first `day` measured"), flags.String("to", "", "the last `day` measured")
	flags.StringVar(&asked.Indice, "indice", "us100", "the index whose turbos they are")
	underlying := flags.String("underlying", "dukascopy/us100", "the index the turbos are made up from: provider/key")
	side := flags.String("side", "bid", "which of its prices: bid or ask")
	zone := flags.String("timezone", "Europe/Paris", "the `timezone` of the days")
	flags.StringVar(&from.Data, "data", "database", "database (the configuration's), or files:<folder>")
	flags.StringVar(&from.Folder, "prices", "", "the price history `folder` (Dukascopy's days)")
	out := flags.String("out", "", "the `file` the measure is written in")
	low := flags.Bool("low-priority", false, "give way to everything else on the machine")
	_ = flags.Parse(os.Args[2:])
	if *low {
		process.Yield(process.LowestPriority)
	}
	refused := func(err error) int {
		fmt.Fprintf(os.Stderr, "turbo model: %v\n", err)
		return 2
	}
	var err error
	if asked.First, err = pytime.ParseDate(*first); err != nil {
		return refused(err)
	}
	if asked.Last, err = pytime.ParseDate(*last); err != nil {
		return refused(err)
	}
	if asked.Zone, err = pytime.Zone(*zone); err != nil {
		return refused(err)
	}
	provider, key, _ := strings.Cut(*underlying, "/")
	asked.Underlying = modelled.Underlying{Provider: provider, Key: key, Side: bars.Side(*side)}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	found, err := backtest.Measure(context.Background(), asked, from, log)
	if postgres.Failed(err) {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err != nil {
		return refused(err)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err == nil { //nolint:gosec // as the admin's own folders
		err = jsonfile.Write(*out, found.Object(), pyjson.Style{Indent: 2})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	for _, line := range found.Lines() {
		fmt.Println(line)
	}
	return 0
}
