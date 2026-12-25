package monitor

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// desk is a Wednesday afternoon that a test leads by hand: a monitor over positions bought an hour ago at 5.00, which it
// sells at a loss of 15 %, and what Saxo lists of them, quotes and answers.
type desk struct {
	*floor
	m *monitor

	takes    map[string]time.Duration // how long Saxo takes over a question of a kind
	refuses  int                      // so many orders are refused before one is taken
	fills    time.Duration            // how long a position whose sale was taken is still listed
	unlisted bool                     // Saxo never lists it among those it closed
	resting  []any                    // the orders at work

	mu     sync.Mutex
	bids   map[string]float64
	gone   map[string]time.Time // when each that was sold leaves the list
	orders []string             // the positions that orders came for, in the order they came
	atOnce int                  // the orders that wait for their answer, and the most there were
	most   int
}

// led has a test lead a desk, on a clock that goes on by itself while everyone waits.
func led(t *testing.T, held int, tables string, test func(t *testing.T, d *desk)) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)))
		var positions []any
		for n := range held {
			positions = append(positions, pyjson.Obj("best", 0.0, "row", []any{0, "long", true}, "one", pyjson.Obj(
				"PositionId", strconv.Itoa(5001+n), "PositionBase", pyjson.Obj("Amount", 3, "Uic", 5001+n, "AssetType", "WarrantKnockOut", "OpenPrice", 5.0,
					"CanBeClosed", true, "Status", "Open", "SourceOrderId", strconv.Itoa(7001+n), "ExecutionTimeOpen", "2026-11-18T13:10:00.000000Z"),
				"DisplayAndFormat", pyjson.Obj("Description", "US Tech 100 Turbo Long 23500 SG"))))
		}
		play := pyjson.Obj("positions", positions, "today", 0.0, "tables", object(t, `{"are": `+tables+`}`).List("are"),
			"rules", object(t, `{"day_trading": {"percent_profit_wanted_per_days": 50.0, "max_day_loss_percent": -90.0,
				"dont_enter_trade_if_day_profit_is_more_than": 40.0, "close_position_time": "21:55"}, "allowed_indices": {"indice_ids": {"us100": "1909050"}}}`),
			"set", object(t, `{"trade.config.position_management": {"index_between_quotes": true, "performance_thresholds": {"stoploss_percent": -15, "max_profit_percent": 60}},
				"trade.config.capital_feed": {"enabled": true}}`))
		d := deskOf(t, play, folder)
		d.takes["place"] = 300 * time.Millisecond
		for n := range held {
			d.bids[strconv.Itoa(5001+n)] = 5
		}
		test(t, d)
		d.m.sales.Wait(time.Minute)
		d.m.records.Wait()
	})
}

// deskOf is the desk of a play.
func deskOf(t *testing.T, play *pyjson.Object, folder string) *desk {
	d := &desk{floor: newFloor(t, play, &pyjson.Object{}), takes: map[string]time.Duration{}, bids: map[string]float64{}, gone: map[string]time.Time{}}
	d.floor.Answer = d.saxo
	d.m = over(t, d.floor, d, folder)
	return d
}

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value.(*pyjson.Object)
}

func (d *desk) saxo(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
	after := d.takes[kind].Seconds()
	switch kind {
	case "positions":
		return d.Given(ctx, path, pyjson.Obj("after", after, "body", pyjson.Obj("Data", d.lists())))
	case "orders":
		return d.Given(ctx, path, pyjson.Obj("after", after, "body", pyjson.Obj("Data", d.resting)))
	case "closed":
		var closed []any
		d.mu.Lock()
		for id, at := range d.gone {
			if !d.unlisted && !time.Now().Before(at) {
				closed = append(closed, pyjson.Obj("ClosedPosition", pyjson.Obj("OpeningPositionId", id, "OpenPrice", 5.0, "ClosingPrice", d.bids[id], "Amount", 3)))
			}
		}
		d.mu.Unlock()
		return d.Given(ctx, path, pyjson.Obj("after", after, "body", pyjson.Obj("Data", closed)))
	}
	id := strconv.FormatInt(whole(asked.(*pyjson.Object).Get("Uic")), 10)
	d.mu.Lock()
	d.orders = append(d.orders, id)
	refused := len(d.orders) <= d.refuses
	d.atOnce++
	d.most = max(d.most, d.atOnce)
	d.mu.Unlock()
	answer := pyjson.Obj("after", after, "body", pyjson.Obj("OrderId", "8001"))
	if refused {
		answer = pyjson.Obj("after", after, "status", 400, "reason", "Bad Request", "body", `{"ErrorInfo": {"ErrorCode": "OrderRejected", "Message": "No."}}`)
	}
	given, err := d.Given(ctx, path, answer)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.atOnce--
	if _, already := d.gone[id]; err == nil && !already {
		d.gone[id] = time.Now().Add(d.fills)
	}
	return given, err
}

