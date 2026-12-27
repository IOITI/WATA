package monitor

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// kept are the positions that the table says are to be sold.
func (d *desk) kept(t *testing.T) string {
	t.Helper()
	found, err := d.ToSell(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return signed(found)
}

// seconds lets some go by, with what the monitor does at each.
func (d *desk) seconds(t *testing.T, many int) {
	t.Helper()
	for range many {
		time.Sleep(time.Second)
		d.told(t.Context())
		d.locked(func() { d.m.flatten(t.Context()) })
	}
}

// again is the monitor that starts after the one of a desk, over the same rows and the same Saxo.
func (d *desk) again(t *testing.T) {
	t.Helper()
	d.m.stop(time.Minute)
	d.m = over(t, d.floor, d, t.TempDir())
	d.m.takeUp(t.Context())
}

func TestASaleThatWasNotEndedIsTakenUpByTheNextMonitor(t *testing.T) {
	led(t, 2, `[]`, func(t *testing.T, d *desk) {
		d.m.takeUp(t.Context())
		d.told(t.Context())
		d.refuses = 1
		d.m.operation(t.Context(), d.closes("5001")) // refused by Saxo, and to be tried again
		time.Sleep(100 * time.Millisecond)
		if len(d.ordered()) != 1 || d.kept(t) != "5001" {
			t.Fatalf("after %v, the table holds %q", d.ordered(), d.kept(t))
		}
		found, _ := d.ToSell(t.Context())
		if found[0].Reason != "Explicit Close (position 5001)" || found[0].Direction != "long" || time.Since(found[0].Since) > time.Second {
			t.Errorf("it holds %+v", found[0])
		}
		began := found[0].Since

		time.Sleep(20 * time.Minute) // this one is gone without a word, and the next one starts
		d.again(t)
		if one := d.m.intents.of("5001"); one == nil || one.reason != "Explicit Close (position 5001)" || time.Unix(int64(one.since), 0).Sub(began) > time.Second {
			t.Fatalf("the next one is to sell %+v", d.m.intents)
		}
		if len(d.ordered()) != 1 {
			t.Error("it sells before Saxo says what it holds")
		}
		d.seconds(t, 1)
		if orders := d.ordered(); len(orders) != 2 || orders[1] != "5001" {
			t.Errorf("it had the orders %v", orders)
		}
		d.seconds(t, 3)
		if d.kept(t) != "" || len(d.m.intents) != 0 || len(d.ordered()) != 2 {
			t.Errorf("once sold, the table holds %q after the orders %v", d.kept(t), d.ordered())
		}
	})
}

// The monitor before may have had Saxo's order without living to write it down: a second one would compete with it.
func TestASaleTakenUpLooksForTheOneThatIsAtWork(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.toSell = []postgres.ToSell{{PositionID: "5001", Direction: "long", Reason: "Performance (Stoploss)", Since: time.Now()}}
		d.resting = []any{pyjson.Obj("OrderId", "8000", "Uic", 5001, "BuySell", "Sell")}
		d.m.takeUp(t.Context())
		d.seconds(t, 5)
		if len(d.ordered()) != 0 || d.kept(t) != "5001" {
			t.Errorf("beside the sale at work, it had the orders %v; the table holds %q", d.ordered(), d.kept(t))
		}
		d.leaves("5001")
		d.seconds(t, 2)
		if d.kept(t) != "" || len(d.ordered()) != 0 {
			t.Errorf("once it was filled, the table holds %q, and it had the orders %v", d.kept(t), d.ordered())
		}
	})
}

