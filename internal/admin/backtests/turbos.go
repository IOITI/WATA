package backtests

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Turbos made up from an index are made of what the recorded ones were measured to be beside it. The last measure is kept
// apart from the runs, each run on such turbos keeping the one it was made with.
const (
	measureFolder   = "_turbo_model"
	calibrationFile = "calibration.json"
	// underlying is the index they are measured against: the one that goes far enough back.
	underlying     = "dukascopy/us100"
	mostMeasured   = 92 // days
	longestMeasure = 30 * time.Minute
)

// measure is a period of recorded turbos to measure.
type measure struct{ first, last pytime.Date }

func (r *Runs) measurePath(name string) string { return filepath.Join(r.Folder, measureFolder, name) }

func (r *Runs) measured() *pyjson.Object { return object(r.measurePath(calibrationFile)) }

// model is the last measure, for turbos to be made up from.
func (r *Runs) model() (*pyjson.Object, error) {
	model := r.measured()
	if modelSummary(model) == nil {
		return nil, refuse.NotPossiblef("The turbos have not been measured yet: measure them on the recorded days first")
	}
	return model, nil
}

// modelSummary is what a measure rests on, and how well it does; null when it measured nothing.
func modelSummary(model *pyjson.Object) any {
	if !pyjson.Truthy(model.Get("directions")) {
		return nil
	}
	days := model.List("days")
	var first, last any
	if len(days) > 0 {
		first, last = days[0], days[len(days)-1]
	}
	return pyjson.Obj(
		"made_at", model.Get("made_at"), "underlying", model.Get("underlying"), "indice", model.Get("indice"),
		"days", len(days), "first", first, "last", last,
		"few_days", pyjson.Truthy(model.Get("few_days")), "directions", model.Get("directions"),
		"quoting", model.Get("quoting"), "issuer", model.Get("issuer"),
	)
}

// TurboModel is the last measure of the turbos, and whether one is being made.
func (r *Runs) TurboModel() *pyjson.Object {
	return r.measureStands(r.measureNow())
}

func (r *Runs) measureStands(status *pyjson.Object, measuring bool) *pyjson.Object {
	state := cmp.Or(State(status.Text("state")), idle)
	if state == Running && !measuring {
		state = Interrupted
	}
	return pyjson.Obj(
		"state", string(state), "error", status.Get("error"), "asked", status.Get("asked"), "finished_at", status.Get("finished_at"),
		"measure", modelSummary(r.measured()), "underlying", underlying, "max_days", mostMeasured,
	)
}

func (r *Runs) measureNow() (status *pyjson.Object, measuring bool) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	return object(r.measurePath(statusFile)), r.line.measuring
}

// MeasureTurbos asks for the recorded turbos of some days to be measured beside the index, by a program of its own, one
// measure at a time. It gives where that stands as it is asked: the program may have ended a moment later.
func (r *Runs) MeasureTurbos(first, last pytime.Date) (*pyjson.Object, error) {
	status, err := r.askMeasure(first, last)
	if err != nil {
		return nil, err
	}
	return r.measureStands(status, true), nil
}

func (r *Runs) askMeasure(first, last pytime.Date) (*pyjson.Object, error) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	if r.line.measuring {
		return nil, refuse.NotPossiblef("The turbos are being measured already")
	}
	if err := checkOrder(first, last); err != nil {
		return nil, err
	}
	if last.Sub(first) >= mostMeasured {
		return nil, refuse.Invalidf("%d days at most", mostMeasured)
	}
	if first.After(r.today()) {
		return nil, refuse.Invalidf("Nothing was recorded in the future")
	}
	if err := os.MkdirAll(filepath.Join(r.Folder, measureFolder), 0o755); err != nil { //nolint:gosec // read by the services beside
		return nil, err
	}
	asked := pyjson.Obj("from", first.String(), "to", last.String())
	status := pyjson.Obj("state", string(Running), "asked", asked, "started_at", r.stamp())
	if err := write(r.measurePath(statusFile), status); err != nil {
		return nil, err
	}
	r.line.measuring = true
	r.asked <- measure{first, last} // it holds one, and there is one at a time
	return status, nil
}

// measureTurbos makes the measures asked for until ctx is done. One cut by the end keeps its status, and reads as
// interrupted from then on.
func (r *Runs) measureTurbos(ctx context.Context) {
	defer r.endMeasure()
	for {
		select {
		case <-ctx.Done():
			return
		case asked := <-r.asked:
			why := ""
			if err := fault.Try(func() error { why = r.measure(ctx, asked); return nil }); err != nil {
				r.Log.Error("The turbos could not be measured: " + fault.Told(err))
				why = err.Error()
			}
			if ctx.Err() != nil {
				return
			}
			r.settleMeasure(why)
		}
	}
}

// endMeasure lets the next measure be asked for.
func (r *Runs) endMeasure() {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	r.line.measuring, r.line.measure = false, nil
}

// measure runs the program that measures. It says why it failed, "" when it did not.
func (r *Runs) measure(ctx context.Context, asked measure) string {
	live, err := r.Live(nil)
	if err != nil {
		return err.Error()
	}
	indice := "us100"
	if len(live.Indices) > 0 {
		indice = live.Indices[0]
	}
	program, err := r.Start(measureProgram, []string{
		"calibrate", "--from", asked.first.String(), "--to", asked.last.String(), "--indice", indice, "--underlying", underlying,
		"--timezone", live.Timezone, "--data", r.Data, "--prices", r.Prices, "--out", r.measurePath(calibrationFile), "--low-priority",
	}, r.measurePath(outputFile))
	if err != nil {
		return "The measure could not be started: " + err.Error()
	}
	r.line.mu.Lock()
	r.line.measure = program
	r.line.mu.Unlock()
	limit := time.NewTimer(longestMeasure)
	defer limit.Stop()
	select {
	case <-program.Ended():
	case <-ctx.Done():
		program.Terminate()
		return ""
	case <-limit.C:
		program.Kill()
		<-program.Ended()
		return fmt.Sprintf("Stopped after %d minutes", int(longestMeasure.Minutes()))
	}
	if exit := program.Exit(); exit != 0 {
		return cmp.Or(strings.Join(tail(r.measurePath(outputFile), 5), "\n"), fmt.Sprintf("The command ended with code %d", int(exit)))
	}
	return ""
}

// settleMeasure writes how the measure ended.
func (r *Runs) settleMeasure(why string) {
	state := Done
	if why != "" {
		state = Failed
	}
	r.keepMeasured(state, why)
	r.announce("turbos_measured", pyjson.Obj("state", string(state)))
}

func (r *Runs) keepMeasured(state State, why string) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	status := object(r.measurePath(statusFile)).Clone().
		Set("state", string(state)).Set("error", pyjson.TextOrNull(why)).Set("finished_at", r.stamp())
	if err := write(r.measurePath(statusFile), status); err != nil {
		r.Log.Error(fmt.Sprintf("How the measure of the turbos ended could not be kept: %v", err))
	}
	r.line.measuring, r.line.measure = false, nil
}
