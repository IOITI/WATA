package monitor

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func said(d *desk, words string) (times int) {
	for _, one := range d.Told("said") {
		if strings.Contains(one, words) {
			times++
		}
	}
	return times
}

// The stream's last list still holds what a look at Saxo sold.
func TestAPositionSoldWhileTheStreamIsSilentIsNotSoldAgain(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		d.bid("5001", 4)
		for second := range 90 {
			time.Sleep(time.Second)
			d.locked(func() { d.m.flatten(t.Context()) })
			if second%5 == 0 {
				d.locked(func() { d.m.watchStream(t.Context()) })
			}
		}
		if len(d.ordered()) != 1 {
			t.Errorf("it is sold %d times", len(d.ordered()))
		}
	})
}

func TestAPositionTheStreamNeverToldOfIsJudgedAllTheSame(t *testing.T) {
	for name, before := range map[string]func(d *desk){
		"the stream told nothing at all": func(*desk) {},
		"it told that nothing was held":  func(d *desk) { d.m.positionsTold(t.Context(), nil) },
	} {
		led(t, 1, `[]`, func(t *testing.T, d *desk) {
			before(d)
			time.Sleep(time.Hour) // nothing changed, which says nothing of a stream that is well
			d.bid("5001", 4)
			for range 7 {
				d.locked(func() { d.m.watchStream(t.Context()) })
				time.Sleep(5 * time.Second)
			}
			if len(d.ordered()) != 1 || said(d, "has brought nothing") != 0 {
				t.Errorf("%s: under its stop for 35 s, it has %d orders, and this is said: %v", name, len(d.ordered()), d.Told("said"))
			}
		})
	}
}

// bought are the purchases whose answer never came, beside what a desk has.
type bought struct {
	*desk
	sent    []postgres.Unanswered
	refuses map[string]bool // the positions whose row is refused
}

func (b *bought) UnansweredPurchases(_ context.Context, since time.Time) ([]postgres.Unanswered, error) {
	return slices.DeleteFunc(slices.Clone(b.sent), func(one postgres.Unanswered) bool { return one.RequestedAt.Before(since) }), nil
}

func (b *bought) RecordPosition(ctx context.Context, p postgres.Position) error {
	if b.refuses[p.ID] {
		return errors.New("no such column")
	}
	return b.desk.RecordPosition(ctx, p)
}

// reconciled sets the rows against Saxo for some minutes, as the monitor does.
func reconciled(t *testing.T, d *desk, minutes int) {
	for range minutes * 2 {
		d.locked(func() { d.m.reconcile(t.Context()) })
		time.Sleep(30 * time.Second)
		d.m.sales.Wait(time.Minute)
	}
}

func unrecorded(d *desk, ours bool) {
	for _, one := range d.positions {
		one.List("row")[0], one.List("row")[2] = nil, ours
	}
}

func TestAPurchaseWithoutAnAnswerIsFoundByItsPosition(t *testing.T) {
	opened := time.Date(2026, 11, 18, 13, 10, 0, 0, time.UTC)
	sent := func(id string, uic int, amount float64, before time.Duration) postgres.Unanswered {
		return postgres.Unanswered{ID: id, Purchase: postgres.Purchase{Direction: "long", RequestedAt: opened.Add(-before)}, UIC: uic, Amount: amount}
	}
	for name, is := range map[string]struct {
		held           int
		sent           []postgres.Unanswered
		taken, foreign int
	}{
		"it left just before":              {1, []postgres.Unanswered{sent("a", 5001, 3, time.Second)}, 1, 0},
		"it is filled in part":             {1, []postgres.Unanswered{sent("a", 5001, 7, 2*time.Minute)}, 1, 0},
		"it left after, by Saxo's clock":   {1, []postgres.Unanswered{sent("a", 5001, 3, -2*time.Second)}, 1, 0},
		"it is of another turbo":           {1, []postgres.Unanswered{sent("a", 5002, 3, time.Second)}, 0, 1},
		"it asked for fewer":               {1, []postgres.Unanswered{sent("a", 5001, 2, time.Second)}, 0, 1},
		"it left long before":              {1, []postgres.Unanswered{sent("a", 5001, 3, time.Hour)}, 0, 1},
		"it left once the position was in": {1, []postgres.Unanswered{sent("a", 5001, 3, -time.Minute)}, 0, 1},
		"there is none":                    {1, nil, 0, 1},
	} {
		led(t, is.held, `[]`, func(t *testing.T, d *desk) {
			unrecorded(d, false)
			d.m.rows = &bought{desk: d, sent: is.sent}
			reconciled(t, d, 5)
			if taken, foreign := len(d.Told("position")), said(d, "was not bought by WATA"); taken != is.taken || foreign != is.foreign {
				t.Errorf("%s: %d rows made, and left alone %d times", name, taken, foreign)
			}
		})
	}
	led(t, 2, `[]`, func(t *testing.T, d *desk) { // two of one turbo, and one purchase
		unrecorded(d, false)
		d.positions[1].In("one").In("PositionBase").Set("Uic", 5001)
		d.m.rows = &bought{desk: d, sent: []postgres.Unanswered{sent("a", 5001, 3, time.Second)}}
		reconciled(t, d, 5)
		if taken, foreign := len(d.Told("position")), said(d, "was not bought by WATA"); taken != 1 || foreign != 1 {
			t.Errorf("one purchase gave %d positions, and %d are left alone", taken, foreign)
		}
	})
}

