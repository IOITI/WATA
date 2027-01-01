package portfolio

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
)

func close2(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// day is the i-th made-up session, counted from the first of December 2026.
func day(i int) string { return fmt.Sprintf("2026-12-%02d", i+1) }

// member made these results, one a session from the first; nil for a session it did not test, and a trade a session unless
// it made nothing.
func member(id string, share float64, results ...any) *Member {
	found := &Member{ID: id, Name: "The " + id, Share: share, Days: map[string]*Day{}}
	for i, result := range results {
		made, is := pyjson.Real(result)
		if !is {
			continue
		}
		its := &Day{Made: made}
		if made != 0 {
			its.Deals = []Deal{{Opened: float64(i*86400 + 36000), Closed: float64(i*86400 + 36600), Long: true, Made: made}}
		}
		found.Days[day(i)] = its
	}
	return found
}

func trade(day, opened, closed, way string, profit float64) *pyjson.Object {
	at := func(moment string) *pyjson.Object { return pyjson.Obj("filled_at", day+"T"+moment+"Z") }
	return pyjson.Obj("day", day, "direction", way, "entry", at(opened), "exit", at(closed), "profit_loss", profit)
}

func TestADayIsWhatTheRunMadeOfItsAccountThatMorning(t *testing.T) {
	row := func(day, status string, profit, equity float64) *pyjson.Object {
		return pyjson.Obj("day", day, "status", status, "profit_loss", profit, "equity", equity)
	}
	days := Days([]*pyjson.Object{
		row("2026-12-01", "tested", 100, 1100), row("2026-12-02", "closed", 0, 1100), row("2026-12-03", "tested", -55, 1045),
		row("2026-12-04", "tested", 0, 1045),
	}, []*pyjson.Object{
		trade("2026-12-01", "15:00:00", "15:10:00", "long", 150), trade("2026-12-01", "14:00:00", "14:10:00", "short", -50),
		trade("2026-12-03", "14:00:00", "14:30:00", "long", -55),
	})
	if len(days) != 3 || days["2026-12-02"] != nil {
		t.Fatalf("a day that was not tested is none of its days: %v", days)
	}
	first := days["2026-12-01"]
	if !close2(first.Made, 10) || len(first.Deals) != 2 || first.Deals[0].Long || !close2(first.Deals[0].Made, -5) || !close2(first.Deals[1].Made, 15) {
		t.Errorf("100 of 1,000 in two trades, the earlier first: %+v", first)
	}
	if third := days["2026-12-03"]; !close2(third.Made, -5) {
		t.Errorf("55 lost of the 1,100 it had that morning, not of the 1,000 it started from: %+v", third)
	}
	if last := days["2026-12-04"]; last.Made != 0 || last.Deals != nil {
		t.Errorf("a day without a trade is a day: %+v", last)
	}
}

func TestSharesArePutBackEveryMorning(t *testing.T) {
	p := &Portfolio{Members: []*Member{member("a", 50, 10, -10, 4), member("b", 25, -4, 8, nil)}, Capital: 1000}
	days, _ := p.Shared()
	if !slices.Equal(days, []string{day(0), day(1)}) {
		t.Fatalf("only the sessions both tested: %v", days)
	}
	// 5 − 1, then −5 + 2: the quarter that is not shared out makes nothing, and no share follows what its member made.
	if made := p.Made(days); !close2(made[0], 4) || !close2(made[1], -3) {
		t.Errorf("got %v", made)
	}
	whole := p.Object()
	if got := whole.In("portfolio"); got.Get("total_percent") != 0.88 || got.Get("final") != 1008.8 || got.Get("worst_drawdown") != -3.0 {
		t.Errorf("1.04 × 0.97: %v", got)
	}
	if whole.Get("best") != "b" { // 0.96 × 1.08 against 1.1 × 0.9
		t.Errorf("the best alone: %v", whole.Get("best"))
	}
}

func TestADayWithoutATradeCountsAndSaysSo(t *testing.T) {
	a, b := member("a", 50, -2, -2, -2, -2, 1), member("b", 50, 3, 0, -1, 0.01, 1)
	found := beside(a, b, common(a, b))
	if found != (Beside{Lost: 4, Won: 1, LostToo: 1, Flat: 1, Idle: 1}) {
		t.Errorf("of the four it lost: %+v", found)
	}
	p := &Portfolio{Members: []*Member{a, b}}
	if second := p.Object().Objects("by_day")[1].List("members"); second[0] != -2.0 || second[1] != nil {
		t.Errorf("no trade is not a result of nothing: %v", second)
	}
}

func TestTheLockBoxIsNotRead(t *testing.T) {
	p := &Portfolio{Members: []*Member{member("a", 50, 1, 2, 3), member("b", 50, 1, 2, 3)}, Locked: func(at string) bool { return at == day(2) }}
	if days, locked := p.Shared(); len(days) != 2 || locked != 1 {
		t.Errorf("got %v, %d", days, locked)
	}
}

func TestASharedLimitLeavesOutWhatWasOpenedAfterIt(t *testing.T) {
	at := func(open, closed, made float64) Deal { return Deal{Opened: open, Closed: closed, Made: made} }
	a := &Member{ID: "a", Share: 50, Days: map[string]*Day{day(0): {Deals: []Deal{at(0, 10, -4), at(40, 50, 20)}}}}
	b := &Member{ID: "b", Share: 50, Days: map[string]*Day{day(0): {Deals: []Deal{at(5, 30, -3), at(12, 60, 8), at(35, 70, 100)}}}}
	three := 3.0
	// −2 at 10, then −1.5 at 30: the day is over at 30. What was opened at 12 goes on to its end, the two after 30 are not bought.
	made, left := Limits{Loss: &three}.held([]*Member{a, b}, day(0))
	if !close2(made, -2-1.5+4) || left != 2 {
		t.Errorf("a loss limit of 3: %v, %d left out", made, left)
	}
	two, both := 2.0, []*Member{a, b}
	if made, left := (Limits{Loss: &two}).held(both, day(0)); !close2(made, -2-1.5) || left != 3 {
		t.Errorf("reached at 10, whoever holds what: %v, %d left out", made, left)
	}
	if made, left := (Limits{Target: &two}).held(both, day(0)); !close2(made, -2-1.5+4+10+50) || left != 0 {
		t.Errorf("a target reached once all are open: %v, %d left out", made, left)
	}
}

func TestOneShareOfTheSameTradesIsNoPortfolio(t *testing.T) {
	a := member("a", 50, 1, -1, 2, 1, -1, 1, 2, -1, 1, 1)
	b := member("b", 50, 1, -1, 2, 1, -1, 1, 2, -1, 1, 1)
	for i := range 10 {
		b.Days[day(i)].Deals[0].Opened += 299
	}
	p := &Portfolio{Members: []*Member{a, b}}
	if check := p.apart(common(a, b)); check.State != verdict.Fail || p.pairs(common(a, b))[0].copies.Paired != 10 {
		t.Errorf("entries 299 seconds apart are the same: %+v", check)
	}
	for i := range 6 {
		b.Days[day(i)].Deals[0].Opened += 2
	}
	if got := copies(a, b, common(a, b)); got.Near() || *got.Share != 40 {
		t.Errorf("301 seconds apart are not, and four in ten make no copy: %+v", got)
	}
	for i := range 10 {
		b.Days[day(i)].Deals[0].Long = false
	}
	if got := copies(a, b, common(a, b)); got.Paired != 0 {
		t.Errorf("nor are opposite ways: %+v", got)
	}
}

// A check that fails is said as a failure: its label is what it is called when it passes.
func TestWhatFailsIsNotSaidByItsGoodName(t *testing.T) {
	a := member("a", 50, 1, -1, 2, 1, -1, 1, 2, -1, 1, 1)
	b := member("b", 50, 1, -1, 2, 1, -1, 1, 2, -1, 1, 1)
	alike := &Portfolio{Members: []*Member{a, b}, Motivating: []string{day(0), day(2), day(3), day(5), day(6), day(8), day(9)}}
	said := alike.Checks([]string{verdict.Fail, verdict.Pass}).Verdict.Sentence
	if want := "Not to be believed yet: too few sessions or trades, a member that cannot be believed alone, " +
		"members that lose on the same days, no smoother than its best member alone, nothing left without the days it came from."; said != want {
		t.Errorf("got %q, want %q", said, want)
	}
	behind := verdict.Of([]verdict.Check{{ID: "worth", Label: "Against its best member alone", State: verdict.Fail}})
	if want := "Not to be believed yet: makes less than its best member alone."; behind.Sentence != want {
		t.Errorf("got %q, want %q", behind.Sentence, want)
	}
}

func TestHoldingTogetherIsCountedByTheWay(t *testing.T) {
	held := func(open, closed float64, long bool) *Day {
		return &Day{Deals: []Deal{{Opened: open, Closed: closed, Long: long}}}
	}
	a := &Member{Days: map[string]*Day{day(0): held(0, 600, true), day(1): held(0, 600, true)}}
	b := &Member{Days: map[string]*Day{day(0): held(300, 1200, true), day(1): held(0, 120, false)}}
	got := overlap(a, b, common(a, b))
	if got.Get("same_minutes") != 5.0 || got.Get("opposite_minutes") != 2.0 || got.Get("same_percent") != 29.0 {
		t.Errorf("5 of the 17 minutes that the one less in the market held: %v", got)
	}
}

func TestTheDaysAnIdeaCameFromAreLeftOutOnceMore(t *testing.T) {
	p := &Portfolio{Members: []*Member{member("a", 50, 30, -1, -1), member("b", 50, 30, -1, 0.5)}, Motivating: []string{day(0)}}
	rest := p.Object().In("without_motivating")
	if rest.Get("left_out") != 1 || rest.In("portfolio").Get("sessions") != 2 {
		t.Fatalf("got %v", rest)
	}
	check, is := p.motivated(common(p.Members...))
	if !is || check.State != verdict.Fail {
		t.Errorf("it made nothing without that day: %+v", check)
	}
}