// A protective stop that rests on the position waits for a price of its own: it is no sale at work, and is taken back by one.
func TestAPositionsOwnStopIsNoSaleAtWork(t *testing.T) {
	for name, starts := range map[string]func(t *testing.T, d *desk){
		"just taken over": func(_ *testing.T, d *desk) { d.m.looksFirst = now() + looksFirstFor },
		"a sale taken up": func(t *testing.T, d *desk) {
			d.toSell = []postgres.ToSell{{PositionID: "5001", Direction: "long", Reason: "Performance (Stoploss)", Since: time.Now()}}
			d.m.takeUp(t.Context())
		},
	} {
		led(t, 1, `[]`, func(t *testing.T, d *desk) {
			back := false
			d.positions[0].In("one").In("PositionBase").Set("RelatedOpenOrders", []any{pyjson.Obj("OrderId", "8000", "OpenOrderType", "StopIfTraded")})
			d.resting = []any{pyjson.Obj("OrderId", "8000", "Uic", 5001, "BuySell", "Sell", "OpenOrderType", "StopIfTraded")}
			d.Answer = func(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
				if kind != "cancel" {
					return d.saxo(ctx, kind, path, asked)
				}
				d.mu.Lock()
				back, d.resting = true, nil
				d.mu.Unlock()
				return d.Given(ctx, path, pyjson.Obj("after", 0.05, "body", pyjson.Obj("Orders", []any{})))
			}
			starts(t, d)
			d.bid("5001", 4)
			d.seconds(t, 2)
			if !back || !slices.Equal(d.ordered(), []string{"5001"}) {
				t.Errorf("%s: it had the orders %v, the stop taken back: %t", name, d.ordered(), back)
			}
		})
	}
}

// The stream tells nothing of an account that holds nothing: a sale taken up for a position that is gone is over all the same.
func TestASaleTakenUpForAnAccountThatHoldsNothingIsOver(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.toSell = []postgres.ToSell{{PositionID: "5001", Direction: "long", Reason: "Performance (Stoploss)", Since: time.Now()}}
		d.leaves("5001") // while no monitor ran
		time.Sleep(time.Second)
		d.m.takeUp(t.Context())
		d.locked(func() { d.m.flatten(t.Context()) })
		if d.kept(t) != "5001" {
			t.Fatal("it is forgotten before Saxo says what it holds")
		}
		d.locked(func() { d.m.reconcile(t.Context()) })
		time.Sleep(time.Second)
		if d.kept(t) != "" || len(d.m.intents) != 0 || len(d.ordered()) != 0 {
			t.Errorf("the table holds %q, and it had the orders %v", d.kept(t), d.ordered())
		}
	})
}

// What waited in the queue of a server that leads again is of the days it did not: a report made now would be of today.
func TestAReportAskedOnAnotherDayIsNotMade(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		ask := func(at time.Time) {
			d.m.operation(t.Context(), pyjson.MustMarshal(pyjson.Obj("action", "daily_stats", "mqsend_timestamp", at.UTC().Format(pytime.Zulu)), pyjson.Style{}))
		}
		today := pytime.DateOf(time.Now().In(d.m.settings.trading)).Localize(0, 0, 0, d.m.settings.trading)
		ask(today.Add(-time.Second))
		if made := d.Told("report"); len(made) != 0 {
			t.Errorf("the report of the day before was made: %v", made)
		}
		ask(today)
		d.m.operation(t.Context(), []byte(`{"action": "daily_stats"}`)) // which says no moment
		if made := d.Told("report"); len(made) != 2 {
			t.Errorf("%d reports were made of those asked today", len(made))
		}
	})
}

// What Saxo no longer lists as the monitor starts was sold meanwhile.
func TestASaleEndedMeanwhileIsForgotten(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.toSell = []postgres.ToSell{{PositionID: "4000", Reason: "Performance (Stoploss)", Since: time.Now()}}
		d.m.takeUp(t.Context())
		d.seconds(t, 2)
		if d.kept(t) != "" || len(d.m.intents) != 0 || len(d.ordered()) != 0 {
			t.Errorf("the table holds %q, and it had the orders %v", d.kept(t), d.ordered())
		}
	})
}

// away is a table that cannot be read nor written for a while.
type away struct {
	*desk
	until time.Time
	tried int
}

func (a *away) ToSell(ctx context.Context) ([]postgres.ToSell, error) {
	if time.Now().Before(a.until) {
		return nil, errors.New("the database is away")
	}
	return a.desk.ToSell(ctx)
}

func (a *away) ReplaceToSell(ctx context.Context, wanted []postgres.ToSell) error {
	a.tried++
	if time.Now().Before(a.until) {
		time.Sleep(3 * time.Second)
		return errors.New("the database is away")
	}
	return a.desk.ReplaceToSell(ctx, wanted)
}

