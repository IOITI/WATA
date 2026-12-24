package backtests_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/backtests/runstest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// The lives of the service, as Python lived them: conformance/reference/console_runs.py, console_lives.py and
// console_requests.py.
func TestTheServiceLivesAsPythons(t *testing.T) {
	of := runstest.WorldOf(t)
	for _, subject := range []string{
		"asked",    // a run asked for, once
		"requests", // what is read of the database before one is
		"stories",  // told on purpose
		"lives",    // made up as they go
	} {
		t.Run(subject, func(t *testing.T) { runstest.Live(t, of, subject) })
	}
}

// No life of the others waits as long as a program may take: a run three hours, a measure of the turbos half an hour.
func TestAProgramThatNeverEndsIsGivenUp(t *testing.T) {
	l, err := runstest.Begin(t, runstest.WorldOf(t), &runstest.Life{Config: "example", Data: "database", Workers: 1, Queued: 10, Longest: 365})
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		l.Work()
		defer l.Stop()
		at := time.Date(2026, 10, 13, 9, 0, 0, 0, time.UTC)
		run, err := l.Create(pyjson.Obj("name", "Endless", "indice", "us100", "source", pyjson.Obj("kind", "journal"),
			"chart", pyjson.Obj("asset", pyjson.Obj("provider", "capital", "key", "US100"), "side", "bid", "bars", pyjson.Obj("type", "time", "timeframe", "5")), "from", "2026-10-13", "to", "2026-10-13"),
			backtests.Given{Signals: []*pyjson.Object{pyjson.Obj("signal_uuid", "s1", "action", "long", "indice", "us100", "received_timestamp", at, "decided_at", at)}})
		if err != nil {
			t.Fatal(err)
		}
		day := pytime.DateOf(at)
		if _, err := l.MeasureTurbos(day, day); err != nil {
			t.Fatal(err)
		}
		id := run.Text("id")
		for _, step := range []struct {
			after        time.Duration
			run, measure string
			why          any
		}{
			{30*time.Minute - time.Second, "running", "running", nil},
			{2 * time.Second, "running", "failed", nil},
			{150*time.Minute - 2*time.Second, "running", "failed", nil},
			{2 * time.Second, "failed", "failed", "Stopped after 180 minutes"},
		} {
			time.Sleep(step.after)
			synctest.Wait()
			state, err := l.StateOf(id)
			if err != nil {
				t.Fatal(err)
			}
			measure := l.TurboModel()
			if state.Text("state") != step.run || state.Get("error") != step.why || measure.Text("state") != step.measure {
				t.Errorf("after %s more, the run is %s and the measure %s", step.after, runstest.Text(state), runstest.Text(measure))
			}
		}
		if why := l.TurboModel().Text("error"); why != "Stopped after 30 minutes" {
			t.Errorf("the measure says: %s", why)
		}
		if left := l.Busy(); left != 0 {
			t.Errorf("%d programs still run", left)
		}
	})
}
