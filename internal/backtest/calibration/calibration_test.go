package calibration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

var paris = pytime.MustZone("Europe/Paris")

// clock is a moment of the day the measure was made for: 19 October 2026.
func clock(text string) time.Time {
	at, err := time.Parse(time.DateTime, "2026-10-19 "+text)
	if err != nil {
		panic(err)
	}
	return at
}

// bid is what a bar opens and closes on.
type bid struct{ open, close float64 }

func still(price float64) bid { return bid{price, price} }

// barsFrom is a turbo's series from a moment, one of its bars after the other, its ask 0.02 € over its bid.
func barsFrom(start string, bids ...bid) *recorded.Series {
	series := &recorded.Series{}
	for i, one := range bids {
		series.Bars = append(series.Bars, recorded.Bar{
			At: clock(start).Unix() + int64(i)*recorded.Step, Open: one.open, High: max(one.open, one.close), Low: min(one.open, one.close), Close: one.close,
			AskOpen: pynum.Round(one.open+0.02, 6), AskClose: pynum.Round(one.close+0.02, 6),
		})
	}
	return series
}

// october are orders like those of 19 October 2026.
func october() *Rows {
	r := &Rows{quotes: map[string]recorded.Quote{}, around: map[string]*recorded.Series{}}
	add := func(number int, purpose, sent, accepted string, price float64, byTheTrader bool, quote recorded.Quote, around *recorded.Series) {
		one := order{
			id: fmt.Sprint(number), purpose: purpose, position: fmt.Sprint("p", number), sent: clock(sent), accepted: clock(accepted), confirmed: true,
			bought: price, sold: price, byTheTrader: byTheTrader,
		}
		r.orders = append(r.orders, one)
		r.quotes[one.id] = quote
		if around != nil {
			r.around[one.id] = around
		}
	}
	// Bought between two quotes: 5.00 asked when it left, 5.10 at Saxo's next quote; it paid 5.05.
	add(1, purchase, "12:00:02", "12:00:02.3", 5.05, false, recorded.Quote{Bid: 4.98, Ask: 5.00},
		barsFrom("11:59:50", still(4.98), still(4.98), bid{4.98, 5.08}, still(5.08), still(5.08)))
	// Sold by a signal: 5.20 bid when it left, 5.10 at the next quote; it got 5.12.
	add(2, sale, "12:05:00.5", "12:05:00.8", 5.12, true, recorded.Quote{Bid: 5.20, Ask: 5.22},
		barsFrom("12:04:50", still(5.20), still(5.20), still(5.20), bid{5.20, 5.10}, still(5.10)))
	// The monitor's stop, sent on the quote that decided it, 4.60, which Saxo had just sent: it got 4.57.
	add(3, sale, "12:20:05", "12:20:05.3", 4.57, false, recorded.Quote{Bid: 4.60, Ask: 4.62},
		barsFrom("12:19:40", still(4.80), still(4.80), bid{4.80, 4.60}, still(4.60), still(4.60)))
	// An order that waited a minute for Saxo's order limit: filled at 12:11:00, when the ask stood at 5.30.
	add(4, purchase, "12:10:00", "12:11:00.2", 5.31, false, recorded.Quote{Bid: 4.98, Ask: 5.00},
		barsFrom("12:10:50", slices.Concat([]bid{still(5.20)}, slices.Repeat([]bid{still(5.28)}, 14))...))
	// Its turbo was not recorded around its fill: measured against the quote when it left alone.
	add(5, purchase, "12:30:00", "12:30:00.3", 6.02, false, recorded.Quote{Bid: 5.98, Ask: 6.00}, nil)
	// The stop of 19 October: "hit" on a bid of 4.627 Saxo had sent before the purchase, its order a minute at Saxo, sold
	// at 5.081, where the turbo stood by then (5.083).
	add(6, sale, "12:40:07", "12:41:07", 5.081, false, recorded.Quote{Bid: 4.627, Ask: 4.636},
		barsFrom("12:40:30", still(4.627), bid{4.627, 5.083}, still(5.083), still(5.083), still(5.083), still(5.083)))
	// The monitor's sale at the day's end, by the clock: 4.90 bid since a while, 4.86 at Saxo's next quote.
	add(7, sale, "15:55:01", "15:55:01.3", 4.87, false, recorded.Quote{Bid: 4.90, Ask: 4.92},
		barsFrom("15:54:30", still(4.90), still(4.90), still(4.90), still(4.90), bid{4.90, 4.86}, still(4.86)))
	return r
}

