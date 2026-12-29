package twins

import (
	"fmt"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
)

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// made is a run of days made up: each its signals in their order, "3" a trade of 3 %, "3+" one sold in two parts, "limit" an
// entry whose limit was not reached, "" one that was refused.
func made(settings *pyjson.Object, days ...[]string) *Side {
	side := &Side{Settings: settings, Run: pyjson.Obj("id", "run", "headline", pyjson.Obj("total_percent", 1.5, "trades", 2))}
	number := 0
	for i, signals := range days {
		day, total := fmt.Sprintf("2026-11-%02d", 2+i), 0.0
		for hour, said := range signals {
			number++
			at := fmt.Sprintf("%sT%02d:00:00Z", day, 9+hour)
			signal := pyjson.Obj("id", number, "day", day, "action", "long", "arrived_at", at, "bar_time", at, "alert", pyjson.Obj("title", "Up"),
				"fate", "refused", "rule", "duplicate", "trade_id", nil)
			var percent float64
			if said == "limit" {
				signal.Set("fate", "failed").Set("rule", "limit_not_reached")
			} else if n, _ := fmt.Sscanf(strings.TrimSuffix(said, "+"), "%g", &percent); n == 1 {
				trade := pyjson.Obj("id", number, "day", day, "performance_percent", percent, "profit_loss", percent*10, "units", 10,
					"turbo", pyjson.Obj("instrument_id", 7), "entry", pyjson.Obj("price", 10.0), "exit", pyjson.Obj("group", "Stop-loss"))
				if strings.HasSuffix(said, "+") {
					trade.Set("parts", []any{})
				}
				side.Trades = append(side.Trades, trade)
				signal.Set("fate", "executed").Set("rule", nil).Set("trade_id", number)
				total += percent
			}
			side.Signals = append(side.Signals, signal)
			side.Moves = append(side.Moves, pyjson.Obj("id", number, "day", day, "move_bp", pyjson.Obj("1", float64(number), "5", -1.0)))
		}
		side.Days = append(side.Days, pyjson.Obj("day", day, "status", "tested", "day_percent", total))
	}
	side.Days = append(side.Days, pyjson.Obj("day", "2026-11-30", "status", "no_turbos"))
	return side
}

func in(answer *pyjson.Object, keys ...string) *pyjson.Object {
	for _, key := range keys {
		answer = answer.In(key)
	}
	return answer
}

var parted = pyjson.Obj("first_target_percent", 4, "first_share_percent", 50, "rest_stop", "price_paid")

// It helped where the rest came back, and cost where it went on: the trades that were not sold in two parts are neither.
func TestWhereAnExitInTwoPartsHelpedAndWhereItCost(t *testing.T) {
	pair := Twins{Rule: backtests.TwoParts, As: "on", With: made(parted, []string{"2+", "5+", "-3"}, []string{"1", "4+"}),
		Without: made(&pyjson.Object{}, []string{"-6", "9", "-3"}, []string{"1", "4"})}
	answer := pair.Object()
	for _, one := range []struct {
		group string
		want  string
	}{
		{"both", `{"trades": 5, "points": 0.8, "euros": 40.0}`}, // +8, -4, 0, 0 and 0
		{"in_two_parts", `{"trades": 3, "points": 1.33, "euros": 40.0}`},
		{"helped", `{"trades": 1, "points": 8.0, "euros": 80.0}`},
		{"cost", `{"trades": 1, "points": -4.0, "euros": -40.0}`},
	} {
		if got := text(in(answer, "trades", one.group)); got != one.want {
			t.Errorf("%s: %s, not %s", one.group, got, one.want)
		}
	}
	if days := in(answer, "days"); days.Get("days") != 2 || days.Get("parted") != 0 || days.Get("better_days") != 1 || days.Get("verdict") != "too_few" {
		t.Errorf("%s", text(days))
	}
	if answer.Get("edge") != nil || text(answer.Get("assumed")) != "[]" || len(answer.Objects("rows")) != 5 {
		t.Errorf("%s", text(answer))
	}
}