// lists are the positions as Saxo lists them now.
func (d *desk) lists() []any {
	d.mu.Lock()
	defer d.mu.Unlock()
	var all []any
	for _, one := range d.positions {
		id := one.In("one").Text("PositionId")
		if at, sold := d.gone[id]; sold && !time.Now().Before(at) {
			continue
		}
		listed := &pyjson.Object{}
		for key, value := range one.In("one").All() {
			listed.Set(key, value)
		}
		listed.Set("PositionView", pyjson.Obj("Bid", d.bids[id], "Ask", d.bids[id]+0.02))
		all = append(all, listed)
	}
	return all
}

func (d *desk) bid(id string, price float64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bids[id] = price
}

// leaves is a position sold by somebody else.
func (d *desk) leaves(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gone[id] = time.Now()
}

func (d *desk) ordered() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.orders)
}

// told has the stream tell what Saxo lists now.
func (d *desk) told(ctx context.Context) {
	var held []saxo.Position
	for _, one := range d.lists() {
		held = append(held, saxo.PositionOf(one.(*pyjson.Object)))
	}
	d.m.positionsTold(ctx, held)
}

// locked does something as what the monitor does at once is done.
func (d *desk) locked(do func()) {
	d.m.mu.Lock()
	defer d.m.mu.Unlock()
	do()
}

func (d *desk) closes(id string) []byte {
	return pyjson.MustMarshal(pyjson.Obj("action", "close_position", "position_id", id, "requested_at", time.Now().UTC().Format(time.RFC3339)), pyjson.Style{})
}

// The 14 protections against a sale made twice, lost, or decided on what is no longer so. Those of the balance and of the
// signal in hand are the trader's (internal/trader), that of the stream's own list is internal/saxo/stream's, that of an
// order's row internal/broker's (TestARowHoldsWhatWasKnownWhenItWasKept).

func TestAPositionIsSoldOnceThoughEverythingDecidesItAtOnce(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.fills = 5 * time.Second // listed still, long after its order was taken
		d.bid("5001", 4)
		d.told(t.Context())
		if len(d.ordered()) != 1 {
			t.Fatalf("a position under its stop has the orders %v", d.ordered())
		}
	})
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.fills = 5 * time.Second
		d.bid("5001", 4)
		var all sync.WaitGroup
		for n := range 40 { // before, during and after the order's answer, and while its end is looked for
			all.Go(func() {
				time.Sleep(time.Duration(n*25) * time.Millisecond)
				switch n % 4 {
				case 0:
					d.told(t.Context())
				case 1:
					d.locked(func() { _, _ = d.m.lookAtSaxo(t.Context()) })
				case 2:
					d.locked(func() { d.m.flatten(t.Context()) })
				case 3:
					d.m.operation(t.Context(), d.closes("5001"))
				}
			})
		}
		all.Wait()
		if len(d.ordered()) != 1 {
			t.Errorf("it is sold %d times", len(d.ordered()))
		}
	})
}

// broken are tables that take nothing.
type broken struct{ *desk }

func (broken) RecordOrder(context.Context, postgres.Order) error { return errors.New("no table") }
func (broken) RecordExecution(context.Context, postgres.OrderExecution) error {
	return errors.New("no table")
}
func (broken) RecordRequest(context.Context, postgres.OrderRequest) error {
	return errors.New("no table")
}
func (broken) RecordLoss(context.Context, time.Time) error { return errors.New("no table") }
func (broken) RecordClosure(context.Context, string, postgres.Closure) error {
	return errors.New("no table")
}