func rounded(values []float64, digits int) []float64 {
	all := make([]float64, len(values))
	for i, one := range values {
		all[i] = pynum.Round(one, digits)
	}
	return all
}

// part is an object within one of an object's.
func part(o *pyjson.Object, name, within string) *pyjson.Object {
	return o.Get(name).(*pyjson.Object).Get(within).(*pyjson.Object)
}

func TestEachOrderIsMeasuredAgainstTheQuoteItLeftOnAndTheOneARunPricesItAt(t *testing.T) {
	found := october().Samples()
	for name, want := range map[string][]float64{
		// The turbo's move since its last quote is in it, and the minute an order waited.
		simulated.BuyLeft: {0.05, 0.31, 0.02},
		// The stop on an old bid is in it as a sale 0.454 € better than its quote: 9 % of the turbo.
		simulated.SellLeft: {0.08, 0.03, -0.454, 0.03},
		// Each a little better than Saxo's next quote, but for the order that waited: no new quote came in two minutes.
		simulated.BuyNext: {-0.05, 0.01},
		// That stop is 0.002 € under the quote of its fill, no windfall; then the sale by the clock.
		simulated.SellNext: {-0.02, 0.002, -0.01},
		// The monitor's exit sent on the quote that decided it, in euros and in percent of it.
		simulated.ExitQuote: {0.03},
		exitPercent:         {0.6522},
	} {
		if got := rounded(found[name], 4); !slices.Equal(got, want) {
			t.Errorf("%s: %v, wanted %v", name, got, want)
		}
	}
}

func TestAnExitLeftOnItsQuoteWhenSaxoHadJustSentIt(t *testing.T) {
	// A new quote inside 12:00:10-20 (4.80 to 4.60), and one the bar of 12:01:00 opens on after a silence.
	series := barsFrom("12:00:00", still(4.80), bid{4.80, 4.60}, still(4.60), still(4.60), still(4.60))
	series.Bars = append(series.Bars, barsFrom("12:01:00", still(4.70)).Bars...)
	for at, want := range map[string]bool{
		"12:00:15": true, "12:00:19.9": true, "12:00:25": true, // the quote came at the very end of its ten seconds
		"12:00:35": false, // twenty seconds on, it is a quote that stands
		"12:00:05": false,
		"12:01:03": true,
		"13:00:00": false, // no bar there: nothing says a quote had just come
	} {
		if got := quotedJustBefore(series, pytime.Timestamp(clock(at))); got != want {
			t.Errorf("at %s: %v, wanted %v", at, got, want)
		}
	}
}

func TestAFillIsPricedAtTheNextQuoteOrTheOneStanding(t *testing.T) {
	series := barsFrom("12:38:20", still(4.627), still(4.627), bid{4.627, 5.083}, still(5.083))
	for range 14 {
		series.Bars = append(series.Bars, recorded.Bar{At: series.Bars[len(series.Bars)-1].At + recorded.Step, Open: 5.083, High: 5.083, Low: 5.083, Close: 5.083, AskOpen: 5.103, AskClose: 5.103})
	}
	for at, want := range map[string]recorded.Quote{
		"12:38:37": {Bid: 5.083, Ask: 5.103}, // on the bar of 12:38:40, whose quote is the next one
		"12:38:51": {Bid: 5.083, Ask: 5.103}, // no other within two minutes
	} {
		if got, there := atTheFill(series, pytime.Timestamp(clock(at))); !there || got != want {
			t.Errorf("at %s: %v, %v, wanted %v", at, got, there, want)
		}
	}
	if got, there := atTheFill(series, pytime.Timestamp(clock("07:00:00"))); there {
		t.Errorf("no bar was there, and it is priced at %v", got)
	}
}

