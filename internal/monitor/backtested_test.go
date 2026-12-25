package monitor

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	backtest "github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

// The position monitor and the backtests share what sells a position (internal/rules, internal/turbo), and each judges it by
// itself: the monitor at each quote that Saxo's stream tells and at each second between two, a backtest at each ten seconds
// recorded. Held through the same quotes, a position must be sold in the same ten seconds for the same reason, whose words say
// the threshold, the result, and the estimate it was judged on.
func TestABacktestSellsForTheMonitorsReason(t *testing.T) {
	sales := map[string]int{}
	for seed := range uint64(24) {
		w := afternoonOf(seed)
		c := brokertest.Configured(t, w.play(0), t.TempDir())
		s := backtest.Live(pyjson.Obj("trade", c.Section("trade")), new(1000.0))
		fills, err := simulated.FillsFor(&s, &s, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		account, err := simulated.NewAccount(&s, fills)
		if err != nil {
			t.Fatal(err)
		}
		account.Trade(w.day(), w.signals)
		for _, trade := range account.Trades {
			exit := &trade.Exit
			until, _, err := pytime.Parse(exit.FilledAt)
			if err != nil {
				t.Fatal(err)
			}
			at, why := w.watched(t, trade, until)
			if !strings.HasPrefix(exit.Reason, "Performance (") { // sold for a signal, or left at the end of the day
				if why != "" && at.Before(until) {
					t.Errorf("day %d: the monitor sells at %s for %q what the backtest holds until %s", seed, at.Format(time.TimeOnly), why, exit.FilledAt)
				}
				continue
			}
			sales[exit.Kind]++
			if strings.Contains(exit.Reason, "between quotes") {
				sales[exit.Kind+" between quotes"]++
			}
			if why != exit.Reason || until.Sub(at).Abs() >= recorded.Step*time.Second {
				t.Errorf("day %d: the monitor sells at %s for %q, the backtest at %s for %q", seed, at.Format(time.TimeOnly), why, exit.FilledAt, exit.Reason)
			}
		}
	}
	for _, kind := range []string{"stop_loss", "take_profit", "trailing", "day_target"} {
		if sales[kind+" between quotes"] < 3 || sales[kind]-sales[kind+" between quotes"] < 3 {
			t.Errorf("too few sales of the kind %q for this test to say anything: %v", kind, sales)
		}
	}
	if sales[simulated.FlatBeforeRelease] < 3 {
		t.Errorf("too few sales before a release for this test to say anything: %v", sales)
	}
	t.Log(sales)
}

// afternoon is the one of 14 October 2026, on which the CPI came out: an index that goes up and down, a turbo each way that
// Saxo quotes now and then, and signals.
type afternoon struct {
	index   []float64                     // its level through each ten seconds
	bids    map[turbo.Direction][]float64 // the bid standing at the end of each
	signals []simulated.Event

	between, waits, trails bool
	stop, profit, target   float64
}

const afternoonSteps = 900 // of ten seconds

var (
	afternoonBegins = time.Date(2026, 10, 14, 11, 0, 0, 0, time.UTC).Unix()
	levels          = map[turbo.Direction]float64{turbo.Long: 28_000, turbo.Short: 30_000}
)

func afternoonOf(seed uint64) *afternoon {
	draw := rand.New(rand.NewPCG(seed, 0))
	w := &afternoon{
		bids: map[turbo.Direction][]float64{},
		// Where positions are judged between Saxo's quotes, they wait for a fresh one, as WATA's do. Without it the two would
		// differ by a hair: the monitor would learn how a turbo follows its index from the bid that stood at the purchase too.
		between: seed%4 > 1, waits: seed%4 > 0, trails: draw.IntN(2) == 0,
		stop: -6 - float64(draw.IntN(10)), profit: 8 + float64(draw.IntN(10)), target: []float64{3, 50}[draw.IntN(2)],
	}
	level := 29_000.0
	for step := range afternoonSteps {
		level += pynum.Round(draw.NormFloat64()*12, 1)
		w.index = append(w.index, level)
		for _, direction := range turbo.Directions {
			bid := pynum.Round(math.Abs(level-levels[direction])*0.0086*(1+0.002*draw.NormFloat64()), 2)
			if step > 0 && draw.Float64() > 0.35 {
				bid = w.bids[direction][step-1]
			}
			w.bids[direction] = append(w.bids[direction], bid)
		}
		if step%60 == 30 {
			came := float64(afternoonBegins+int64(step)*recorded.Step) + pynum.Round(draw.Float64()*10, 1)
			w.signals = append(w.signals, simulated.Event{
				ID: len(w.signals) + 1, Source: simulated.FromPine, Action: string(turbo.Directions[draw.IntN(2)]), ArrivedAt: came, AlertAt: came,
				Indice: "us100", Detail: &pyjson.Object{},
			})
		}
	}
	return w
}

// day is what the price recorder and the feed keep of it: a quote comes in the middle of its ten seconds.
func (w *afternoon) day() *recorded.Day {
	var turbos []*recorded.Series
	for _, direction := range turbo.Directions {
		bids := w.bids[direction]
		one := &recorded.Series{Turbo: recorded.Turbo{UIC: new(int64(5001)), AssetType: "WarrantKnockOut", Level: levels[direction], Direction: direction}}
		for step, bid := range bids {
			before := bids[max(step-1, 0)]
			one.Bars = append(one.Bars, recorded.Bar{
				At: afternoonBegins + int64(step)*recorded.Step, Open: before, High: max(before, bid), Low: min(before, bid), Close: bid,
				AskOpen: before + 0.02, AskClose: bid + 0.02,
			})
		}
		turbos = append(turbos, one)
	}
	midnight := time.Date(2026, 10, 14, 0, 0, 0, 0, pytime.MustZone("Europe/Paris")).Unix()
	day := recorded.NewDay(pytime.DateOf(time.Unix(afternoonBegins, 0).UTC()), midnight, midnight+24*3600, "us100", turbos, nil)
	day.Index = &recorded.Index{}
	for step, level := range w.index {
		day.Index.Add(afternoonBegins+int64(step)*recorded.Step, recorded.IndexBar{Open: level, High: level, Low: level, Close: level})
	}
	return day
}

// play is its configuration, with the day's result so far and the positions held.
func (w *afternoon) play(today float64, held ...any) *pyjson.Object {
	return pyjson.Obj("positions", held, "today", today,
		"rules", pyjson.Obj(
			"day_trading", pyjson.Obj("percent_profit_wanted_per_days", w.target, "max_day_loss_percent", -90.0,
				"dont_enter_trade_if_day_profit_is_more_than", 40.0, "close_position_time", "21:55"),
			"allowed_indices", pyjson.Obj("indice_ids", pyjson.Obj("us100", "1909050")),
			"market_hours", pyjson.Obj("risky_trading_start_hour", 21, "risky_trading_start_minute", 54),
			"macro_news", pyjson.Obj("flatten_minutes_before", 10)),
		"set", pyjson.Obj(
			"trade.config.capital_feed", pyjson.Obj("enabled", true),
			"trade.config.position_management", pyjson.Obj("index_between_quotes", w.between, "wait_for_fresh_quote", w.waits,
				"performance_thresholds", pyjson.Obj("stoploss_percent", w.stop, "max_profit_percent", w.profit,
					"trailing_stop", pyjson.Obj("enabled", w.trails, "activation_percent", 4, "drawdown_percent", 3)))))
}

// watched has the monitor hold what a trade bought, and says when and why it sells it: "" when it has not ten seconds after
// the backtest's own sale.
func (w *afternoon) watched(t *testing.T, trade *simulated.Trade, until time.Time) (at time.Time, why string) {
	folder, direction, level := t.TempDir(), trade.Direction, levels[trade.Direction]
	synctest.Test(t, func(t *testing.T) {
		held := pyjson.Obj("best", 0.0, "row", []any{0, string(direction), true}, "one", pyjson.Obj(
			"PositionId", "5001", "PositionBase", pyjson.Obj("Amount", trade.Units, "Uic", 5001, "AssetType", "WarrantKnockOut",
				"OpenPrice", trade.Entry.Price, "CanBeClosed", true, "Status", "Open", "SourceOrderId", "7001",
				"ExecutionTimeOpen", pytime.FromTimestamp(trade.Entry.OpenedAt, time.UTC).Format("2006-01-02T15:04:05.000000Z")),
			"DisplayAndFormat", pyjson.Obj("Description", fmt.Sprintf("US Tech 100 Turbo %s%s %.0f SG", strings.ToUpper(string(direction[:1])), direction[1:], level))))
		first := (recorded.Boundary(trade.Entry.OpenedAt) - afternoonBegins) / recorded.Step
		time.Sleep(time.Until(time.Unix(afternoonBegins+first*recorded.Step, 0)))
		d, bids := deskOf(t, w.play(trade.DayBefore, held), folder), w.bids[direction]
		for step := first; step < afternoonSteps && !time.Now().After(until.Add(recorded.Step*time.Second)); step++ {
			before := bids[max(step-1, 0)]
			for second := range recorded.Step {
				if d.m.index != nil {
					d.m.index.take(pyjson.MustMarshal(pyjson.Obj("type", "quote", "ref", "capital/US100", "rx", time.Now().UnixMilli(),
						"bid", w.index[step]-0.5, "ask", w.index[step]+0.5), pyjson.Style{}))
				}
				// Saxo's stream tells of the position as it is bought, with the bid that stood then, and at each new quote.
				switch {
				case step == first && second == 0:
					d.bid("5001", before)
					d.told(t.Context())
				case second == recorded.Step/2 && bids[step] != before:
					d.bid("5001", bids[step])
					d.told(t.Context())
				}
				d.locked(func() { d.m.flatten(t.Context()) })
				if len(d.ordered()) > 0 {
					at = time.Now()
					d.m.sales.Wait(time.Minute)
					d.m.records.Wait()
					why = d.reasons["5001"]
					return
				}
				time.Sleep(time.Second)
			}
		}
		at = time.Now()
	})
	return at.UTC(), why
}