func TestWhatFailsOnceSaxoTookASaleHasNoOtherSent(t *testing.T) {
	for _, unlisted := range []bool{false, true} { // its end cannot be written, or is never found
		led(t, 1, `[]`, func(t *testing.T, d *desk) {
			d.m = over(t, d.floor, broken{d}, t.TempDir())
			d.m.say = func(context.Context, string) error { return errors.New("no queue") }
			d.m.sales.Say = d.m.say
			d.fills, d.unlisted = time.Hour, unlisted
			d.bid("5001", 4)
			for range 39 { // for as long as the order has to be filled in
				d.told(t.Context())
				time.Sleep(500 * time.Millisecond)
			}
			if len(d.ordered()) != 1 {
				t.Errorf("unlisted %t: a sale that Saxo took is made %d times", unlisted, len(d.ordered()))
			}
		})
	}
}

func TestAPositionIsSoldHoweverSaxoDescribesIt(t *testing.T) {
	for _, shown := range []any{[]any{"not what Saxo documents"}, "a text", nil, pyjson.Obj("Description", 7, "Symbol", nil)} {
		led(t, 1, `[]`, func(t *testing.T, d *desk) {
			d.positions[0].In("one").Set("DisplayAndFormat", shown)
			d.bid("5001", 4)
			d.told(t.Context())
			time.Sleep(10 * time.Second)
			if closed := d.Told("closure"); len(d.ordered()) != 1 || len(closed) != 1 {
				t.Errorf("described as %v, it has %d orders and %d ends written", shown, len(d.ordered()), len(closed))
			}
		})
	}
}

func TestAPositionThatWasNotSoldMayBeSoldAgain(t *testing.T) {
	for name, is := range map[string]struct {
		set    func(d *desk)
		said   string
		orders int // in all, once it may be sold again
	}{
		"its order is refused": {func(d *desk) { d.refuses = 1 }, "'errors_count': 1, 'closed_position_ids': [], 'pending': True", 2},
		"another sale is at work": {func(d *desk) { d.resting = []any{pyjson.Obj("OrderId", "8000", "Uic", 5001, "BuySell", "Sell")} },
			"'errors_count': 1, 'closed_position_ids': [], 'pending': True", 1},
		"its order was taken, in silence": {func(d *desk) { d.fills, d.unlisted = time.Minute, true },
			"'closed_initiated_count': 1, 'errors_count': 0, 'closed_position_ids': ['5001'], 'pending': False", 2},
	} {
		led(t, 1, `[]`, func(t *testing.T, d *desk) {
			is.set(d)
			d.told(t.Context())
			d.m.operation(t.Context(), d.closes("5001"))
			if lines := strings.Join(d.Told("log"), "\n"); !strings.Contains(lines, is.said) {
				t.Errorf("%s, and this is said of it:\n%s", name, lines)
			}
			time.Sleep(10 * time.Second) // the end of a sale is looked for in the first 7.5
			if d.m.sales.UnderWay("5001") {
				t.Errorf("%s: it is held as being sold, and nobody can sell it any more", name)
			}
			d.resting = nil
			for range 30 {
				d.told(t.Context())
				d.locked(func() { d.m.flatten(t.Context()) })
				time.Sleep(time.Second)
			}
			if len(d.ordered()) != is.orders {
				t.Errorf("%s: it had %d orders", name, len(d.ordered()))
			}
		})
	}
}

// What is to be sold is one thing for all who see it: its first reason, its tries and their waits.
func TestTheTriesOfASaleAreSpacedWhateverIsSeenMeanwhile(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.refuses, d.takes["place"] = 1000, 10*time.Millisecond
		d.bid("5001", 4)
		var at []float64
		for n := range 160 {
			before := len(d.ordered())
			d.told(t.Context())
			d.m.operation(t.Context(), d.closes("5001"))
			if len(d.ordered()) > before {
				at = append(at, float64(n)/4)
			}
			time.Sleep(time.Until(d.Begun.Add(time.Duration(n+1) * 250 * time.Millisecond)))
		}
		if want := []float64{0, 1, 3, 7, 15, 30}; !slices.Equal(at, want) {
			t.Errorf("a sale that fails is tried at %v s, and not at %v", at, want)
		}
		if said := d.Told("said"); len(said) != 1 || !strings.Contains(said[0], "Could not sell position 5001 (Performance (Stoploss (-15%) hit at -20.0%))") {
			t.Errorf("its failures are said so: %v", said)
		}
	})
}

