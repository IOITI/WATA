// Package backtests is the backtests asked for from the admin: each a folder of files, made by a program of its own at the
// lowest priority, beside the trading services. The service writes what a run is made with, keeps the line they wait in,
// and says what each found.
//
// Nothing of it touches the trading: a run reads the recorded prices through a connection that cannot write, and writes in
// its own folder alone.
package backtests

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/configurations"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

var (
	// ErrUnknown refuses a run that is not there.
	ErrUnknown = refuse.NotFoundf("No such backtest")
	// ErrLineFull is why a run is refused while too many wait already: what asks by itself asks again later.
	ErrLineFull = errors.New("the line is full")
)

// Why says why a run made again was refused, for what is kept of it: a run that is gone is named by its id alone.
func Why(err error, run string) string {
	if errors.Is(err, ErrUnknown) {
		return run
	}
	return err.Error()
}

// The limits of what is asked for.
const (
	LongestPeriod = 365 // days, on the recorded turbos: a configuration's nightly run grows to it
	MostQueued    = 10
	MostListed    = 200
	// MostRaised is the signals a rule raised that one run replays at most.
	MostRaised = 20_000
	// LongestName is that of a run, and of a configuration, in characters.
	LongestName = 120

	longestModelled = 731 // days, on turbos made up: they cost a few tenths of a second a day
	mostTags        = 6
	longestTag      = 24
	longestWindow   = 365
)

// What the runs are kept in, beside each other.
const (
	runsFolder  = "runs"
	cacheFolder = "_signal_cache"
)

// Options are what the service is made with.
type Options struct {
	// LooksOnly keeps a console that only shows from writing what a read would otherwise keep.
	LooksOnly bool
	Folder    string // the backtests': the runs, the days on paper, what was measured of the turbos
	Prices    string // the price history's: Dukascopy's days
	Config    string // WATA's configuration, read again at each request
	Data      string // where a run reads the recorded turbos: "database", the configuration's, or "files:<folder>"
	Node      string // the program that runs the Pine scripts
	// Code is the digest of the code a run made now is made with (Digest): one made with another is stale.
	Code    string
	Scripts *pine.Scripts

	Workers int // the runs made at once: one, beside the trading services; a research machine makes several
	Queued  int // the runs that may wait and run at once
	Longest int // the days of a period at most
	// AnswersKept is how many bytes of the runner's answers are kept for the runs asked again. Nil keeps them all.
	AnswersKept *int64

	Log *slog.Logger
	// Publish tells the pages what happened. It may be nil.
	Publish func(kind string, data *pyjson.Object)
	// Start starts one of WATA's programs, Now is the time, Random what the runs are named with, and Kernel tells of the
	// memory: the machine's own unless given.
	Start  Start
	Now    func() time.Time
	Random io.Reader
	Kernel process.Kernel
}

// Kinds gives the session types of the days of a period, as the Market days page has them; nil when it has none.
type Kinds func(ctx context.Context, first, last pytime.Date) (*pyjson.Object, error)

// Finished is told of a run that ended: its id, how, and what was asked of it. An error is said in the log.
type Finished func(id string, state State, request *pyjson.Object) error

// Runs is the service. Safe for concurrent use.
type Runs struct {
	Options
	// Configurations are what the operator gave each configuration, and what its nightly runs said.
	Configurations *configurations.Store

	journal *experiments.Journal
	line    line
	known   known
	// changing is held by whoever reads a file, changes it and writes it again: the request of a run, the runs made again,
	// the days on paper. It is taken before the line's own lock, never after.
	changing  sync.Mutex
	recovered sync.Once
	research  research
	asked     chan measure // the measure of the turbos to make, one at a time

	hooks       []Finished
	kinds       Kinds
	kindsDigest func() string
}