func TestNoSaleWaitsForItsRow(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		rows := &away{desk: d, until: time.Now().Add(30 * time.Second)}
		d.m = over(t, d.floor, rows, t.TempDir())
		d.m.takeUp(t.Context())
		d.fills = time.Minute
		d.bid("5001", 4)
		began := time.Now()
		d.told(t.Context())
		if long := time.Since(began); len(d.ordered()) != 1 || long > 400*time.Millisecond { // Saxo's own 300
			t.Errorf("after %v, it had the orders %v", long, d.ordered())
		}
		d.seconds(t, 40)
		if d.kept(t) != "5001" || rows.tried > 12 {
			t.Errorf("the table holds %q after %d tries", d.kept(t), rows.tried)
		}
		if said := strings.Count(strings.Join(d.Told("log"), ""), "The table of the positions to be sold cannot be reached"); said != 1 {
			t.Errorf("said %d times", said)
		}
	})
}

// What the monitor before left is not written over because it could not be read at first: it is taken up once it can be.
func TestATableThatCouldNotBeReadIsNotEmptied(t *testing.T) {
	led(t, 2, `[]`, func(t *testing.T, d *desk) {
		d.toSell = []postgres.ToSell{{PositionID: "5002", Direction: "long", Reason: "Explicit Close (position 5002)", Since: time.Now().Add(-time.Hour)}}
		d.m = over(t, d.floor, &away{desk: d, until: time.Now().Add(20 * time.Second)}, t.TempDir())
		d.m.takeUp(t.Context())
		d.fills = 15 * time.Second // so that both are to be sold at once
		d.bid("5001", 4)           // it sells one of its own meanwhile
		d.seconds(t, 15)
		if d.kept(t) != "5002" || !slices.Equal(d.ordered(), []string{"5001"}) {
			t.Fatalf("while it cannot be read, it holds %q, after the orders %v", d.kept(t), d.ordered())
		}
		d.seconds(t, 60)
		if d.kept(t) != "" || !slices.Equal(d.ordered(), []string{"5001", "5002"}) {
			t.Errorf("once it was read, it holds %q, after the orders %v", d.kept(t), d.ordered())
		}
	})
}

// A stop leaves a sale both in the table and in the queue, whose messages are worth a minute: a longer stop has it taken up
// from the table, and nobody is told that it was forgotten.
func TestASaleTakenUpIsNotSaidToBeIgnored(t *testing.T) {
	led(t, 2, `[]`, func(t *testing.T, d *desk) {
		d.toSell = []postgres.ToSell{{PositionID: "5001", Direction: "long", Reason: "Explicit Close (position 5001)", Since: time.Now()}}
		asked := d.closes("5001")
		time.Sleep(5 * time.Minute)
		d.m.takeUp(t.Context())
		d.m.operation(t.Context(), asked)
		d.m.operation(t.Context(), bytes.Replace(asked, []byte("5001"), []byte("4000"), 1)) // which ended as another server led
		d.m.operation(t.Context(), bytes.Replace(asked, []byte("5001"), []byte("5002"), 1))
		if said := d.Told("said"); len(said) != 1 || !strings.Contains(said[0], "Close of position 5002 requested from the admin was IGNORED") {
			t.Errorf("said %v", said)
		}
		d.seconds(t, 2)
		if !slices.Equal(d.ordered(), []string{"5001"}) {
			t.Errorf("it had the orders %v", d.ordered())
		}
	})
}

// The server that led before may have sold it already, just before it stopped: for a minute, even the first sale of a
// position whose stop was hit looks for one at work.
func TestAfterATakeoverAnUrgentSaleLooksForAnotherFirst(t *testing.T) {
	for name, c := range map[string]struct {
		since float64 // seconds the server has led for, -1 where WATA has one
		looks int
	}{"one server": {-1, 0}, "just taken over": {0, 1}, "a minute later": {61, 0}} {
		led(t, 1, `[]`, func(t *testing.T, d *desk) {
			if c.since >= 0 {
				d.m.looksFirst = now() + looksFirstFor - c.since
			}
			looked := 0
			d.Answer = func(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
				if kind == "orders" {
					looked++
				}
				return d.saxo(ctx, kind, path, asked)
			}
			d.bid("5001", 4)
			d.told(t.Context())
			if looked != c.looks || len(d.ordered()) != 1 {
				t.Errorf("%s: it looked %d times, then had the orders %v", name, looked, d.ordered())
			}
		})
	}
}
