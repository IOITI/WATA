package trader

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rules"
)

// The balance read between two signals sizes an order only when nothing can have moved cash since.
func TestABalanceReadWhileCashMovedSizesNoOrder(t *testing.T) {
	kept := &balance{}
	mark := kept.mark()
	if kept.prove(mark, true); !kept.stands(true) || kept.stands(false) {
		t.Error("a balance read with nothing held does not stand, or stands while something is")
	}
	if kept.moved(); kept.stands(true) {
		t.Error("it stands though an order went since")
	}
	mark = kept.mark()
	kept.moved() // an order goes while Saxo is asked
	if kept.prove(mark, true); kept.stands(true) {
		t.Error("it stands though an order went while it was read")
	}
	if kept.prove(kept.mark(), false); kept.stands(true) {
		t.Error("it stands though something was held while it was read")
	}
}

// A signal in hand is not made to wait for a rehearsal.
func TestARehearsalEndsAsSoonAsASignalIsThere(t *testing.T) {
	came, ran := false, []string{}
	does := func(name string, then func()) step {
		return step{name, func(context.Context) error {
			ran = append(ran, name)
			then()
			return nil
		}}
	}
	took := rehearse(t.Context(), []step{does("one", func() {}), does("two", func() { came = true }), does("three", func() { came = false }), does("four", func() {})},
		func() bool { return came })
	if strings.Join(ran, " ") != "one two" || took.steps != 2 {
		t.Errorf("it went through %v, and says %s", ran, took)
	}
}

func TestASaleThatCannotBeHandedOverIsSaid(t *testing.T) {
	var said strings.Builder
	log := slog.New(slog.NewTextHandler(&said, nil))
	silent := toMonitor(func(context.Context, []byte) error { return context.DeadlineExceeded }, log)
	if silent(t.Context(), "5001", "Explicit Close (All)") || !strings.Contains(said.String(), "Could not hand the sale of position 5001 to the position monitor: TimeoutError()") {
		t.Errorf("it is said to be handed over, or this is said of it: %s", said.String())
	}
}

func TestSilenceIsNoFaultOutsideTheHours(t *testing.T) {
	hours := &rules.Hours{Zone: time.UTC, Start: 8, End: 22, Closed: []string{"25/12/2026"}}
	for moment, open := range map[string]bool{
		"2026-12-23T08:00": true, "2026-12-23T21:59": true, "2026-12-23T07:59": false, "2026-12-23T22:00": false,
		"2026-12-25T12:00": false, "2026-12-26T12:00": false, "2026-12-27T12:00": false,
	} {
		at, err := time.Parse("2006-01-02T15:04", moment)
		if err != nil {
			t.Fatal(err)
		}
		if inHours(hours, at) != open {
			t.Errorf("at %s the market is said to be open: %t", moment, !open)
		}
	}
}

// Python keeps the ids of the reports asked for, and forgets them all at the fourth.
func TestAReportIsMadeOnceForASignal(t *testing.T) {
	made := 0
	trading := &trader{log: slog.New(slog.DiscardHandler), reported: map[string]bool{}, report: func(context.Context) error {
		made++
		return nil
	}}
	for _, asked := range []struct {
		id   string
		made int
	}{{"a", 1}, {"a", 1}, {"", 2}, {"", 3}, {"b", 4}, {"c", 5}, {"a", 5}, {"d", 6}, {"a", 7}, {"a", 7}} {
		if err := trading.act(t.Context(), "daily_stats", pyjson.Obj("signal_uuid", asked.id)); err != nil || made != asked.made {
			t.Errorf("asked by %q, %d are made (%v), and not %d", asked.id, made, err, asked.made)
		}
	}
}

func TestTheStopIsOfTheKindSaid(t *testing.T) {
	for set, kind := range map[string]string{`{"enabled": true, "percent": -30}`: "StopIfTraded", `{"enabled": true, "percent": -30, "order_type": "Stop"}`: "Stop"} {
		c := settingsUnder(t, "position_management", `{"protective_stop": `+set+`}`)
		if left := stopFrom(c); left.kind != kind || !left.on || left.percent.Float() != -30 {
			t.Errorf("%s gives %+v", set, left)
		}
	}
}