// The row of a purchase may come late, after the database was lost: by then its position was said not to be WATA's.
func TestAPositionIsTakenBackOnceItsPurchaseIsKnown(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		unrecorded(d, false)
		reconciled(t, d, 5)
		if len(d.Told("position")) != 0 || said(d, "was not bought by WATA") != 1 {
			t.Fatalf("before its purchase is known: %v", d.Told("said"))
		}
		d.positions[0].List("row")[2] = true
		reconciled(t, d, 5)
		if len(d.Told("position")) != 1 || said(d, "WATA manages it again") != 1 || said(d, "was not bought by WATA") != 1 {
			t.Errorf("once it is: %v", d.Told("said"))
		}
	})
}

func TestEachPositionLostIsTakenBackWhateverBecomesOfTheOthers(t *testing.T) {
	led(t, 3, `[]`, func(t *testing.T, d *desk) {
		unrecorded(d, true)
		d.positions[1].In("one").In("PositionBase").Set("SourceOrderId", "7001") // two of one order
		d.m.rows = &bought{desk: d, refuses: map[string]bool{"5001": true}}
		for range 4 {
			d.locked(func() { d.m.reconcile(t.Context()) })
			time.Sleep(25 * time.Second)
		}
		if made := strings.Join(d.Told("position"), "\n"); len(d.Told("position")) != 2 || !strings.Contains(made, "5002") || !strings.Contains(made, "5003") {
			t.Errorf("one row is refused, and these are made: %s", made)
		}
	})
}

// The end of a position sold elsewhere, whose row the tables refuse twice.
func TestAnEndThatCannotBeWrittenIsSaidOnce(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		d.bid("5001", 4)
		d.leaves("5001")
		refusing := &refusingEnds{desk: d, times: 2}
		d.m.rows = refusing
		reconciled(t, d, 3)
		if losses, ends := len(d.Told("loss")), said(d, "SYNC CLOSE"); losses != 1 || ends != 1 || refusing.times != 0 {
			t.Errorf("its loss is noted %d times and its end said %d times", losses, ends)
		}
		if len(d.Told("closure")) != 1 {
			t.Errorf("its row is closed %d times", len(d.Told("closure")))
		}
	})
}

type refusingEnds struct {
	*desk
	times int
}

func (r *refusingEnds) RecordClosure(ctx context.Context, id string, c postgres.Closure) error {
	if r.times > 0 {
		r.times--
		return errors.New("no table")
	}
	return r.desk.RecordClosure(ctx, id, c)
}

// slowDay is a table whose sum of the day comes too late.
type slowDay struct{ *desk }

func (slowDay) PercentToday(ctx context.Context) (float64, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

func TestADaysResultThatIsLateMakesNoPositionLate(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.m.rows = slowDay{d}
		d.locked(func() {
			from := time.Now()
			held, today, err := d.m.readManaged(t.Context())
			if len(held) != 1 || today != nil || err != nil {
				t.Errorf("it gives %v, %v, %v", held, today, err)
			}
			if _, _, err := d.m.readManaged(t.Context()); err != nil || time.Since(from) != tablesWithin {
				t.Errorf("two readings take %s (%v)", time.Since(from), err)
			}
		})
	})
}