func TestARunsSlippageIsSuggestedFromWhatOrdersPaidBeyondItsOwnPrice(t *testing.T) {
	few := october()
	found := few.Measure(paris)
	if got, want := said(part(found, "slippage_at_fill", "buy")), `{"count":2,"median":-0.02,"p90":0.01,"median_ticks":-2.0}`; got != want {
		t.Errorf("two purchases: %s, wanted %s", got, want)
	}
	if got, want := said(found.Get("suggested")), "{}"; got != want {
		t.Errorf("too few orders suggest %s", got)
	}
	// Ten times those orders.
	many := &Rows{orders: slices.Repeat(few.orders, 10), quotes: few.quotes, around: few.around}
	found = many.Measure(paris)
	if got, want := said(part(found, "slippage", "all").Get("median")), "0.03"; got != want {
		t.Errorf("against the quote standing when they left: %s, wanted %s", got, want)
	}
	if got, want := said(part(found, "slippage_at_fill", "orders")), `{"count":50,"median":-0.01,"p90":0.01,"median_ticks":-1.0}`; got != want {
		t.Errorf("against the quote they are priced at: %s, wanted %s", got, want)
	}
	// Nothing to add to the quote a run prices them at, not the 0.03 of the other measure.
	if got, want := said(found.Get("suggested")), `{"order_seconds":0.3,"slippage":0.0,"exit_slippage_percent":0.65}`; got != want {
		t.Errorf("suggested %s, wanted %s", got, want)
	}
}

func TestASignalThatBoughtWasDecidedWhenItsOrderLeftNotWhenSaxoFilledIt(t *testing.T) {
	came := clock("12:00:00")
	r := &Rows{
		// Journaled once the purchase was filled, 62 s after its signal; its order left 2 s after it.
		signals: []signal{{at: came, received: came, decided: came.Add(62 * time.Second), position: "p1"}, {at: came, received: came, decided: came.Add(3 * time.Second)}},
		orders:  []order{{id: "1", purpose: purchase, position: "p1", sent: came.Add(2 * time.Second), accepted: came.Add(62 * time.Second), confirmed: true}},
	}
	if got, want := r.Samples()[signalDelay], []float64{2, 3}; !slices.Equal(got, want) {
		t.Errorf("decided after %v seconds, wanted %v", got, want)
	}
	// Its minute was Saxo's order limit, which WATA no longer waits for (v0.48.0).
	if got, want := said(r.Measure(paris).Get("order_seconds")), `{"count":0,"median":null,"p90":null,"left_out":1,"left_out_over":30.0}`; got != want {
		t.Errorf("the order took %s, wanted %s", got, want)
	}
}

func TestRefusalsAreCountedByTheirHourAndByWhatSaxoSaid(t *testing.T) {
	// Paris had 02:30 twice on 25 October 2026.
	twice := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)
	r := &Rows{requests: []request{
		{at: twice, refused: true, code: "NotOwned"}, {at: twice.Add(time.Hour)}, {at: twice.Add(time.Hour), refused: true, code: "InsufficientFunds"},
		{at: twice.Add(12 * time.Hour), refused: true, code: "Unknown"}, {at: twice.Add(12 * time.Hour), refused: true, code: "Unknown"}, {refused: true, code: "Lost"},
	}}
	// What was refused most first, then as they came.
	want := `{"share_percent":66.7,"by_hour":[{"hour":2,"requests":3,"refused":2},{"hour":13,"requests":2,"refused":2}],"codes":{"Unknown":2,"NotOwned":1,"InsufficientFunds":1}}`
	if got := said(r.Measure(paris).Get("refusals")); got != want {
		t.Errorf("counted as %s, wanted %s", got, want)
	}
}

// refusing is a database that answers so many questions, then no more.
type refusing struct{ answers int }

var errGone = errors.New("the database is gone")

func (r *refusing) Objects(context.Context, string, ...any) ([]*pyjson.Object, error) {
	if r.answers--; r.answers < 0 {
		return nil, errGone
	}
	return nil, nil
}

func TestADatabaseThatStopsAnsweringIsAskedNothingMore(t *testing.T) {
	database := &refusing{answers: 1}
	if rows, err := Read(t.Context(), database, time.Time{}, time.Time{}); rows != nil || !errors.Is(err, errGone) {
		t.Errorf("read %v, %v", rows, err)
	}
	if database.answers != -1 {
		t.Errorf("asked %d questions more", -1-database.answers)
	}
}
