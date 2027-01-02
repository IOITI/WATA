package livecheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func text(value any) string {
	return reference.Uncounted(string(pyjson.MustMarshal(value, pyjson.Style{})))
}

func digest(value any) string {
	sum := sha256.Sum256([]byte(text(value)))
	return hex.EncodeToString(sum[:])
}

func value(t *testing.T, document string) any {
	t.Helper()
	found, err := pyjson.UnmarshalString(document)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func object(t *testing.T, document string) *pyjson.Object {
	o, _ := value(t, document).(*pyjson.Object)
	return o
}

func objects(value any) (found []*pyjson.Object) {
	list, _ := value.([]any)
	for _, one := range list {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

func floatOf(value any) *float64 {
	x, is := pyjson.Number(value)
	if !is {
		return nil
	}
	return &x
}

func measures(value any) (found []*ledger.Trade) {
	for _, row := range objects(value) {
		trade := &ledger.Trade{
			ID: row.Get("position_id").(string), SignalToReceived: floatOf(row.Get("signal_to_received")),
			ReceivedToOrder: floatOf(row.Get("received_to_order")), PriceDecided: floatOf(row.Get("price_decided")),
			AskDecided: floatOf(row.Get("ask_decided")), EntrySlippage: floatOf(row.Get("entry_slippage_percent")),
			ExitSlippage: floatOf(row.Get("exit_slippage_percent")), Delay: floatOf(row.Get("delay_percent")),
		}
		if on, is := row.Get("decided_on").(string); is {
			trade.DecidedOn = &on
		}
		found = append(found, trade)
	}
	return found
}

func TestDaysAreComparedAsPythonComparesThem(t *testing.T) {
	reference.Each(t, "days", func(c struct {
		In      string   `json:"in"`
		Days    []string `json:"days"`
		Summary string   `json:"summary"`
	}) error {
		var days []*Day
		for number, asked := range objects(value(t, c.In)) {
			tracks := map[string]*Track{}
			run := asked.Get("run").(*pyjson.Object)
			var live *Track
			for _, name := range asked.Get("present").([]any) {
				if name == Live {
					live = LiveTrack(objects(asked.Get("rows")), objects(asked.Get("positions")), measures(asked.Get("ledger")))
					tracks[Live] = live
					continue
				}
				of := run.Get(name.(string)).(*pyjson.Object)
				tracks[name.(string)] = RunTrack(objects(of.Get("signals")), objects(of.Get("trades")))
			}
			day, err := pytime.ParseDate(asked.Get("day").(string))
			if err != nil {
				return err
			}
			engine := Engine{KeptSince: floatOf(asked.Get("kept"))}
			for _, start := range asked.Get("starts").([]any) {
				engine.Starts = append(engine.Starts, *floatOf(start))
			}
			tolerance, _ := pyjson.Whole(asked.Get("tolerance"))
			compared := Compare(day, tracks, int(tolerance), engine)
			days = append(days, compared)

			var trades []*Trade
			if live != nil {
				factor, _ := pyjson.Whole(asked.Get("factor"))
				var once []*Trade
				for _, key := range slices.Sorted(maps.Keys(live.Trades)) {
					once = append(once, live.Trades[key])
				}
				for range factor {
					trades = append(trades, once...)
				}
			}
			var missing []string
			for _, one := range asked.Get("missing").([]any) {
				missing = append(missing, one.(string))
			}
			calibration := Calibrate(trades, missing, floatOf(asked.Get("balance")), asked.Get("template").(*pyjson.Object))
			got := pyjson.Obj("day", digest(compared.Object()), "gap", compared.Gap(), "bridge", digest(compared.Bridge.Object(false)),
				"calibration", reference.Spaced(text(calibration.Object())), "changes", text(calibration.Changes()))
			if text(got) != text(value(t, c.Days[number])) {
				return fmt.Errorf("%s\nday %d: got %s\nwanted %s\nwhole %s", c.In, number, text(got), c.Days[number], text(compared.Object()))
			}
		}
		if got := text(Summary(days)); got != c.Summary {
			return fmt.Errorf("%s\nthe summary: got %s\nwanted %s", c.In, got, c.Summary)
		}
		return nil
	})
}

func TestStrategiesAreSetBesideAsPythonDoes(t *testing.T) {
	reference.Each(t, "strategy", func(c struct{ In, Want string }) error {
		in := object(t, c.In)
		of := func(name string) *pyjson.Object { return in.Get(name).(*pyjson.Object) }
		got := text(SameStrategy(of("rule"), of("request"), of("settings"), in.Get("history")).Object())
		if got != c.Want {
			return fmt.Errorf("%s: got %s\nwanted %s", c.In, got, c.Want)
		}
		return nil
	})
}

func TestMomentsAreReadAsPythonReadsThem(t *testing.T) {
	reference.Each(t, "moments", func(c struct {
		In     string
		Moment *reference.Float
		ISO    *string `json:"iso"`
		Number string
	}) error {
		// NaN and the infinities are words Go's reader of a question has too.
		read := value(t, c.In).([]any)[0]
		at, is := Moment(read)
		if is != (c.Moment != nil) || is && !c.Moment.Is(at) {
			return fmt.Errorf("%s: the moment is %v, %v", c.In, at, is)
		}
		got, _ := json.Marshal(iso(read))
		want, _ := json.Marshal(c.ISO)
		if string(got) != string(want) || text(pyjson.OrNull(number(read))) != c.Number {
			return fmt.Errorf("%s: iso %s wanted %s, number %s wanted %s", c.In, got, want, text(pyjson.OrNull(number(read))), c.Number)
		}
		return nil
	})
}

func TestTwoSignalsOfOneBarComeInTheOrderOfTheirTitles(t *testing.T) {
	signal := func(title string) *pyjson.Object {
		return pyjson.Obj("id", title, "action", "long", "bar_time", "2026-10-26T08:00:00Z", "alert", pyjson.Obj("title", title))
	}
	track := RunTrack([]*pyjson.Object{signal("b"), signal("a")}, nil)
	day := Compare(pytime.NewDate(2026, 10, 26), map[string]*Track{Paper: track}, 60, Engine{})
	if len(day.Signals) != 2 || !strings.HasSuffix(day.Signals[0].Key, "|a") {
		t.Errorf("the signals are %+v", day.Signals)
	}
}

func TestOneTurbosDifferenceIsSplitAsPythonSplitsIt(t *testing.T) {
	reference.Each(t, "split", func(c struct{ In, Want string }) error {
		in := object(t, c.In)
		of := func(name string) *Trade {
			o := in.Get(name).(*pyjson.Object)
			trade := &Trade{Result: floatOf(o.Get("result")), EntryPrice: floatOf(o.Get("entry_price")),
				ExitPrice: floatOf(o.Get("exit_price"))}
			if o.Has("decided_price") {
				trade.Real = &Measured{DecidedPrice: floatOf(o.Get("decided_price"))}
			}
			return trade
		}
		found := buckets{}
		found.sameTurbo(of("paper"), of("live"), "k")
		got := []any{}
		for _, id := range []string{"unpriced", "entry_price", "exit_moment", "exit_fill", "exit"} {
			if b := found[id]; b != nil {
				// Python gives the parts in this order; a bucket adds them to 0.0, which -0.0 does not outlive.
				got = append(got, []any{id, b.Points})
			}
		}
		want := []any{}
		for _, part := range value(t, c.Want).([]any) {
			pair := part.([]any)
			want = append(want, []any{pair[0], 0 + *floatOf(pair[1])})
		}
		if text(got) != text(want) {
			return fmt.Errorf("%s: got %s, wanted %s", c.In, text(got), text(want))
		}
		return nil
	})
}

func TestACalibrationIsPythons(t *testing.T) {
	reference.Each(t, "calibration", func(c struct{ In, Want, Changes string }) error {
		in := object(t, c.In)
		var trades []*Trade
		for _, o := range objects(in.Get("trades")) {
			trades = append(trades, &Trade{Real: &Measured{OrderSeconds: floatOf(o.Get("order_seconds")),
				EntrySlippage: floatOf(o.Get("entry_slippage_percent")),
				ExitSlippage:  floatOf(o.Get("exit_slippage_percent"))}})
		}
		var missing []string
		for _, one := range in.Get("missing").([]any) {
			missing = append(missing, one.(string))
		}
		got := Calibrate(trades, missing, floatOf(in.Get("balance")), in.Get("template").(*pyjson.Object))
		if said := reference.Spaced(text(got.Object())); said != c.Want || text(got.Changes()) != c.Changes {
			return fmt.Errorf("%s: got %s %s\nwanted %s %s", c.In, said, text(got.Changes()), c.Want, c.Changes)
		}
		return nil
	})
}

func TestAMomentOfTheDatabaseIsItsOwn(t *testing.T) {
	at := time.Date(2026, 10, 26, 8, 0, 0, 500_000_000, time.UTC)
	if found, is := Moment(at); !is || found != 1793001600.5 {
		t.Errorf("%v is %v, %v", at, found, is)
	}
}

func TestTheDaysAreListedAsPythonListsThem(t *testing.T) {
	reference.Each(t, "live_days", func(c struct{ In, Want string }) error {
		in := object(t, c.In)
		real := map[string]float64{}
		for day, result := range in.Get("real").(*pyjson.Object).All() {
			real[day] = *floatOf(result)
		}
		if got := text(LiveDays(objects(in.Get("paper")), real, nil)); got != c.Want {
			return fmt.Errorf("%s: got %s\nwanted %s", c.In, got, c.Want)
		}
		return nil
	})
}