func TestWhatIsStillToBeSoldIsLeftToTheNextStart(t *testing.T) {
	led(t, 3, `[]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		d.refuses = 2
		d.m.operation(t.Context(), d.closes("5001")) // asked by the admin
		d.m.operation(t.Context(), pyjson.MustMarshal(pyjson.Obj("action", "close_position", "position_id", "5002",
			"requested_at", time.Now().UTC().Format(time.RFC3339), "reason", "Explicit Close (All)"), pyjson.Style{}))
		d.m.operation(t.Context(), d.closes("5003")) // sold
		time.Sleep(8 * time.Second)
		if len(d.ordered()) != 3 {
			t.Fatalf("the orders are %v", d.ordered())
		}
		d.m.stop(time.Second)
		var left [][]byte
		d.m.finish(func(_ context.Context, message []byte) error {
			left = append(left, message)
			return nil
		})
		if len(left) != 2 || strings.Contains(string(left[0]), "reason") || !strings.Contains(string(left[1]), `"reason": "Explicit Close (All)"`) {
			t.Fatalf("it leaves %q", left)
		}
		d.m = over(t, d.floor, d, t.TempDir()) // the next start, some seconds later
		time.Sleep(20 * time.Second)
		for _, message := range left {
			d.m.operation(t.Context(), message)
		}
		if all := d.ordered(); len(all) != 5 || !slices.Contains(all[3:], "5001") || !slices.Contains(all[3:], "5002") {
			t.Errorf("the orders are then %v", all)
		}
	})
}

// shared is what the services share: the trader has the position the first times it is asked for.
type shared struct{ times, given atomic.Int64 }

func (s *shared) Take(context.Context, string) bool { return s.times.Add(-1) < 0 }
func (s *shared) Give(string)                       { s.given.Add(1) }

func TestAPositionTheTraderIsSellingIsLeftToIt(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		between := &shared{}
		between.times.Store(2)
		d.m.sales.Between = between
		answer, looks := d.floor.Answer, atomic.Int64{}
		d.floor.Answer = func(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
			if kind == "orders" {
				looks.Add(1)
			}
			return answer(ctx, kind, path, asked)
		}
		d.bid("5001", 4)
		d.told(t.Context())
		for range 3 {
			if len(d.ordered()) != 0 || len(d.Told("said")) != 0 {
				t.Fatalf("while the trader sells it: %v, and %v", d.ordered(), d.Told("said"))
			}
			time.Sleep(time.Second)
			d.locked(func() { d.m.flatten(t.Context()) })
		}
		time.Sleep(time.Second)
		d.locked(func() { d.m.flatten(t.Context()) })
		time.Sleep(10 * time.Second)
		if len(d.ordered()) != 1 || between.given.Load() != 3 {
			t.Errorf("once it is still there: %d orders, given back %d times", len(d.ordered()), between.given.Load())
		}
		if looks.Load() != 2 { // the trader's sale may be at work: none is sent beside it
			t.Errorf("Saxo is asked %d times for the orders at work", looks.Load())
		}
	})
}

// What a look at Saxo gives stands for the list of a stream that never told one: the day's close is not missed for it.
func TestAPositionTheStreamNeverToldOfIsSoldAtTheDaysClose(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		time.Sleep(time.Until(time.Date(2026, 11, 18, 20, 50, 0, 0, time.UTC))) // 21:50 in Paris, whose close is at 21:55
		for second := range 480 {
			time.Sleep(time.Second)
			d.locked(func() { d.m.flatten(t.Context()) })
			if second%5 == 0 {
				d.locked(func() { d.m.watchStream(t.Context()) })
			}
		}
		if len(d.ordered()) != 1 || said(d, "was still open after the day's close") != 1 {
			t.Errorf("it has %d orders, and this is said: %v", len(d.ordered()), d.Told("said"))
		}
	})
}

// stillOpen are rows that nothing closes.
type stillOpen struct {
	*desk
	open []postgres.OpenPosition
}

func (s stillOpen) OpenPositions(context.Context) ([]postgres.OpenPosition, error) {
	return s.open, nil
}

// A position that is sold is held no more, though its row is still open: a silent stream is no alarm for it.
func TestAPositionSoldAndNotYetWrittenAsksForNoCheckOfASilentStream(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		open, err := d.OpenPositions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		d.m.rows = stillOpen{d, open}
		d.told(t.Context())
		d.bid("5001", 4)
		for range 120 {
			d.locked(func() { d.m.flatten(t.Context()); d.m.watchStream(t.Context()) })
			time.Sleep(time.Second)
		}
		d.m.silentSince, d.m.silenceSaid = 0, false
		for range 7 {
			d.locked(func() { d.m.watchStream(t.Context()) })
			time.Sleep(5 * time.Second)
		}
		if len(d.ordered()) != 1 || !d.m.sales.Ended("5001") || d.m.silentSince != 0 || said(d, "has brought nothing") != 0 {
			t.Errorf("the silence is counted since %v, and this is said: %v", d.m.silentSince, d.Told("said"))
		}
	})
}
