package trader

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// made is what the rows say of the day's start.
type made struct {
	profit float64
	before *float64
	wrong  error
}

func (m *made) ProfitToday(context.Context) (float64, error) { return m.profit, m.wrong }
func (m *made) BalanceBefore(context.Context, pytime.Date) (*float64, error) {
	return m.before, m.wrong
}

func losing(rows *made, last *broker.Worth) *dayLoss {
	return &dayLoss{
		rule: rules.DayLimit{On: true, MaxLoss: pynum.Whole(-14), StopLoss: pynum.Whole(-8), Overshoot: 2},
		rows: rows, last: func() broker.Worth { return *last }, log: slog.New(slog.DiscardHandler),
	}
}

func TestTheDaysStartIsWorkedOutBetweenTwoSignals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows, last := &made{}, &broker.Worth{}
		day := losing(rows, last)
		nothing, held := func() bool { return true }, func() bool { return false }
		look := func(cash float64, flat func() bool) {
			t.Helper()
			if err := day.look(t.Context(), cash, flat); err != nil {
				t.Error(err)
			}
		}
		left := func(when string, cash, want float64) {
			t.Helper()
			got, err := day.left(t.Context(), cash)
			if err != nil || pynum.Round(*got, 6) != want {
				t.Errorf("%s: %v may still go (%v), not %v", when, got, err, want)
			}
		}

		if _, err := day.left(t.Context(), 1000); err == nil || broker.Kind(err) != noStartKind {
			t.Errorf("an order is sized though the day's start is not known: %v", err)
		}
		rows.wrong = errors.New("no database")
		if _, err := day.left(t.Context(), 1000); err == nil || !strings.Contains(err.Error(), "no database") {
			t.Errorf("an order is sized though the day's start cannot be read: %v", err)
		}
		rows.wrong, rows.before = nil, new(1000.0)
		left("restarted with a position held", 900, 40)
		look(905, held)
		left("a balance read with something held says nothing of the start", 905, 45)

		rows.profit = -95
		look(805, nothing) // 100 went out of the account since yesterday
		left("the day's own start is worked out", 805, 805-0.86*900)
		look(790, nothing) // 15 went that no row explains
		left("the highest of the day counts", 790, 790-0.86*900)

		interrupted := 0
		look(5000, func() bool { interrupted++; return interrupted == 1 })
		left("a balance read as a signal came is not kept", 790, 790-0.86*900)

		time.Sleep(24 * time.Hour)
		rows.profit = 0
		look(790, nothing)
		left("another day has its own", 790, 790*0.14)
	})
}

func TestWithCashKeptAsideTheWholeAccountCounts(t *testing.T) {
	last := &broker.Worth{Value: 1000, At: time.Now()}
	day := losing(&made{before: new(1000.0)}, last)
	day.all = true
	if got, err := day.left(t.Context(), 200); err != nil || pynum.Round(*got, 6) != 140 {
		t.Errorf("%v may still go: %v", got, err)
	}
	day.rule.On = false
	if got, err := day.left(t.Context(), 200); err != nil || got != nil {
		t.Errorf("an order is held to %v though its size is not (%v)", got, err)
	}
}

// entering has the trader go through an entry after a day that made so much, what is held being sold first.
func entering(t *testing.T, x *venue, profit float64, before any, position *pyjson.Object) (journal, said string, figures *pyjson.Object) {
	t.Helper()
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(turningDay.Add(turned * time.Second)))
		var managed []any
		play := x.play()
		if position != nil {
			managed = append(managed, position)
			play = x.play(managed...)
		}
		x.floor = newFloor(t, play.Set("made", profit).Set("before", before), &pyjson.Object{})
		x.Answer = x.answer
		trader, _ := over(t, x.floor, x, folder)
		trader.buyer.turbos = x
		if position == nil {
			trader.readyOnce(t.Context())
		}
		if err := trader.handle(t.Context(), signalled(string(x.direction))); err != nil {
			t.Error(err)
		}
		trader.finish()
		trader.readyOnce(t.Context())
		figures, _ = trader.watch.figures().Get("day_limit").(*pyjson.Object)
		journal, said = strings.Join(x.Told("journal"), "\n"), strings.Join(x.Told("said"), "\n")
	})
	return journal, said, figures
}

func TestAnOrderAfterALossIsSmallerAndSaysSo(t *testing.T) {
	// The trader starts in the middle of a day that lost 200 of 1,000: with 60 % the day's most, 400 may still go, and a turbo at
	// 5.05 is counted to lose 57 % of it.
	x := &venue{turning: &turning{direction: turbo.Long, limit: -60}, cash: 800}
	journal, said, figures := entering(t, x, -200, nil, nil)
	if len(x.ordered) != 1 || x.ordered[0] != 138 {
		t.Fatalf("ordered %v: %s", x.ordered, journal)
	}
	const smaller = "Held to the day's limit: 138 turbos in the place of 157, 400.00 more may be lost today"
	if !strings.Contains(said, smaller) {
		t.Errorf("the message does not say that the order is smaller: %s", said)
	}
	if figures == nil || figures.Get("next_order_percent") == nil {
		t.Errorf("the heartbeat says %v", figures)
	}
}

func TestASaleNotWrittenYetCountsInTheNextOrder(t *testing.T) {
	// 100 long bought at 7 are sold at 5: the 200 lost are in the cash, and no row has them yet as the order is sized.
	x := &venue{turning: &turning{held: turbo.Long, direction: turbo.Short, limit: -60}, cash: 300}
	x.opens(turbo.Long, 100)
	journal, _, _ := entering(t, x, 0, 1000.0, pyjson.Obj("position_id", "1", "action", "long"))
	if len(x.ordered) != 1 || x.ordered[0] != 115 { // 400 / (6.05 × 0.57), and not the 600 of a day that lost nothing
		t.Errorf("ordered %v: %s", x.ordered, journal)
	}
}

func TestNothingIsBoughtWithoutRoomNorWithoutTheDaysStart(t *testing.T) {
	for name, c := range map[string]struct {
		profit float64
		before any
		held   bool
		said   string
	}{
		"no room":  {profit: -200, said: "DayLimitReached: No room left under the day's limit (-20.0%): 0.00 more may be lost today"},
		"no start": {held: true, said: "DayLimitUnknown: What the account was worth as the day began is not known"},
	} {
		x := &venue{turning: &turning{direction: turbo.Short, limit: -20}, cash: 800}
		var position *pyjson.Object
		if c.held {
			x.turning.held = turbo.Long
			x.opens(turbo.Long, 10)
			position = pyjson.Obj("position_id", "1", "action", "long")
		}
		journal, said, _ := entering(t, x, c.profit, c.before, position)
		if len(x.ordered) != 0 {
			t.Errorf("%s: ordered %v", name, x.ordered)
		}
		_, words, _ := strings.Cut(c.said, ": ")
		if !strings.Contains(journal, `"failed"`) || !strings.Contains(journal, c.said) || !strings.Contains(said, words) {
			t.Errorf("%s: journaled %s\nsaid %s", name, journal, said)
		}
		if c.held && x.sold != "10 long" {
			t.Errorf("%s: sold %q: what is held the other way is sold all the same", name, x.sold)
		}
	}
}
