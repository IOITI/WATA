package trader

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/turbo"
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

// interrupting is a watchlist that names no turbo, and something that happens as it is asked.
type interrupting struct {
	asked int
	does  func()
}

func (i *interrupting) best(context.Context, any, turbo.Direction, *slog.Logger) (*pyjson.Object, error) {
	i.asked++
	i.does()
	return nil, nil
}

func TestASignalInHandEndsTheRehearsalUnderWay(t *testing.T) {
	list := &interrupting{does: func() {}}
	play := pyjson.Obj("login", []any{[]any{0, nil, 2400000}}, "rules", pyjson.Obj("allowed_indices", pyjson.Obj("indice_ids", pyjson.Obj("us100", "1909050")),
		"day_trading", pyjson.Obj("percent_profit_wanted_per_days", 1.7, "max_day_loss_percent", -25.0,
			"dont_enter_trade_if_day_profit_is_more_than", 1.25, "close_position_time", "21:55")))
	trader, _ := over(t, newFloor(t, play, &pyjson.Object{}), list, t.TempDir())
	if trader.readyOnce(t.Context()); list.asked != 2 {
		t.Fatalf("a rehearsal asks the watchlist %d times, for two directions", list.asked)
	}
	list.does = func() { trader.inHand.Store(true) } // as the first is asked for
	if trader.readyOnce(t.Context()); list.asked != 3 {
		t.Errorf("it asked %d times, though a signal was there after the first", list.asked-2)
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
