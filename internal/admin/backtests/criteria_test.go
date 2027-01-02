package backtests_test

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/backtest"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Where an experiment's criteria read a run's figures is held on runs really made, by the code that makes them. A summary
// written for a test says where the test thinks a figure is: until v0.114.1, a criterion on the Sharpe ratio, or on the days
// held out from a choice, was measured on no run at all.
func TestTheFiguresOfCriteriaAreReadOnRunsReallyMade(t *testing.T) {
	made := makeRuns(t)
	choice := []string{"held_out_percent", "walk_forward_percent", "pbo", "deflated_sharpe"}

	// A run has every figure but those of a choice, a sweep has these alone.
	run := made.figures(made.run)
	sweep := made.figures(made.sweep)
	for _, name := range verdict.CriteriaFigures() {
		_, ofRun := run[name]
		_, ofSweep := sweep[name]
		if of := slices.Contains(choice, name); ofRun == of || ofSweep != of {
			t.Errorf("%s is known of the run: %v, of the sweep: %v", name, ofRun, ofSweep)
		}
	}
	if run["days"] != 22 || run["trades"] != 44 {
		t.Errorf("the run has %v days and %v trades, not 22 and 44", run["days"], run["trades"])
	}
	risk := made.whole(made.run).In("summary").In("figures").In("risk")
	if sharpe, is := pyjson.Number(risk.Get("sharpe")); !is || run["sharpe"] != sharpe {
		t.Errorf("a Sharpe ratio of %v, where the run says %v", run["sharpe"], risk.Get("sharpe"))
	}

	// The tight stop is the best of the first twenty days: it is held to what it made on the two others, where the wide one did
	// better.
	grid := made.whole(made.sweep).In("headline").In("grid")
	if best, is := verdict.ChosenCell(grid); !is || best != 1 {
		t.Fatalf("the sweep chooses %d, not its second combination", best)
	}
	heldOut := func(cell int) float64 {
		percent, is := pyjson.Number(grid.Objects("cells")[cell].In("held_out").Get("total_percent"))
		if !is {
			t.Fatalf("nothing held out in the combination %d", cell)
		}
		return percent
	}
	if sweep["held_out_percent"] != heldOut(1) || heldOut(1) >= heldOut(0) {
		t.Errorf("held out: %v, where the combinations made %v and %v", sweep["held_out_percent"], heldOut(0), heldOut(1))
	}

	// A run made from a combination, which is what a conclusion keeps, is held to the days that its sweep held out.
	for cell, id := range made.cells {
		one := made.figures(id)
		if one["held_out_percent"] != heldOut(cell) {
			t.Errorf("the run of the combination %d made %v on the days held out, the combination %v", cell, one["held_out_percent"], heldOut(cell))
		}
		for _, name := range []string{"walk_forward_percent", "pbo"} {
			if value, is := one[name]; !is || value != sweep[name] {
				t.Errorf("%s: %v (known: %v) for the run of the combination %d, %v for the sweep", name, value, is, cell, sweep[name])
			}
		}
		// Measured on the best combination alone: what another one's would be is not known.
		if value, is := one["deflated_sharpe"]; is != (cell == 1) || is && value != sweep["deflated_sharpe"] {
			t.Errorf("a deflated Sharpe ratio of %v (known: %v) for the run of the combination %d", value, is, cell)
		}
	}
}

// madeRuns are the runs of one experiment, really made: a run, a sweep of two stops, and a run from each of its combinations.
type madeRuns struct {
	*testing.T
	*backtests.Runs
	run, sweep string
	cells      []string
}