func TestASaleThatFailsForLongIsTriedSoonerOnceThePriceMoves(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) { // from a price that may be older than the purchase, on which nothing else is decided
		d.positions[0].In("one").In("PositionBase").Set("ExecutionTimeOpen", "2026-11-18T14:09:55.000000Z")
		d.refuses, d.takes["place"] = 1000, 10*time.Millisecond
		d.told(t.Context())
		d.m.operation(t.Context(), d.closes("5001"))
		tried := func(seconds int) int {
			before := len(d.ordered())
			for n := range seconds {
				time.Sleep(time.Second)
				d.told(t.Context())
				d.locked(func() { d.m.flatten(t.Context()) })
				if len(d.ordered()) > before {
					return n + 1
				}
			}
			return 0
		}
		for time.Since(d.Begun) < 11*time.Minute {
			tried(100)
		}
		if after := tried(100); after < 55 {
			t.Errorf("after eleven minutes it is tried again after %d s", after)
		}
		d.bid("5001", 5.01)
		if after := tried(100); after == 0 || after > 16 {
			t.Errorf("once its price moved, it is tried again after %d s", after)
		}
	})
}

func TestAnExitIsDecidedOnce(t *testing.T) {
	led(t, 1, `[[0, 1000, "best", 300]]`, func(t *testing.T, d *desk) {
		d.fills, d.unlisted = time.Minute, true
		d.bid("5001", 4)
		var both sync.WaitGroup
		both.Go(func() { d.told(t.Context()) })
		both.Go(func() { d.locked(func() { _, _ = d.m.lookAtSaxo(t.Context()) }) }) // each waits for the best result
		both.Wait()
		d.m.sales.Wait(time.Minute)
		if losses := d.Told("loss"); len(losses) != 1 || len(d.ordered()) != 1 {
			t.Errorf("two looks at once at a position under its stop note %d losses and send %d orders", len(losses), len(d.ordered()))
		}
	})
}

func TestNothingIsWaitedForBetweenTwoQuotes(t *testing.T) {
	const slow = `[[1000, 90000, "rows", 60000], [1000, 90000, "today", 60000], [1000, 90000, "best", 60000]]`
	led(t, 1, slow, func(t *testing.T, d *desk) {
		price := func(of float64) {
			d.m.index.take(pyjson.MustMarshal(pyjson.Obj("type", "quote", "ref", "capital/US100", "bid", of, "ask", of), pyjson.Style{}))
		}
		price(24000)
		d.told(t.Context())
		time.Sleep(2 * time.Second)
		price(23880)
		d.locked(func() {
			began := time.Now()
			d.m.sales.Claim("5001")
			if d.m.judgeBetween(t.Context(), d.m.latest, now()); d.m.intents.of("5001") != nil {
				t.Error("a position that is being sold is decided on again")
			}
			d.m.sales.Release("5001")
			d.m.judgeBetween(t.Context(), d.m.latest, now())
			if decided := d.m.intents.of("5001"); decided == nil || !strings.Contains(decided.reason, "US100 between quotes") || time.Since(began) != 0 {
				t.Errorf("after %s, its sale is %+v", time.Since(began), decided)
			}
		})
	})
}

func TestAListIsNotChangedUnderWhoLooksAtIt(t *testing.T) {
	led(t, 2, `[]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		d.locked(func() {
			seen := d.m.latest
			d.leaves("5001")
			d.m.dropSold(t.Context(), ids{"5002": true})
			if !seen.lists("5001") || len(seen) != 2 || d.m.latest.lists("5001") || !d.m.latest.lists("5002") {
				t.Errorf("who looked sees %d positions, and what is known now is %d", len(seen), len(d.m.latest))
			}
		})
	})
	led(t, 2, `[[1000, 2000, "rows", 700]]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		time.Sleep(time.Second)
		d.leaves("5001")
		var looks sync.WaitGroup
		looks.Go(func() { d.told(t.Context()) })
		time.Sleep(100 * time.Millisecond) // its look waits for the rows
		if listed := d.m.figures().Get("positions_listed"); listed != 1 {
			t.Errorf("what the stream told is known once it is looked at only: %v listed", listed)
		}
		looks.Wait()
	})
}

