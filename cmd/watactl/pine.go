package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// theRunner is where package.sh leaves the program that runs the Pine scripts.
func theRunner() string {
	return filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs")
}

// onlyWarnings is a log for whoever runs a command: its answer is on the standard output, alone.
func onlyWarnings(wrong io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(wrong, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

func tryRunner(ctx context.Context, out, wrong io.Writer) int {
	said, err := runner.Try(ctx, "node", theRunner(), onlyWarnings(wrong))
	if err != nil {
		fmt.Fprintln(wrong, "The Pine runner does not work here:", err)
		return 1
	}
	fmt.Fprintf(out, "%s\n", pyjson.MustMarshal(said, pyjson.Style{}))
	return 0
}

// where is where a command finds what it runs, when the configuration is not to say it.
type where struct{ scripts, prices, files, node string }

// place opens it, as the configuration of WATA_CONFIG_PATH says when there is one. What is to be told of either is said on
// wrong.
func (w *where) place(wrong io.Writer) (*replay.Place, error) {
	c, err := program.Config()
	if err != nil {
		return nil, err
	}
	log, engine, scripts, prices := onlyWarnings(wrong), pine.DefaultEngineSettings(), "/app/var/lib/admin/ta", history.Folder
	if c != nil {
		for _, warning := range c.Warnings {
			fmt.Fprintln(wrong, warning)
		}
		settings, err := admin.SettingsFrom(c)
		if err != nil {
			return nil, err
		}
		if engine, err = pine.ReadEngineSettings(c); err != nil {
			return nil, err
		}
		scripts, prices = settings.Scripts, settings.Prices
	}
	return &replay.Place{
		Scripts: pine.NewScripts(cmp.Or(w.scripts, scripts)), Engine: engine, Node: w.node, Runner: theRunner(), Log: log,
		Prices: func(provider string) (*history.Assets, error) {
			return history.Open(c, provider, cmp.Or(w.prices, prices), w.files, log)
		},
	}, nil
}

// chartFlags are what the replay and the benchmark both take: a rule, or a script and the chart to run it on.
func chartFlags(flags *flag.FlagSet, asked *replay.Asked, w *where) {
	flags.StringVar(&asked.Rule, "rule", "", "a signal rule, by its `id`")
	flags.StringVar(&asked.Script, "script", "", "a script, by its `id`")
	flags.IntVar(&asked.Version, "version", 0, "the `number` of the script's version (its current one by default)")
	flags.StringVar(&asked.Asset, "asset", "", "the `asset` a script runs on: capital/<EPIC>, saxo/<id> or dukascopy/<label>")
	asked.Side = bars.BidSide
	flags.Func("side", "the `side` of its prices, bid or ask (default bid)", func(side string) error {
		if asked.Side = bars.Side(side); asked.Side != bars.BidSide && asked.Side != bars.AskSide {
			return errors.New("it is bid or ask")
		}
		return nil
	})
	flags.StringVar(&asked.Bars, "bars", "1", "minutes (1, 5, 60), seconds (10S, 45S, 90S), from 10 seconds to a day, or R<ticks> for range `bars`")
	flags.StringVar(&asked.Inputs, "inputs", "{}", "the inputs set, as `JSON` by their id: {\"in_0\": 12}")
	flags.Func("map", "`TITLE=ACTION` for an alertcondition (repeatable)", func(mapping string) error {
		asked.Map = append(asked.Map, mapping)
		return nil
	})
	flags.BoolVar(&asked.Messages, "messages", false, "read every alert, and every alert() call, as a message")
	flags.StringVar(&asked.Indice, "indice", "us100", "the `indice` of the signals")
	flags.Func("history-days", "the `days` of bars before each day (the rule's own, else the engine's configuration)", func(text string) error {
		days, err := strconv.Atoi(text)
		asked.HistoryDays = &days
		return err
	})
	flags.Func("restart-time", "the engine's restart_time, `HH:MM` UTC (its configuration by default)", func(clock string) error {
		asked.RestartTime = &clock
		return nil
	})
	flags.StringVar(&w.scripts, "root", "", "the Technical Analysis `folder` (the configuration's by default)")
	flags.StringVar(&w.prices, "prices", "", "the price history `folder`, Dukascopy's days (the configuration's by default)")
	flags.StringVar(&w.node, "node", "node", "the `program` that runs the Pine runner")
}

func dayFlag(flags *flag.FlagSet, day *pytime.Date, name, about string) {
	flags.Func(name, about, func(text string) (err error) {
		*day, err = pytime.ParseDate(text)
		return err
	})
}

// parse reads the arguments of a command that runs a rule or a script on a day, whose flag is named. done is true when there
// is nothing to do but end with a code.
func parse(flags *flag.FlagSet, arguments []string, day string) (code int, done bool) {
	switch err := flags.Parse(arguments); {
	case errors.Is(err, flag.ErrHelp):
		return 0, true
	case err != nil:
		return 2, true
	}
	given := map[string]bool{}
	flags.Visit(func(one *flag.Flag) { given[one.Name] = true })
	why := ""
	switch {
	case flags.NArg() > 0:
		why = "nothing is taken but flags: " + flags.Arg(0)
	case given["rule"] == given["script"]:
		why = "a rule or a script is asked, with --rule or --script"
	case !given[day]:
		why = "a day is asked, with --" + day
	default:
		return 0, false
	}
	fmt.Fprintf(flags.Output(), "%s: %s\n", flags.Name(), why)
	return 2, true
}

func replayDays(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	var asked replay.Asked
	var w where
	flags := flag.NewFlagSet("watactl ta-replay", flag.ContinueOnError)
	flags.SetOutput(wrong)
	chartFlags(flags, &asked, &w)
	dayFlag(flags, &asked.First, "from", "the first `day`, YYYY-MM-DD")
	dayFlag(flags, &asked.Last, "to", "the last `day` (the first by default)")
	if code, done := parse(flags, arguments, "from"); done {
		return code
	}
	return asked.Print(ctx, func() (*replay.Place, error) { return w.place(wrong) }, out, wrong)
}

func measureRuns(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	var asked replay.Bench
	var w where
	flags := flag.NewFlagSet("watactl ta-bench", flag.ContinueOnError)
	flags.SetOutput(wrong)
	chartFlags(flags, &asked.Of, &w)
	dayFlag(flags, &asked.Day, "day", "the `day`, YYYY-MM-DD: the engine day holding its noon")
	flags.StringVar(&w.files, "files", "", "a `folder` of recorded days (capital/bars/<label>/<day>.csv.gz), instead of the database")
	flags.IntVar(&asked.Heap, "memory-mb", replay.Heap, "the runner's heap, in `megabytes`")
	flags.IntVar(&asked.Repeat, "repeat", 3, "`how many` whole loads")
	flags.IntVar(&asked.Appends, "appends", 200, "`how many` of the day's last bars are added one at a time")
	flags.BoolVar(&asked.Full, "full", false, "every alert and every plot kept and answered, as before v0.104.0")
	flags.StringVar(&asked.Against, "against", "", "another script's `id`: its signals set against the first's")
	flags.BoolVar(&asked.Profile, "profile", false, "where a whole run's time goes")
	if code, done := parse(flags, arguments, "day"); done {
		return code
	}
	return asked.Print(ctx, func() (*replay.Place, error) { return w.place(wrong) }, out, wrong)
}
