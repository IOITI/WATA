package backtest

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/edge"
	"github.com/IOITI/wata/internal/backtest/modelled"
	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/regimes"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Asked is what a run is started with. Its folder holds request.json (what was asked), settings.json (the rules it runs
// under), the sources of its script under sources/ and, for a replay of signals, journal.json or ta_signals.json. What it
// finds is written beside them, each file whole or not at all, summary.json last: its presence says the run is done.
type Asked struct {
	Folder string
	// Data is where the turbos are: "database", the configuration's, "files:<folder>", or "model:<calibration.json>" for
	// turbos made up from an index.
	Data string
	// Files is the folder of recorded days a model's index is read from, rather than from the database.
	Files string
	// Prices is the folder of WATA's price history: the configuration's when empty.
	Prices      string
	Node        string   // by its name or its path
	Runner      string   // the path of the program Node runs the scripts with
	Command     []string // in the place of both, when there is one
	SignalCache string   // where the runner's answers are kept, to be read back by later runs
	// Code is the digest of the code that decides a run's result, which the admin gives: a run made with another is told
	// from one of today.
	Code    string
	Version string
	// Config reads WATA's configuration, nil where there is none.
	Config func() (*config.Config, error)
	Out    io.Writer
	Log    *slog.Logger
}

// NotARun is why a folder does not hold a run.
type NotARun struct{ Why string }

func (e *NotARun) Error() string { return e.Why }

// format is that of the files a run writes.
const format = 1

// turbos gives the days of an index's turbos: those the recorder kept, in the database or in files, or made-up ones.
type turbos interface {
	Day(ctx context.Context, indice string, date pytime.Date, start, end int64) (*recorded.Day, error)
}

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

	turbos turbos
	model  *modelled.Calibration // of made-up turbos, nil on the recorded ones
	assets *history.Assets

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
	closing, err := r.open(ctx)
	if err != nil {
		return err
	}
	defer closing()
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
	for name, into := range map[string]**pyjson.Object{"request.json": &r.request, "settings.json": &resolved} {
		object, err := jsonfile.Object(r.folder.path(name))
		if err != nil {
			return nil, &NotARun{"The run's folder cannot be read: " + pytext.OSError(err)}
		}
		*into = object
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

// open finds the turbos and the assets' bars, and says what closes them.
func (r *run) open(ctx context.Context) (closing func(), err error) {
	configured, err := r.asked.Config()
	if err != nil {
		return nil, err
	}
	prices := r.asked.Prices
	if prices == "" {
		prices = history.Folder
		if configured != nil {
			prices = configured.Text("admin.persistant.price_history_path", prices)
		}
	}
	dukascopy := history.NewDukascopy(prices)
	fromFiles := func(root string) {
		r.assets = history.NewAssets(dukascopy, nil, history.NewFiles(root))
	}
	data := r.asked.Data
	if path, is := strings.CutPrefix(data, "model:"); is {
		if r.model, err = modelled.Read(path); err != nil {
			return nil, &NotARun{err.Error()}
		}
		if data = "database"; r.asked.Files != "" {
			fromFiles(r.asked.Files)
			r.turbos = modelled.NewData(r.model, r.rows, r.zone)
			return func() {}, nil
		}
	}
	if root, is := strings.CutPrefix(data, "files:"); is {
		fromFiles(root)
		r.turbos = recorded.NewFiles(root)
		return func() {}, nil
	}
	if data != "database" {
		return nil, &NotARun{"--data is database, files:<folder> or model:<calibration.json>"}
	}
	if configured == nil || !pyjson.Truthy(configured.Value("postgresql.dsn")) {
		return nil, &NotARun{"No database to read the recorded turbos from (WATA_CONFIG_PATH)"}
	}
	// One connection, which cannot write: a backtest reads what the recorder kept and nothing else.
	db, err := postgres.ForLooking(configured, 1, r.asked.Log)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, err
	}
	r.assets = history.NewAssets(dukascopy, db, nil)
	if r.model != nil {
		r.turbos = modelled.NewData(r.model, r.rows, r.zone)
	} else {
		r.turbos = recorded.NewDatabase(db)
	}
	return db.Close, nil
}

// rows are the ten-second bars of an asset.
func (r *run) rows(ctx context.Context, provider, key string, start, end int64) (bars.Rows, error) {
	found, err := r.assets.Bars(ctx, provider, key, start, end)
	return found.Rows, err
}