func TestAPositionThatLeavesWhileAnotherIsSettledIsSettledToo(t *testing.T) {
	led(t, 3, `[]`, func(t *testing.T, d *desk) {
		ctx, end := context.WithCancel(t.Context())
		var loop sync.WaitGroup
		loop.Go(func() { d.m.reconcileOnceSettled(ctx) })
		d.takes["closed"] = 2 * time.Second
		d.told(ctx)
		d.leaves("5001")
		d.told(ctx)
		time.Sleep(4 * time.Second) // it settled for three, and Saxo is asked how it ended
		d.leaves("5002")
		d.told(ctx)
		time.Sleep(10 * time.Second)
		if open := d.rows(); len(open) != 1 || open[0].ID != "5003" {
			t.Errorf("the rows still open are %v", open)
		}
		end()
		loop.Wait()
	})
}

func TestAResultReachedWhileAnotherIsWrittenIsWrittenAfterIt(t *testing.T) {
	// The first is long to write, and the next one is not taken: it is still to be written once the first is.
	led(t, 1, `[[0, 50, "keep best", 300], [50, 200, "keep best", null]]`, func(t *testing.T, d *desk) {
		var both sync.WaitGroup
		d.bid("5001", 5.2)
		both.Go(func() { d.told(t.Context()) })
		time.Sleep(100 * time.Millisecond)
		d.bid("5001", 5.3)
		both.Go(func() { d.told(t.Context()) })
		both.Wait()
		time.Sleep(6 * time.Second)
		d.told(t.Context())
		if kept := strings.Join(d.Told("best"), " "); kept != `["best", "5001", 4.0] ["best", "5001", 6.0]` {
			t.Errorf("the best results written are %s", kept)
		}
	})
}

func TestTheIndexsPriceAndItsMomentAreOne(t *testing.T) {
	x := &index{epic: "US100", now: func() float64 { return 1e9 }}
	var all sync.WaitGroup
	for writer := range 2 {
		all.Go(func() {
			for n := 1 + writer; n < 4000; n += 2 {
				x.take(pyjson.MustMarshal(pyjson.Obj("type", "quote", "ref", "capital/US100", "bid", n, "ask", n, "rx", n*1000), pyjson.Style{}))
			}
		})
	}
	all.Go(func() {
		for last := 0.0; last < 3998; {
			price, at, _ := x.latest()
			if price != at || at < last {
				t.Errorf("the price of the moment %v is that of %v, after %v", at, price, last)
				return
			}
			last = at
		}
	})
	all.Wait()
}

