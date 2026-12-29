package barsizes

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/admin/assumed"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rules"
)

func dayNamed(i int) string { return fmt.Sprintf("2026-11-%02d", i+1) }

// member is a finished run of a size: what each of its days made, one trade a day.
func member(size pine.Bars, percents ...float64) *Member {
	of := &Member{Bars: size, Done: true, Run: pyjson.Obj("id", "run "+size.Label(), "headline", pyjson.Obj("total_percent", rules.Compounded(percents)))}
	for i, percent := range percents {
		of.Days = append(of.Days, pyjson.Obj("day", dayNamed(i), "status", "tested", "day_percent", percent, "strategy_bars", int64(100)))
		of.Trades = append(of.Trades, trade(dayNamed(i)+"T10:00:00Z", "long", percent))
		of.Signals = append(of.Signals, pyjson.Obj("action", "long", "fate", "executed"), pyjson.Obj("action", "close-position", "fate", "closed"))
	}
	return of
}

func trade(at, direction string, percent float64) *pyjson.Object {
	return pyjson.Obj("direction", direction, "performance_percent", percent, "units", int64(10), "commission", 1.0,
		"entry", pyjson.Obj("filled_at", at, "ask", 10.0, "bid", 9.9, "selected_ask", 9.95, "price", 10.0))
}

// The size is chosen on the first 70 % of the days, and the later ones say what it made of days that chose nothing.
func TestTheBestSizeIsChosenOnTheEarlierDays(t *testing.T) {
	members := []*Member{
		member(rangeOf(60), 1, 1, 1, 1, 1, 1, 1, -2, -2, -2),
		member(rangeOf(30), 0, 0, 0, 0, 0, 0, 0, 5, 5, 5),
		member(rangeOf(90), 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0, 0, 0),
	}
	found := Compared(members, 0, nil)
	if found.Get("held_out_from") != dayNamed(7) || found.Get("held_out_days") != 3 || found.Get("days") != 10 {
		t.Fatalf("%v", found)
	}
	choices := found.Objects("choices")
	if len(choices) != 1 {
		t.Fatalf("%v", choices)
	}
	choice := choices[0]
	if choice.Get("best") != "R60" {
		t.Errorf("R30 made its money on the days held out, and %v is the best of the earlier ones", choice.Get("best"))
	}
	if later := number(choice.Get("best_later")); later >= 0 || choice.Get("later_place") != 3 {
		t.Errorf("it made %v on the later days, place %v of three", later, choice.Get("later_place"))
	}
	// 7.21 % between 0 and 3.55 %: more than twice the middle of its neighbours.
	if choice.Get("knife_edge") != true || choice.Get("of") != 3 {
		t.Errorf("%v", choice)
	}
}

// A range is no step from a length of time: neither is the other's neighbour, nor chosen against it.
func TestRangesAndLengthsOfTimeAreNeverSetSideBySide(t *testing.T) {
	members := []*Member{
		member(rangeOf(60), 1, 1, 1, 1), member(timeOf("1"), 9, 9, 9, 9), member(rangeOf(30), 0.9, 0.9, 0.9, 0.9),
	}
	choices := Compared(members, 0, nil).Objects("choices")
	if len(choices) != 1 || choices[0].Get("bars") != pine.RangeBars || choices[0].Get("of") != 2 || choices[0].Get("best") != "R60" {
		t.Errorf("%v", choices)
	}
}

// Days that one of them has not tested are left out for all.
func TestOnlyTheDaysThatAllTestedAreCompared(t *testing.T) {
	one, other := member(rangeOf(60), 1, 1, 1, 50), member(rangeOf(30), 2, 2, 2, 2)
	other.Days[3].Set("status", "no_data")
	found := Compared([]*Member{one, other}, 0, nil)
	if found.Get("days") != 3 || found.Objects("sizes")[0].Get("total_percent") != rules.Compounded([]float64{1, 1, 1}) {
		t.Errorf("%v", found)
	}
	if Compared([]*Member{one, {Bars: rangeOf(90)}}, 0, nil) != nil {
		t.Error("a run is compared with one that is not done")
	}
}

