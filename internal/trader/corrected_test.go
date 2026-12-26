package trader

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// dealing makes a trader that holds two positions, the first as said and the other short, and answers what is asked of Saxo with answers, by kind: a
// text is what went wrong.
func dealing(t *testing.T, first string, rules *pyjson.Object, answers map[string]any) (*trader, *floor) {
	t.Helper()
	if rules == nil {
		rules = &pyjson.Object{}
	}
	rules.Set("allowed_indices", pyjson.Obj("indice_ids", pyjson.Obj("us100", "1909050")))
	rules.Set("day_trading", pyjson.Obj("percent_profit_wanted_per_days", 1.7, "max_day_loss_percent", -25.0,
		"dont_enter_trade_if_day_profit_is_more_than", 1.25, "close_position_time", "21:55"))
	f := newFloor(t, pyjson.Obj("login", []any{[]any{0, nil, 2400000}}, "rules", rules, "managed", []any{
		pyjson.Obj("position_id", "5001", "action", first), pyjson.Obj("position_id", "5002", "action", "short"),
	}), &pyjson.Object{})
	f.Answer = func(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
		f.Note("asked", kind)
		answer := answers[kind]
		if wrong, is := answer.(string); is {
			return f.Given(ctx, path, pyjson.Obj("silent", wrong))
		}
		body, _ := answer.(*pyjson.Object)
		return f.Given(ctx, path, pyjson.Obj("status", 200, "body", body))
	}
	trader, _ := over(t, f, f, t.TempDir())
	return trader, f
}

func signalled(action string) *pyjson.Object {
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	return pyjson.Obj("action", action, "indice", "us100", "signal_timestamp", now, "alert_timestamp", now, "received_timestamp", now,
		"signal_uuid", "8a7e2c9e-0000-4000-8000-000000000001")
}

// A close that cannot see what Saxo holds is not lost: the position monitor, which tries again, is given what it was to sell.
func TestACloseThatCannotSeeThePositionsIsHandedOver(t *testing.T) {
	for name, is := range map[string]struct {
		action, first string
		rules         *pyjson.Object
		handed        []string
		outcome, says string
	}{
		"a close":               {"close-position", "long", nil, []string{"5001", "5002"}, "failed", "Closed 0 position(s). Not sold: 5001 (Saxo's positions could not be read: "},
		"a close of the shorts": {"close-short", "long", nil, []string{"5002"}, "failed", "handed to the position monitor."},
		"an entry": {"long", "short", pyjson.Obj("market_hours", pyjson.Obj("trading_start_hour", 8, "trading_end_hour", 22, "risky_trading_start_hour", 21,
			"risky_trading_start_minute", 50)), []string{"5001", "5002"}, "failed", ". Not sold: 5001 (Saxo's positions could not be read: "},
		"a refused entry": {"long", "long", pyjson.Obj("market_hours", pyjson.Obj("trading_start_hour", 17, "trading_end_hour", 22,
			"risky_trading_start_hour", 21, "risky_trading_start_minute", 0)), []string{"5002"}, "refused", "closed 0 short position(s) the signal turned against. Not sold: 5002"},
	} {
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(time.Until(time.Date(2026, 11, 18, 10, 10, 0, 0, time.UTC)))
			trader, f := dealing(t, is.first, is.rules, map[string]any{"positions": "ReadTimeout", "watchlist": pyjson.Obj()})
			_ = trader.handle(t.Context(), signalled(is.action))
			trader.finish()
			handed := f.Told("handed")
			if len(handed) != len(is.handed) {
				t.Fatalf("%s: handed over %v, and journaled %v", name, handed, f.Told("journal"))
			}
			for i, id := range is.handed {
				if !strings.Contains(handed[i], id) {
					t.Errorf("%s: handed over %v", name, handed)
				}
			}
			journal, message := strings.Join(f.Told("journal"), ""), strings.Join(f.Told("said"), "")
			if !strings.Contains(journal, `"outcome": "`+is.outcome+`"`) || !strings.Contains(journal, is.says) || !strings.Contains(message, "handed to the position monitor") {
				t.Errorf("%s: journaled %s, and said %s", name, journal, message)
			}
			for _, one := range f.Told("asked") {
				if strings.Contains(one, "place") {
					t.Errorf("%s: something is ordered", name)
				}
			}
		})
	}
}

