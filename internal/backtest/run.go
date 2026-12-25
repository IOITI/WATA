package backtest

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/backtest/edge"
	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/regimes"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Asked is what a run is started with. Its folder holds request.json (what was asked), settings.json (the rules it runs
// under), the sources of its script under sources/ and, for a replay of signals, journal.json or ta_signals.json. What it
// finds is written beside them, each file whole or not at all, summary.json last: its presence says the run is done.
type Asked struct {
	Folder      string
	Prices      Prices
	Node        string   // by its name or its path
	Runner      string   // the path of the program Node runs the scripts with
	Command     []string // in the place of both, when there is one
	SignalCache string   // where the runner's answers are kept, to be read back by later runs
	// Code is the digest of the code that decides a run's result, which the admin gives: a run made with another is told
	// from one of today.
	Code    string
	Version string
	Out     io.Writer
	Log     *slog.Logger
}

// NotARun is why a folder does not hold a run.
type NotARun struct{ Why string }

func (e *NotARun) Error() string { return e.Why }

// format is that of the files a run writes.
const format = 1

type run struct {
	asked    Asked
	folder   folder
	progress progress

	request    *pyjson.Object
	source     *pyjson.Object
	settings   settings.Settings
	zone       *time.Location
	days       []pytime.Date
	start, end int64
	indice     string
	axes       []sweep.Axis

	*prices

	engine    *pyjson.Object // what ran the script, nil without one
	bars      map[string]int // the script ran on, by day
	execution *pyjson.Object // WATA's own orders, which a run on measured fills draws each of its from
	samples   simulated.Samples
	seed      int64
	warnings  []string

	cells     []*cell
	noSignals []*simulated.Signal // the alerts of a run's script that were none
	chance    *chance
	edge      *edge.Meter
	shapes    map[string]*regimes.Day
	kinds     *pyjson.Object // the days' types that the admin handed over, nil without
	newsUntil *pytime.Date   // what the calendar of the releases is known until, nil when it is not
}

// cell is an account traded over the days: a run has one, a sweep one for each of its combinations.
type cell struct {
	values  []any
	account *simulated.Account
	events  map[pytime.Date][]simulated.Event
	closing map[pytime.Date][]simulated.Event
}

// Run makes the run of a folder, in three phases, one after the other, so that the Pine runner and the recorded turbos are
// never in memory together: the signals; the days, one at a time, each read, traded by the run and by its random
// repetitions, or by every combination of a sweep, then let go; the report. Its error is a NotARun when the folder holds
// none.
func Run(ctx context.Context, asked Asked) error {
	r, err := read(asked)
	if err != nil {
		return err
	}
	if r.prices, err = asked.Prices.open(ctx, r.zone, asked.Log); err != nil {
		return err
	}
	defer r.close()
	if err := r.progress.now("signals", 0, 1); err != nil {
		return err
	}
	if err := r.prepare(ctx); err != nil {
		return err
	}
	if err := r.trade(ctx); err != nil {
		return err
	}
	if err := r.progress.now("report", 0, 1); err != nil {
		return err
	}
	if err := r.report(); err != nil {
		return err
	}
	return r.progress.now("done", 1, 1)
}

func read(asked Asked) (*run, error) {
	r := &run{asked: asked, folder: folder(asked.Folder), progress: progress{folder: folder(asked.Folder)}, shapes: map[string]*regimes.Day{}}
	var resolved *pyjson.Object
	for _, file := range []struct {
		name string
		into **pyjson.Object
	}{{"request.json", &r.request}, {"settings.json", &resolved}} {
		object, err := jsonfile.Object(r.folder.path(file.name))
		if err != nil {
			return nil, &NotARun{"The run's folder cannot be read: " + pytext.OSError(err)}
		}
		*file.into = object
	}
	given, _ := resolved.Get("settings").(*pyjson.Object)
	var err error
	if r.settings, err = settings.Read(given); err != nil {
		return nil, err
	}
	if r.zone, err = pytime.Zone(r.settings.Timezone); err != nil {
		return nil, err
	}
	var period [2]pytime.Date
	for i, name := range []string{"from", "to"} {
		text, _ := r.request.Get(name).(string)
		if period[i], err = pytime.ParseDate(text); err != nil {
			return nil, err
		}
	}
	for day := period[0]; !period[1].Before(day); day = day.Add(1) {
		r.days = append(r.days, day)
	}
	r.start, _ = recorded.Bounds(period[0], r.zone)
	_, r.end = recorded.Bounds(period[1], r.zone)
	r.source, _ = r.request.Get("source").(*pyjson.Object)
	r.indice, _ = r.request.Get("indice").(string)
	if asked, is := r.sweep().Get("axes").([]any); is {
		r.axes = sweep.Read(asked)
	}
	return r, nil
}

func (r *run) sweep() *pyjson.Object {
	asked, _ := r.request.Get("sweep").(*pyjson.Object)
	return asked
}

func (r *run) scripts() bool { return r.source.Get("kind") == "pine" }

func (r *run) chart() *pyjson.Object {
	chart, _ := r.request.Get("chart").(*pyjson.Object)
	return chart
}
