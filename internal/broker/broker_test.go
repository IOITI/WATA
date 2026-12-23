package broker

import (
	"cmp"
	"context"
	"math"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
)

type stage = brokertest.Stage

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	return brokertest.Object(t, text)
}

func none(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// acted plays a play out, and gives what it answered.
func acted(t *testing.T, s *stage) (results any) {
	play, log := s.Play, s.Log()
	configured, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	configured.Lay("trade.config.general.retry_config", play.In("config").Get("trade.config.general.retry_config"))
	records := NewRecords(s, "trader", log)
	b, err := New(configured, saxo.Account{Key: "KEY-A", ClientKey: "KEY-C"}, s, records, log)
	if err != nil {
		return err.Error()
	}
	cooldown, _ := pyjson.Kept(play.Get("cooldown"))
	sales := &Sales{Broker: b, Tables: s, Cooldown: cooldown, Zone: time.UTC, Log: log, Say: s.Say}
	if enough, is := pyjson.Real(play.Get("enough")); is {
		sales.Enough = &enough
	}
	if play.Get("reports") == true {
		sales.Report = func(context.Context) error {
			s.Note("report")
			return s.Failing("report")
		}
	}
	var all []any
	for _, step := range play.Objects("steps") {
		all = append(all, one(t.Context(), step, b, sales, records))
		then, _ := pyjson.Real(step.Get("then"))
		time.Sleep(time.Duration(math.Round(then*1000)) * time.Millisecond)
	}
	sales.Wait(time.Minute)
	records.Wait()
	all = append(all, sorted(sales.underWay))
	if worth := b.LastWorth(); worth.At.IsZero() {
		all = append(all, nil)
	} else {
		all = append(all, worth.Value)
	}
	return all
}

func texts(list []any) []string {
	all := make([]string, len(list))
	for i, one := range list {
		all[i], _ = one.(string)
	}
	return all
}

func one(ctx context.Context, step *pyjson.Object, b *Broker, sales *Sales, records *Records) any {
	failure := func(err error) any { return pyjson.Obj("error", Words(err), "funds", saxo.RefusedForFunds(err)) }
	given := step.In("why")
	text := func(name string) *string {
		if held, is := given.Get(name).(string); is {
			return &held
		}
		return nil
	}
	why := Why{
		Purpose: Purpose(given.Text("purpose")), PositionID: given.Text("position_id"), SignalUUID: given.Text("signal_uuid"),
		Direction: given.Text("action"), Reason: given.Text("reason"),
		Instrument: saxo.Instrument{Name: text("instrument_name"), Symbol: text("instrument_symbol"), Currency: text("instrument_currency")},
	}
	if seen, is := pyjson.Real(given.Get("price_seen")); is {
		why.PriceSeen = &seen
	}
	amount, _ := pyjson.Kept(step.Get("amount"))
	uic, _ := pyjson.Whole(step.Get("uic"))
	switch step.Text("do") {
	case "order":
		id, err := b.Order(ctx, saxo.Market{Side: saxo.Side(step.Text("side")), Amount: amount, UIC: int(uic), AssetType: step.Text("type")}, why)
		if err != nil {
			return failure(err)
		}
		return id
	case "protect":
		price, _ := pyjson.Real(step.Get("price"))
		id, err := b.Protect(ctx, saxo.Stop{
			PositionID: step.Text("position"), Amount: amount, UIC: int(uic), AssetType: step.Text("type"), Type: step.Text("order_type"), Price: price,
		}, why)
		if err != nil {
			return failure(err)
		}
		return id
	case "cancel":
		if err := b.Cancel(ctx, step.Text("ids"), why); err != nil {
			return Words(err)
		}
		return true
	case "find":
		trace := NewTrace(ToOpen, "")
		trace.Sent()
		trace.Accepted(step.Text("id"))
		defer records.Keep(trace, nil)
		position, err := b.Find(ctx, trace)
		if err != nil {
			return failure(err)
		}
		return position.ID
	case "close":
		closed, err := sales.Close(ctx, Which{step.Text("direction"), step.Text("but")}, step.Get("later") == true)
		if err != nil {
			return failure(err)
		}
		unsold := []any{}
		slices.SortFunc(closed.Unsold, func(a, b Unsold) int { return cmp.Compare(a.PositionID, b.PositionID) })
		for _, one := range closed.Unsold {
			unsold = append(unsold, []any{one.PositionID, none(one.Direction), one.Reason, one.Why})
		}
		return []any{listOf(closed.Sold), closed.Failed, unsold, listOf(closed.NotListed)}
	case "wait":
		return b.WaitClosed(ctx, texts(step.List("ids")))
	case "power":
		return figure(b.SpendingPower(ctx))(failure)
	}
	return figure(b.Value(ctx))(failure)
}

func figure(value float64, err error) func(func(error) any) any {
	return func(failure func(error) any) any {
		if err != nil {
			return failure(err)
		}
		return value
	}
}

func listOf(ids []string) []any {
	all := []any{}
	for _, id := range ids {
		all = append(all, id)
	}
	return all
}

type played struct {
	In   string
	Want string
}

func TestOrdersAndSalesAreMadeAsPythonMakesThem(t *testing.T) {
	reference.Each(t, "plays", func(c played) (differs error) {
		play, want := object(t, c.In), object(t, c.Want)
		synctest.Test(t, func(t *testing.T) {
			s := brokertest.New(t, play)
			differs = s.Differs(acted(t, s), want)
		})
		return differs
	})
}