// An entry stored just before the trader started is traded once, though the trader before ended before it wrote it down.
func TestAnEntryTheTraderBeforeTradedIsNotTradedAgain(t *testing.T) {
	positions := func(opened string) *pyjson.Object {
		return pyjson.Obj("Data", []any{pyjson.Obj("PositionId", "5009", "PositionBase", pyjson.Obj("Uic", 90, "ExecutionTimeOpen", opened))})
	}
	orders := func(side string) *pyjson.Object {
		return pyjson.Obj("Data", []any{pyjson.Obj("OrderId", "801", "Uic", 90, "BuySell", side)})
	}
	for name, is := range map[string]struct {
		action            string
		positions, orders any
		why               string
	}{
		"nothing came of it":              {"long", positions("2026-11-18T09:00:00.000000Z"), orders("Sell"), ""},
		"a position was opened since":     {"long", positions("2026-11-18T10:10:00.400000Z"), orders("Sell"), "bought position 5009 meanwhile"},
		"its order is at work":            {"long", positions("2026-11-18T09:00:00.000000Z"), orders("Buy"), "order 801 to buy is still at work"},
		"Saxo cannot say what is held":    {"short", "ReadTimeout", orders("Sell"), "Saxo could not say whether it was traded: "},
		"Saxo cannot say what is at work": {"short", positions("2026-11-18T09:00:00.000000Z"), "ReadTimeout", "Saxo could not say whether it was traded: "},
		"it is a close":                   {"close-position", "ReadTimeout", "ReadTimeout", ""},
	} {
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(time.Until(time.Date(2026, 11, 18, 10, 10, 0, 0, time.UTC)))
			trader, f := dealing(t, "long", nil, map[string]any{"positions": is.positions, "orders": is.orders})
			signal := signalled(is.action)
			time.Sleep(3 * time.Second)
			in := &inbox{log: slog.New(slog.DiscardHandler), journal: trader.journal, replays: 10, seen: recent{most: 8},
				bought: func(signal *pyjson.Object) string { return trader.boughtBefore(t.Context(), signal) }}
			given := len(in.fresh([]*pyjson.Object{signal}))
			trader.journal.wait()
			journal := strings.Join(f.Told("journal"), "")
			if (given == 1) != (is.why == "") || !strings.Contains(journal, is.why) || is.why != "" && !strings.Contains(journal, `"outcome": "ignored"`) {
				t.Errorf("%s: given %d times, and journaled %s", name, given, journal)
			}
			if in.fresh([]*pyjson.Object{signalled("long").Set("signal_uuid", "b")}); len(f.Told("asked")) > 2 {
				t.Errorf("%s: Saxo is asked of a signal that came since", name)
			}
		})
	}
}

// A balance that Saxo was asked for before an order went, and gave after it, sizes nothing.
func TestABalanceReadAcrossAnOrderIsNotKept(t *testing.T) {
	for name, goes := range map[string]func(b *balance){"forgotten": (*balance).forget, "moved": (*balance).moved, "kept": func(*balance) {}} {
		kept := &balance{lasts: 40}
		powers := []float64{100, 250}
		kept.read = func(context.Context) (float64, error) {
			power := powers[0]
			powers = powers[1:]
			if power == 100 {
				goes(kept)
			}
			return power, nil
		}
		if first, err := kept.refresh(t.Context()); first != 100 || err != nil {
			t.Error(first, err)
		}
		power, err := kept.now(t.Context(), slog.New(slog.DiscardHandler))
		if err != nil || (power == 100) != (name == "kept") {
			t.Errorf("%s while it was read, an order is sized on %v (%v)", name, power, err)
		}
	}
}

// between is what the services share, the position monitor having one of the positions.
type between struct{ its string }

func (b between) Take(_ context.Context, id string) bool { return id != b.its }
func (between) Give(string)                              {}

func TestAPositionTheMonitorIsSellingIsLeftToIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Date(2026, 11, 18, 10, 10, 0, 0, time.UTC)))
		one := brokertest.Object(t, `{"PositionId": "5002", "PositionBase": {"Amount": 3, "Uic": 90, "AssetType": "WarrantKnockOut", "CanBeClosed": true}}`)
		trader, f := dealing(t, "long", nil, map[string]any{"positions": pyjson.Obj("Data", []any{one}), "closed": pyjson.Obj("Data", []any{})})
		trader.sales.Between = between{"5002"}
		if err := trader.handle(t.Context(), signalled("close-short")); err != nil {
			t.Error(err)
		}
		trader.finish()
		if journal := strings.Join(f.Told("journal"), ""); !strings.Contains(journal, "Being sold by the position monitor already: 5002") || len(f.Told("handed"))+len(f.Told("said")) != 0 {
			t.Errorf("journaled %s, handed over %v, and said %v", journal, f.Told("handed"), f.Told("said"))
		}
	})
}

// An entry whose purchase was not sent, since the server that would take over could not be told of it first, is one that
// bought nothing: it is written down and said, and the trader goes on with the next signal.
func TestAPurchaseThatWasNotSentIsAnEntryThatFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Date(2026, 11, 18, 10, 10, 0, 0, time.UTC)))
		trader, f := dealing(t, "long", nil, map[string]any{})
		e := entryOf(signalled("long"), slog.New(slog.DiscardHandler))
		if err := trader.notTraded(t.Context(), e, saxo.Unsent(errors.New("It did not confirm it in time."))); err != nil {
			t.Errorf("the trader does not know what to do with it: %v", err)
		}
		trader.finish()
		const why = "OrderNotSentException: The order was not sent. It did not confirm it in time."
		if journal := strings.Join(f.Told("journal"), ""); !strings.Contains(journal, `"outcome": "failed"`) || !strings.Contains(journal, why) {
			t.Errorf("journaled %s", journal)
		}
		if said := strings.Join(f.Told("said"), ""); !strings.Contains(said, "The order was not sent.") {
			t.Errorf("said %s", said)
		}
	})
}