func TestWhetherTheTradesAreTheSame(t *testing.T) {
	base, other := member(rangeOf(60), 1, 1), member(rangeOf(30), 1, 1)
	base.Trades = []*pyjson.Object{
		trade("2026-11-02T10:00:00Z", "long", 2), trade("2026-11-02T11:00:00Z", "short", -1), trade("2026-11-02T12:00:00Z", "long", 3), trade("2026-11-02T14:00:00Z", "long", 7),
	}
	other.Trades = []*pyjson.Object{
		trade("2026-11-02T10:04:00Z", "long", 1), trade("2026-11-02T11:06:00Z", "short", -2),
	}
	of := func(against, own *Member) *pyjson.Object { return sameTrades(against, own) }
	found := of(base, other)
	if found.Get("paired") != 1 || found.Get("of") != 2 || found.Get("share_percent") != 50.0 || found.Get("within_seconds") != 300 {
		t.Errorf("%v: one of the two of the smaller side, four minutes apart", found)
	}
	if mean := found.In("paired_mean"); mean.Get("against") != 2.0 || mean.Get("own") != 1.0 {
		t.Errorf("%v", mean)
	}
	if alone := found.In("alone"); alone.Get("against") != 3 || alone.Get("against_mean") != 3.0 || alone.Get("own") != 1 || alone.Get("own_mean") != -2.0 {
		t.Errorf("%v", alone)
	}
	// Two bars of five minutes are ten: the shorts are the same trade.
	other.Bars = timeOf("5")
	if found = of(base, other); found.Get("paired") != 2 || found.Get("within_seconds") != 600 {
		t.Errorf("%v", found)
	}
}

// What a size cost, by hand: 10 turbos bought at 10.00 with a bid of 9.90, sized on an ask of 9.95, for 1.00 of commission.
func TestARowSaysWhatASizeMadeAndCost(t *testing.T) {
	of := member(rangeOf(30), 2, -1)
	of.Count = pyjson.Obj("under_data", true)
	row := of.row()
	costs := row.In("figures").In("costs")
	if costs.Get("spread_percent") != 1.0 || costs.Get("over_ask_percent") != 0.5 || costs.Get("commission_percent") != 1.0 || costs.Get("commission") != 2.0 {
		t.Errorf("%v", costs)
	}
	figures := row.In("figures")
	if figures.Get("bars_a_day") != 100.0 || figures.Get("signals_a_day") != 1.0 || figures.Get("trades") != 2 || figures.Get("per_trade_percent") != 0.5 {
		t.Errorf("%v: a close is no entry", figures)
	}
	if models := row.Objects("assumed"); len(models) != 1 || models[0].Get("id") != assumed.BarsUnderData.ID {
		t.Errorf("%v", models)
	}
	of.Count.Set("under_data", false)
	if models := of.row().Objects("assumed"); len(models) != 0 {
		t.Errorf("%v", models)
	}
}

// Each cell by the kind of session has its count, and is marked only when it stands apart by more than chance would.
func TestByTheKindOfSession(t *testing.T) {
	one, other := make([]float64, 24), make([]float64, 24)
	kinds := &pyjson.Object{}
	for i := range one {
		shape := "range"
		if one[i] = 0.1 * float64(i%3); i%2 == 0 {
			shape, other[i] = "trend_up", 3+0.1*float64(i%3)
		} else {
			other[i] = -3 - 0.1*float64(i%3)
		}
		kinds.Set(dayNamed(i), pyjson.Obj("shape", shape, "size", "normal"))
	}
	found := Compared([]*Member{member(rangeOf(60), one...), member(rangeOf(30), other...)}, 0, pyjson.Obj("days", kinds))
	if day := found.Objects("by_day")[0]; day.Get("shape") != "trend_up" || len(day.List("values")) != 2 {
		t.Errorf("%v", day)
	}
	marked, cells := map[string]bool{}, 0
	for _, row := range found.In("by_shape").Objects("rows") {
		for _, cell := range row.Objects("cells") {
			if cell.Get("n") != 12 && cell.Get("n") != 0 {
				t.Errorf("%v", cell)
			}
			if cells++; pyjson.Truthy(cell.Get("marked")) {
				marked[row.Text("configuration")] = true
			}
		}
	}
	if cells == 0 || !marked["R30"] || marked["R60"] {
		t.Errorf("marked %v among %d: %v", marked, cells, found.In("by_shape"))
	}
}