// A signal bought with the limit alone is where the day parted: it found the trader free.
func TestWhatALimitLeftOut(t *testing.T) {
	limit := pyjson.Obj("limit_reference", "ask", "limit_percent", 0)
	pair := Twins{Rule: backtests.Limit, As: "on", With: made(limit, []string{"3", "limit", "2", "1"}, []string{"limit", "4"}),
		Without: made(&pyjson.Object{}, []string{"2", "-5", "", "6"}, []string{"7", "4"})}
	pair.With.Trades[0].In("entry").Set("price", 9.9)
	answer := pair.Object()
	trades := in(answer, "trades")
	if got := text(trades.Get("both")); got != `{"trades": 2, "points": 0.5, "euros": 10.0}` {
		t.Errorf("bought both ways: %s", got)
	}
	if got := text(trades.Get("left_out")); got != `{"trades": 2, "percent": 1.0, "euros": 20.0, "won": 1, "lost": 1}` {
		t.Errorf("left out: %s", got)
	}
	if got := text(trades.Get("price")); got != `{"trades": 2, "less_percent": 0.5}` {
		t.Errorf("paid: %s", got)
	}
	if got := text(trades.Get("after")); got != `{"with": {"trades": 2, "percent": 1.5, "euros": 30.0, "won": 2, "lost": 0}, "without": {"trades": 1, "percent": 6.0, "euros": 60.0, "won": 1, "lost": 0}}` {
		t.Errorf("from where the day parted: %s", got)
	}
	if got := answer.Objects("list")[0].Get("parted_at"); got != "2026-11-02T11:00:00Z" || in(answer, "days").Get("parted") != 1 {
		t.Errorf("parted at %v", got)
	}
	// Signals 1, 3, 4 and 6 were bought with the limit, 2 and 5 left out: moves of as many hundredths of a percent.
	first := in(answer, "edge").Objects("horizons")[0]
	if text(first) != `{"minutes": 1, "kept": {"signals": 4, "mean_bp": 3.5, "hit_rate": 100.0}, "left_out": {"signals": 2, "mean_bp": 3.5, "hit_rate": 100.0}}` {
		t.Errorf("the edge: %s", text(first))
	}
	if last := in(answer, "edge").Objects("horizons")[4]; last.In("kept").Get("mean_bp") != nil {
		t.Errorf("no move is known an hour after: %s", text(last))
	}
	if len(answer.Objects("assumed")) != 1 {
		t.Error("that its fills are a model is not said")
	}
}

// The days that gave the idea are taken out, and what is left is said beside the whole.
func TestTheDaysOfTheIdeaAreLeftOut(t *testing.T) {
	pair := Twins{Rule: backtests.TwoParts, As: "on", With: made(parted, []string{"8+"}, []string{"1+"}), Without: made(&pyjson.Object{}, []string{"0"}, []string{"3"})}
	if pair.Object().Get("without_motivating") != nil {
		t.Error("no day gave the idea")
	}
	pair.Motivating = []string{"2026-11-02", "2026-10-01"}
	others := in(pair.Object(), "without_motivating")
	if text(others.Get("left_out")) != `["2026-11-02"]` || in(others, "days").Get("days") != 1 || in(others, "trades", "cost").Get("trades") != 1 ||
		in(others, "trades", "helped").Get("trades") != 0 {
		t.Errorf("%s", text(others))
	}
}

func TestWhatIsSaidBeforeTheFigures(t *testing.T) {
	with := made(pyjson.Obj("first_target_percent", 4, "day_profit_target", 3, "max_profit_percent", 60, "limit_reference", "ask"), []string{"3"})
	with.Trades[0].Set("units", 1)
	pair := Twins{Rule: backtests.TwoParts, As: "on", With: with, Without: made(pyjson.Obj("limit_reference", "ask"), []string{"3"})}
	pair.Without.Version = "1.7.0"
	answer := pair.Object()
	said := text(answer.Get("notes"))
	for _, want := range []string{"different versions", "day's profit target (3 %) is not above the first target (4 %)", "No position reached", "1 of its trades were of one turbo"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not said: %s", want, said)
		}
	}
	if strings.Contains(said, "take-profit") {
		t.Errorf("a take-profit of 60 %% is above 4 %%: %s", said)
	}
	if answer.Get("other_rule") != "limit" {
		t.Errorf("both had a limit: %v", answer.Get("other_rule"))
	}
}

// A limit that both runs have leaves an entry out of one alone because of what came before it: the day parts there.
func TestALimitOfBothRunsPartsTheDay(t *testing.T) {
	both := pyjson.Obj("limit_reference", "ask", "first_target_percent", 4)
	pair := Twins{Rule: backtests.TwoParts, As: "on", With: made(both, []string{"limit", "2"}), Without: made(both, []string{"3", "2"})}
	if answer := pair.Object(); in(answer, "days").Get("parted") != 1 || in(answer, "trades", "both").Get("trades") != 0 {
		t.Errorf("%s", text(answer))
	}
}