func makeRuns(t *testing.T) *madeRuns {
	t.Helper()
	// Twenty are enough for a Sharpe ratio, and for a sweep's best to be deflated once two are held out.
	var days []time.Time
	for day := time.Date(2026, 10, 13, 7, 0, 0, 0, time.UTC); len(days) < 22; day = day.AddDate(0, 0, 1) {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
			days = append(days, day)
		}
	}
	folder, recorded := t.TempDir(), t.TempDir()
	recordDays(t, filepath.Join(recorded, "saxo"), days)
	now := func() time.Time { return days[21].Add(13 * time.Hour) }

	var active atomic.Int64
	made := &madeRuns{T: t, Runs: backtests.New(backtests.Options{
		Folder: folder, Prices: t.TempDir(), Config: example, Code: "today", Scripts: pine.NewScripts(t.TempDir()),
		Log: slog.New(slog.DiscardHandler), Publish: func(string, *pyjson.Object) {}, Now: now,
		Start: func(_ string, arguments []string, _ string) (backtests.Child, error) {
			err := backtest.Run(t.Context(), backtest.Asked{
				Folder: arguments[slices.Index(arguments, "--run")+1], Version: "9.9.9", Code: "today", Out: io.Discard, Log: slog.New(slog.DiscardHandler),
				Prices: backtest.Prices{Data: "files:" + recorded, Folder: recorded, Config: func() (*config.Config, error) { return nil, nil }},
			})
			active.Add(1)
			child := &quick{ended: make(chan struct{}), active: &active}
			child.end(0, nil)
			return child, err
		},
	})}
	ended := make(chan backtests.State, 1)
	made.OnFinished(func(_ string, state backtests.State, _ *pyjson.Object) error { ended <- state; return nil })
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() { defer close(over); made.Work(ctx) }()
	t.Cleanup(func() { stop(); <-over })

	journal := experiments.Server(folder)
	opened, err := journal.New(experiments.Opening{Title: "Stops", Hypothesis: "A tighter stop holds", Family: "stops"})
	if err != nil {
		t.Fatal(err)
	}
	by := backtests.By{Maker: "claude", Experiment: opened.Text("experiment")}
	once := func(run *pyjson.Object, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		id := run.Text("id")
		if state := <-ended; state != backtests.Done {
			whole, _ := made.Get(id)
			t.Fatalf("the run ended as %s: %v", state, whole.Get("error"))
		}
		if _, err := journal.RecordRun(by.Experiment, id, run.Text("kind"), 1, false, ""); err != nil {
			t.Fatal(err)
		}
		return id
	}
	asked := func(more ...any) (*pyjson.Object, error) {
		body := pyjson.Obj("from", days[0].Format(time.DateOnly), "to", days[21].Format(time.DateOnly), "indice", "us100",
			"source", pyjson.Obj("kind", "journal"),
			"chart", pyjson.Obj("asset", pyjson.Obj("provider", "saxo", "key", "1"), "side", "bid", "bars", pyjson.Obj("type", "time", "timeframe", "1")),
			// Nothing of a day stops its two trades, whatever the first one made.
			"changes", pyjson.Obj("day_profit_target", 50, "no_entry_above_day_profit", 50, "cooldown_after_loss_minutes", 0,
				"trailing_enabled", false, "time_scaling_enabled", false, "confidence_enabled", false, "funds_percent", 95, "capital", 10_000, "stoploss_percent", -2))
		for i := 0; i < len(more); i += 2 {
			body.Set(more[i].(string), more[i+1])
		}
		return made.Create(body, backtests.Given{Signals: received(days), By: by})
	}
	made.run = once(asked("baseline", pyjson.Obj("repetitions", 5, "seed", 1)))
	made.sweep = once(asked("sweep", pyjson.Obj(
		"axes", []any{pyjson.Obj("kind", "setting", "name", "stoploss_percent", "values", []any{-20, -2})}, "held_out", 0.1,
		"walk_forward", pyjson.Obj("train_days", 8, "test_days", 4))))
	for cell := range 2 {
		made.cells = append(made.cells, once(made.RunCell(made.sweep, cell, nil, by)))
	}
	return made
}

// whole is a run as a conclusion reads its criteria on it.
func (m *madeRuns) whole(id string) *pyjson.Object {
	m.Helper()
	run, err := m.Get(id)
	if err != nil {
		m.Fatal(err)
	}
	added, err := m.Research(id)
	if err != nil {
		m.Fatal(err)
	}
	chosen, err := m.ChosenIn(id)
	if err != nil {
		m.Fatal(err)
	}
	if added != nil {
		run.Set("research", added)
	}
	if chosen != nil {
		run.Set("chosen_in", chosen)
	}
	return run
}

// figures are those known of a run.
func (m *madeRuns) figures(id string) map[string]float64 {
	m.Helper()
	run, known := m.whole(id), map[string]float64{}
	for _, name := range verdict.CriteriaFigures() {
		if value, is := verdict.FigureOf(name, run); is {
			known[name] = value
		}
	}
	return known
}

// recordDays writes an hour of each day as the price recorder's command does: the index, and one long turbo on it.
func recordDays(t *testing.T, folder string, days []time.Time) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(folder, "recorded.csv.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := gzip.NewWriter(file)
	fmt.Fprintln(out, "ts,instrument_id,uic,asset_type,role,indice,direction,barrier,bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,updates")
	for number, day := range days {
		for place := range 360 {
			at, index := day.Add(time.Duration(place)*10*time.Second).Format(pytime.Zulu), levelOf(number, float64(place)/360)
			bid := math.Round(index-24_500) / 100
			ask := bid + 0.01
			fmt.Fprintf(out, "%s,1,1909050,StockIndex,underlying,us100,,,%v,%v,%v,%v,,,,,2\n", at, index, index+1, index-1, index)
			fmt.Fprintf(out, "%s,11,40000011,WarrantOpenEndKnockOut,turbo,us100,long,24500,%v,%v,%v,%v,%v,%v,%v,%v,2\n", at, bid, bid, bid, bid, ask, ask, ask, ask)
		}
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// levelOf is where the index is, a share of the way through a day's hour. It goes up on most days, and sharply down on one in
// four, where the tight stop is worth having. The last two dip before they rise, which only the wide one sits through.
func levelOf(day int, share float64) float64 {
	switch {
	case day >= 20 && share < 0.15:
		return 25_000 - 200*share
	case day >= 20:
		return 24_970 + 110*(share-0.15)
	case day%4 == 0:
		return 25_000 - 90*share
	}
	return 25_000 + float64(20+day)*share
}

// received are two longs a day, each closed before the next, as the journal of the signals keeps them.
func received(days []time.Time) (signals []*pyjson.Object) {
	for _, day := range days {
		for i, action := range []string{"long", "close-position", "long", "close-position"} {
			at := day.Add(time.Duration([]int{2, 25, 30, 55}[i]) * time.Minute)
			signals = append(signals, pyjson.Obj("signal_uuid", fmt.Sprint(at.Unix()), "action", action, "indice", "us100", "confidence", 0.9,
				"signal_timestamp", at, "received_timestamp", at.Add(time.Second), "decided_at", at.Add(2*time.Second), "outcome", "executed", "reason", nil))
		}
	}
	return signals
}