// New makes the service. Nothing runs until Work does.
func New(options Options) *Runs {
	options.Data = cmp.Or(options.Data, "database")
	options.Node = cmp.Or(options.Node, "node")
	options.Workers = max(1, options.Workers)
	options.Queued = cmp.Or(options.Queued, MostQueued)
	options.Longest = cmp.Or(options.Longest, LongestPeriod)
	if options.Start == nil {
		options.Start = startProgram
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Random == nil {
		options.Random = rand.Reader
	}
	return &Runs{
		Options: options, Configurations: configurations.NewStore(options.Folder),
		journal: experiments.Server(options.Folder),
		line:    newLine(), known: newKnown(), research: newResearch(), asked: make(chan measure, 1),
	}
}

// OnFinished adds what is told of each run once it ended, after a run made again is settled. It is called before Work.
func (r *Runs) OnFinished(hook Finished) { r.hooks = append(r.hooks, hook) }

// TypeDays says where a run's days get their shape, their size and their gap: they are written in its folder as it
// starts. digest says what types the sessions today, for a run to be told from one typed otherwise. It is called before
// Work.
func (r *Runs) TypeDays(kinds Kinds, digest func() string) { r.kinds, r.kindsDigest = kinds, digest }

// Work makes the runs asked for, and what is measured or worked out beside them, until ctx is done. The programs under
// way are then asked to stop, and what they made is left as it is: the next start says that they were interrupted.
func (r *Runs) Work(ctx context.Context) {
	var working sync.WaitGroup
	defer working.Wait()
	const failed = "The line of backtests failed"
	working.Go(func() { fault.Keep(ctx, r.Log, failed, r.measureTurbos) })
	working.Go(func() { fault.Keep(ctx, r.Log, failed, r.workOutResearch) })
	fault.Guard(r.Log, "What was left of the last backtests could not be read", r.Recover)
	fault.Keep(ctx, r.Log, failed, r.makeRuns)
}

func (r *Runs) announce(kind string, data *pyjson.Object) {
	if r.Publish != nil {
		r.Publish(kind, data)
	}
}

func (r *Runs) stamp() string { return r.Now().UTC().Format(pytime.Zulu) }

func (r *Runs) today() pytime.Date { return pytime.DateOf(r.Now().UTC()) }

func (r *Runs) runsRoot() string { return filepath.Join(r.Folder, runsFolder) }

// Live are the settings WATA trades with now, as its configuration says them. The account starts with capital, or with
// the backtests' own when it is nil.
func (r *Runs) Live(capital *float64) (settings.Settings, error) {
	content, err := os.ReadFile(r.Config)
	if err != nil {
		return settings.Settings{}, unreadable(pytext.OSError(err), err)
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return settings.Settings{}, unreadable(err.Error(), err)
	}
	configuration, is := value.(*pyjson.Object)
	if !is {
		return settings.Settings{}, unreadable("it holds no object", nil)
	}
	return settings.Live(configuration, capital), nil
}

func unreadable(why string, cause error) error {
	return &refuse.Error{Kind: refuse.NotPossible, Said: "The live configuration cannot be read: " + why, Cause: cause}
}

// LongestModelled is how many days a run on turbos made up may have.
func (r *Runs) LongestModelled() int { return max(r.Longest, longestModelled) }

// Offered is what the form offers: every setting with its live value, the limits of a run, and the account that a run
// starts with beside the live one. balance is what the account held at the last daily report, nil when it is not known.
func (r *Runs) Offered(balance *float64) (*pyjson.Object, error) {
	live, err := r.Live(nil)
	if err != nil {
		return nil, err
	}
	groups := []string{
		settings.Entries, settings.Day, settings.Exits, settings.Turbo, settings.Sizing, settings.Execution, settings.Engine,
	}
	return pyjson.Obj(
		"fields", live.Options(),
		"groups", groups,
		"timezone", live.Timezone,
		"indices", live.Indices,
		"capital", pyjson.Obj("value", live.Capital, "balance", pyjson.OrNull(balance)),
		"signal_delay", pyjson.Obj(pineSource, signalDelay(pineSource), journalSource, signalDelay(journalSource)),
		// What a run shows and does not change: they are the configuration's own.
		"fixed", pyjson.Obj(
			"time_periods", live.Value("time_periods"),
			"confidence_bands", live.Value("confidence_bands"),
			"default_confidence", live.DefaultConfidence,
			"closed_dates", len(live.ClosedDates),
		),
		"baseline", pyjson.Obj("repetitions", backtest.Repetitions, "most", backtest.MostRepetitions, "seed", backtest.Seed),
		"sweep", pyjson.Obj(
			"axes", sweep.MaxAxes, "cells", sweep.MaxCells, "values", sweep.MaxValues, "input_sets", sweep.MaxInputSets,
			"held_out", sweep.HeldOut, "least", sweep.LeastHeldOut, "most", sweep.MostHeldOut,
		),
		"limits", pyjson.Obj(
			"period_days", r.Longest, "queued", r.Queued, "name_length", LongestName,
			"tags", mostTags, "tag_length", longestTag, "modelled_period_days", r.LongestModelled(),
		),
		"turbo_model", modelSummary(r.measured()),
	), nil
}