func TestTheOldestSaleGoesFirstAndThreeAtATime(t *testing.T) {
	led(t, 5, `[]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		d.locked(func() {
			for i, since := range []float64{30, 10, 20, 50, 40} {
				d.m.intents = append(d.m.intents, &intent{id: strconv.Itoa(5001 + i), direction: "long", reason: "Explicit Close (All)", since: since, urgent: true})
			}
			d.m.flatten(t.Context())
		})
		if want := []string{"5002", "5003", "5001", "5005", "5004"}; !slices.Equal(d.ordered(), want) || d.most != 3 {
			t.Errorf("they are sold in the order %v, %d at a time", d.ordered(), d.most)
		}
	})
}

// What Go does otherwise than Python, which the plays leave out.

// Python counts a sale once its order leaves alone: one that is still looked at is cut by the stop.
func TestAStopWaitsForASaleThatIsStillLookedAt(t *testing.T) {
	led(t, 2, `[]`, func(t *testing.T, d *desk) {
		d.takes["orders"] = 2 * time.Second
		d.told(t.Context())
		var asked sync.WaitGroup
		asked.Go(func() { d.m.operation(t.Context(), d.closes("5001")) })
		time.Sleep(time.Second)
		if began := time.Now(); !d.m.stop(15*time.Second) || time.Since(began) != 1300*time.Millisecond || len(d.ordered()) != 1 {
			t.Errorf("the stop waited for %s, with %d orders sent", time.Since(began), len(d.ordered()))
		}
		asked.Wait()
		d.bid("5002", 4)
		d.told(t.Context())
		if len(d.ordered()) != 1 {
			t.Error("a sale is begun once the service stops")
		}
	})
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.takes["place"] = 20 * time.Second
		d.bid("5001", 4)
		var told sync.WaitGroup
		told.Go(func() { d.told(t.Context()) })
		synctest.Wait()
		if d.m.stop(15 * time.Second) {
			t.Error("a sale without an answer after 15 s is said to be over")
		}
		told.Wait()
	})
}

// Python's periodic reconciliation ends for good there.
// A task of Python's is ended where it waits. What followed here would be decided without what was waited for: a loss
// noted of a sale that never leaves, a sale of WATA's said to be somebody else's.
func TestNothingFollowsAWaitThatTheStopCuts(t *testing.T) {
	const long = 3 * time.Second
	sold := func(ctx context.Context, d *desk) { // both by somebody else, at a loss
		d.told(ctx)
		for _, id := range []string{"5001", "5002"} {
			d.bid(id, 4)
			d.leaves(id)
		}
	}
	look := func(ctx context.Context, d *desk) { d.told(ctx) }
	ask := func(ctx context.Context, d *desk) { d.m.operation(ctx, d.closes("5001")) }
	settled := func(ctx context.Context, d *desk) { d.locked(func() { d.m.closeSold(ctx, ids{}) }) }
	for name, is := range map[string]struct {
		tables string
		set    func(ctx context.Context, d *desk)
		waits  func(ctx context.Context, d *desk)
	}{
		"the best result is read": {`[[0, 90000, "best", 60000]]`, func(_ context.Context, d *desk) { d.bid("5001", 4); d.bid("5002", 4) }, look},
		"it is written":           {`[[0, 90000, "keep best", 60000]]`, func(_ context.Context, d *desk) { d.bid("5001", 5.5); d.bid("5002", 4.9) }, look},
		"the order is sent":       {`[]`, func(_ context.Context, d *desk) { d.takes["place"] = long }, ask},
		"the orders are read":     {`[]`, func(_ context.Context, d *desk) { d.takes["orders"] = long }, ask},
		"the reasons are read":    {`[[0, 90000, "reasons", 60000]]`, sold, settled},
		"the loss is noted":       {`[[0, 90000, "loss", 60000]]`, sold, settled},
		"the purchase of a lost one is looked for": {`[[0, 90000, "purchases", 60000]]`, func(ctx context.Context, d *desk) {
			d.positions[1].Set("row", []any{nil, nil, false})
			d.told(ctx)
			d.locked(func() { d.m.reconcile(ctx) })
			time.Sleep(time.Minute)
		}, func(ctx context.Context, d *desk) { d.locked(func() { d.m.reconcile(ctx) }) }},
		"the operator is told": {`[[0, 90000, "closure", null]]`, func(ctx context.Context, d *desk) {
			sold(ctx, d)
			say := d.m.say
			d.m.say = func(ctx context.Context, text string) error {
				if strings.HasPrefix(text, "CRITICAL") && pause.For(ctx, long) != nil {
					return ctx.Err()
				}
				return say(ctx, text)
			}
		}, settled},
	} {
		led(t, 2, is.tables, func(t *testing.T, d *desk) {
			is.set(t.Context(), d)
			seen := func() (all []string) {
				for _, kind := range []string{"log", "said", "loss", "closure", "best", "worst"} {
					all = append(all, d.Told(kind)...)
				}
				return append(all, d.ordered()...)
			}
			working, end := context.WithCancel(t.Context())
			defer end()
			var over sync.WaitGroup
			over.Go(func() { is.waits(working, d) })
			time.Sleep(500 * time.Millisecond)
			before := seen()
			end()
			over.Wait()
			time.Sleep(10 * time.Second)
			if after := seen(); !slices.Equal(after, before) {
				t.Errorf("cut while %s, it goes on: from\n%s\nto\n%s", name, strings.Join(before, "\n"), strings.Join(after, "\n"))
			}
		})
	}
}

func TestAMessageThatCannotBeSentEndsNothing(t *testing.T) {
	led(t, 1, `[[0, 1000, "closure", null]]`, func(t *testing.T, d *desk) {
		var lost atomic.Bool
		d.m.say = func(_ context.Context, text string) error {
			if lost.Load() && strings.Contains(text, "CRITICAL SYNC ERROR") {
				return errors.New("no queue")
			}
			return nil
		}
		lost.Store(true)
		ctx, end := context.WithCancel(t.Context())
		var loop sync.WaitGroup
		d.told(ctx)
		d.leaves("5001")
		d.told(ctx)
		loop.Go(func() { d.m.keepReconciled(ctx, 30*time.Second) })
		time.Sleep(10 * time.Second)
		lines := strings.Join(d.Told("log"), "\n")
		if len(d.rows()) != 1 || !strings.Contains(lines, `"CRITICAL", "SYNC ERROR: Failed DB update for Pos 5001: no closure"`) || !strings.Contains(lines, "The operator could not be told: no queue") {
			t.Errorf("with %d open, it says:\n%s", len(d.rows()), lines)
		}
		lost.Store(false)
		time.Sleep(time.Minute)
		if len(d.rows()) != 0 {
			t.Error("a message that could not be sent ended the reconciliation")
		}
		end()
		loop.Wait()
	})
}

// In Python the one read last stands, whatever was reached meanwhile.
func TestABestReadLateLowersNoneReachedMeanwhile(t *testing.T) {
	led(t, 1, `[[0, 50, "best", 300]]`, func(t *testing.T, d *desk) { // slow for the first alone
		var both sync.WaitGroup
		both.Go(func() { d.told(t.Context()) })
		time.Sleep(100 * time.Millisecond)
		d.bid("5001", 5.3)
		both.Go(func() { d.told(t.Context()) })
		both.Wait()
		if best := d.m.watched["5001"].best; best == nil || *best != 6 {
			t.Errorf("its best is %v", best)
		}
	})
}

// Whatever goes wrong inside a turn, the positions are still watched: Python's loops go on after any exception, and a
// fault that ended the monitor would end it again at its next start.
func TestAFaultCostsItsTurnAlone(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		ctx, end := context.WithCancel(t.Context())
		var loops sync.WaitGroup
		d.told(ctx)
		faults, say := 0, d.m.say
		d.m.say = func(ctx context.Context, text string) error {
			if faults < 3 { // waited for with the positions free, or beside
				faults++
				panic("no such message")
			}
			return say(ctx, text)
		}
		turns := 0
		loops.Go(func() {
			d.m.every(ctx, time.Second, "Watching failed", func(ctx context.Context) {
				turns++
				if err := d.m.tell(ctx, "a turn"); err != nil {
					t.Error(err)
				}
			})
		})
		time.Sleep(5500 * time.Millisecond)
		d.m.operation(ctx, []byte(`{"action": "close_position", "position_id": "5001", "requested_at": "2026-11-18T14:10:05.000000+00:00"}`))
		end()
		loops.Wait()
		lines := strings.Join(d.Told("log"), "\n")
		if turns != 5 || strings.Count(lines, "Watching failed: no such message") != 3 {
			t.Errorf("%d turns, and it says:\n%s", turns, lines)
		}
		if len(d.orders) != 1 {
			t.Errorf("the position is not sold when asked, after faults: %v", d.orders)
		}
	})
}

// The same of a sale: the position is given back, and tried again.
func TestAFaultInASaleIsTriedAgain(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		answer, faults := d.floor.Answer, 0
		d.floor.Answer = func(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
			if kind == "place" && faults < 2 {
				faults++
				panic("no such field")
			}
			return answer(ctx, kind, path, asked)
		}
		d.bid("5001", 4)
		d.told(t.Context())
		for range 20 {
			time.Sleep(time.Second)
			d.m.turn("Keeping positions flat failed", func() { d.m.flatten(t.Context()) })
		}
		lines := strings.Join(d.Told("log"), "\n")
		if len(d.orders) != 1 || strings.Count(lines, "Failed to close 5001: no such field") != 2 {
			t.Errorf("sold %d times, and it says:\n%s", len(d.orders), lines)
		}
	})
}

func TestAMessageThatIsNoObjectIsDoneWith(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		for _, body := range []string{"[1]", "null", `"close_position"`, "\xff"} {
			d.m.operation(t.Context(), []byte(body))
		}
		lines := d.Told("log")
		if len(lines) < 4 || !strings.Contains(lines[len(lines)-2], `["log", "__main__", "ERROR", "Cannot decode message: it is no object"]`) || !strings.Contains(lines[len(lines)-1], "codec can't decode byte 0xff") {
			t.Errorf("it says %v", lines)
		}
	})
}
