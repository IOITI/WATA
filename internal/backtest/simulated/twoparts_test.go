package simulated

import (
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/rules/twoparts"
	"github.com/IOITI/wata/internal/turbo"
)

// quoted is a turbo's price from so many seconds after 9:00 on, its bid and its ask.
type quoted struct {
	from  int
	price float64
}

// asked is a signal so many seconds after 9:00.
type asked struct {
	at     float64
	action string
}

const nine = 9 * 3600

// path is a day of one long turbo, first quoted at 9:00 and until the end of it unless it says so with a price of 0. The
// recorder listens all day.
func path(prices []quoted, index func(second int) float64, signals ...asked) (*recorded.Day, []Event) {
	series := &recorded.Series{Turbo: recorded.Turbo{UIC: new(int64(5001)), AssetType: "WarrantKnockOut", Direction: turbo.Long, Level: 24000}}
	start := losingDay.Unix() + nine
	var listened []int64
	followed := &recorded.Index{}
	for at := 0; at < 12*3600; at += recorded.Step {
		place := 0
		for place+1 < len(prices) && prices[place+1].from <= at {
			place++
		}
		listened = append(listened, start+int64(at))
		if index != nil {
			level := index(at)
			followed.Add(start+int64(at), recorded.IndexBar{Open: level, High: level, Low: level, Close: level})
		}
		if price := prices[place].price; price > 0 {
			series.Bars = append(series.Bars, recorded.Bar{At: start + int64(at), Open: price, High: price, Low: price, Close: price,
				AskOpen: price, AskClose: price})
		}
	}
	day := recorded.NewDay(pytime.DateOf(losingDay), losingDay.Unix(), losingDay.Unix()+24*3600, "us100", []*recorded.Series{series}, listened)
	if index != nil {
		day.Index = followed
	}
	events := make([]Event, len(signals))
	for i, one := range signals {
		moment := float64(start) + one.at
		events[i] = Event{ID: i + 1, Source: FromPine, Action: one.action, ArrivedAt: moment, AlertAt: moment, Indice: "us100", Detail: &pyjson.Object{}}
	}
	return day, events
}

// parted trades a day bought at 9:00:02 with 100 €, ten turbos at 10, half of them sold at +3 % and the stop of the rest then
// at the price paid, unless changed.
func parted(t *testing.T, change func(*settings.Settings), day *recorded.Day, events []Event) *Account {
	t.Helper()
	s := settings.Default()
	s.Capital, s.SafetyUnits, s.StopLoss, s.DayTarget, s.NoEntryAbove = pynum.Whole(100), pynum.Whole(0), pynum.Whole(-8), pynum.Whole(90), pynum.Whole(90)
	s.FirstTarget = pynum.Whole(3)
	if change != nil {
		change(&s)
	}
	fills, err := FillsFor(&s, &s, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	account, err := NewAccount(&s, fills)
	if err != nil {
		t.Fatal(err)
	}
	account.Trade(day, events)
	account.Finish()
	return account
}

var bought = asked{1, "long"}

func at(second int) string { return recorded.UTC(float64(losingDay.Unix() + nine + int64(second))) }

func TestAPositionIsSoldInTwoParts(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 10.3}, {1200, 9.9}}, nil, bought)
	account := parted(t, nil, day, events)
	if len(account.Trades) != 1 {
		t.Fatalf("%d trades: both sales are of one", len(account.Trades))
	}
	trade := account.Trades[0]
	want := []Part{
		{Units: 5, At: float64(losingDay.Unix() + nine + 600), Price: 10.3, Reason: "Performance (First target (3%) hit at 3.0%)", Kind: twoparts.FirstTarget},
		{Units: 5, At: float64(losingDay.Unix() + nine + 1200), Price: 9.9, Reason: "Performance (Stop of the rest (0%) hit at -1.0%)", Kind: twoparts.RestStop},
	}
	if !slices.Equal(trade.Parts, want) {
		t.Errorf("its parts are\n%+v, not\n%+v", trade.Parts, want)
	}
	// 5 x 10.30 and 5 x 9.90 for 100: one win of 1 %.
	if trade.Units != 10 || trade.Result != 1 || trade.Profit != 1 || trade.Proceeds != 101 || trade.CashAfter != 101 {
		t.Errorf("%d turbos made %v%%, %v €, for %v € and %v € of cash", trade.Units, trade.Result, trade.Profit, trade.Proceeds, trade.CashAfter)
	}
	if trade.Best != 3 || trade.Worst != -1 || trade.Exit.FilledAt != at(1200) || trade.Exit.Group != "Stop of the rest" {
		t.Errorf("best %v, worst %v, sold at %s by %s", trade.Best, trade.Worst, trade.Exit.FilledAt, trade.Exit.Group)
	}
	if kept := account.Days[0]; kept.Percent != 1 || kept.Profit != 1 || kept.Trades != 1 || kept.Equity != 101 {
		t.Errorf("the day: %+v", kept)
	}
	file := string(pyjson.MustMarshal(trade.Object().Objects("parts")[0], pyjson.Style{}))
	if file != `{"units": 5, "filled_at": "`+at(600)+`", "bid": 10.3, "reason": "Performance (First target (3%) hit at 3.0%)", "group": "First target", `+
		`"kind": "first_target", "performance_percent": 3.0, "commission": 0.0}` {
		t.Errorf("its file has %s", file)
	}
}

func TestATradeSoldWholeHasNoParts(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 10.3}, {1200, 9.1}}, nil, bought)
	trade := parted(t, func(s *settings.Settings) { s.FirstTarget = pynum.Whole(0) }, day, events).Trades[0]
	if trade.Parts != nil || trade.Object().Has("parts") || trade.Exit.Kind != rules.StopLoss {
		t.Errorf("%+v", trade)
	}
}

func TestTheFirstPartOfFewTurbos(t *testing.T) {
	for _, one := range []struct{ capital, units, first int }{{50, 5, 2}, {30, 3, 1}, {20, 2, 1}} {
		day, events := path([]quoted{{0, 10}, {600, 10.3}, {1200, 9.9}}, nil, bought)
		trade := parted(t, func(s *settings.Settings) { s.Capital = pynum.Whole(int64(one.capital)) }, day, events).Trades[0]
		if trade.Units != one.units || trade.Parts[0].Units != one.first || trade.Parts[1].Units != one.units-one.first {
			t.Errorf("of %d turbos, %d are sold first and %d then", trade.Units, trade.Parts[0].Units, trade.Parts[1].Units)
		}
	}
	day, events := path([]quoted{{0, 10}, {600, 10.3}, {800, 10.4}, {1200, 9.1}}, nil, bought)
	trade := parted(t, func(s *settings.Settings) { s.Capital = pynum.Whole(10) }, day, events).Trades[0]
	if trade.Parts != nil || trade.Exit.Kind != rules.StopLoss || trade.Result != -9 {
		t.Errorf("a single turbo is held whole, on its own stop: %+v", trade)
	}
	if said := strings.Join(trade.Notes, "|"); strings.Count(said, "a single turbo is not sold in two parts") != 1 {
		t.Errorf("it is said %q, once", said)
	}
}

func TestAnExitOfTheWholeComesBeforeTheFirstTarget(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 10.6}}, nil, bought)
	trade := parted(t, func(s *settings.Settings) { s.TakeProfit = pynum.Whole(5) }, day, events).Trades[0]
	if trade.Parts != nil || trade.Exit.Kind != rules.TakeProfit || trade.Result != 6 {
		t.Errorf("%+v", trade)
	}
}

func TestTheStopOfTheRest(t *testing.T) {
	prices := []quoted{{0, 10}, {600, 10.3}, {1200, 10.1}, {1800, 9.7}, {2400, 9.1}}
	for _, one := range []struct {
		stop string
		at   int64
		sold int
		kind string
	}{
		{twoparts.PricePaid, 0, 1800, twoparts.RestStop},
		{twoparts.AResult, 2, 1200, twoparts.RestStop},
		{twoparts.AResult, -5, 2400, twoparts.RestStop},
		{twoparts.Unchanged, 0, 2400, rules.StopLoss},
	} {
		day, events := path(prices, nil, bought)
		trade := parted(t, func(s *settings.Settings) { s.RestStop, s.RestStopAt = one.stop, pynum.Whole(one.at) }, day, events).Trades[0]
		if trade.Exit.FilledAt != at(one.sold) || trade.Exit.Kind != one.kind {
			t.Errorf("%s %d: sold at %s by %s", one.stop, one.at, trade.Exit.FilledAt, trade.Exit.Kind)
		}
	}
}

func TestAStopOfTheRestCrossedInsideTenSecondsSellsAsAnyOther(t *testing.T) {
	for fill, want := range map[string]float64{settings.WorstFill: 9.8, settings.LevelFill: 10} {
		day, events := path([]quoted{{0, 10}, {600, 10.3}}, nil, bought)
		bar := &day.Long[0].Bars[120]
		bar.Low, bar.Close = 9.8, 9.9
		trade := parted(t, func(s *settings.Settings) { s.StopFill = fill }, day, events).Trades[0]
		if sold := trade.Parts[1]; sold.Price != want || sold.Kind != twoparts.RestStop {
			t.Errorf("%s: the rest is sold at %v by %s", fill, sold.Price, sold.Kind)
		}
	}
}

// A first part at +3 %, the rest at -8 %: a loss of 2.5 %, counted from the second sale.
func TestAWinInItsFirstPartMayBeALoss(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 10.3}, {1800, 9.2}}, nil, bought, asked{1000, "long"}, asked{3000, "long"}, asked{3700, "long"})
	account := parted(t, func(s *settings.Settings) {
		s.RestStop, s.CooldownMinutes = twoparts.Unchanged, pynum.Whole(30)
	}, day, events)
	if first := account.Trades[0]; first.Result != -2.5 || first.Profit != -2.5 {
		t.Errorf("it made %v%%, %v €", first.Result, first.Profit)
	}
	var fates []string
	for _, signal := range account.Signals {
		fates = append(fates, signal.Fate+" "+signal.Rule)
	}
	// Refused while the rest is held; then 40 minutes after the first sale and 20 after the second; then 31 minutes after it.
	if !slices.Equal(fates, []string{"executed ", "refused duplicate", "refused cooldown", "executed "}) {
		t.Errorf("the signals are %q", fates)
	}
	if account.Trades[1].DayBefore != -2.5 {
		t.Errorf("the day stands at %v%% after it", account.Trades[1].DayBefore)
	}
}

func TestTheRestKnockedOutIsWorthNothing(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 10.3}, {1200, 2}, {1300, 0}}, nil, bought)
	trade := parted(t, func(s *settings.Settings) { s.RestStop, s.StopLoss = twoparts.Unchanged, pynum.Whole(-100) }, day, events).Trades[0]
	if trade.Exit.Kind != KnockedOut || trade.Result != -48.5 || trade.Profit != -48.5 || trade.Worst != -100 {
		t.Errorf("%s: it made %v%%, %v €, at worst %v%%", trade.Exit.Kind, trade.Result, trade.Profit, trade.Worst)
	}
}

func TestEachSalePaysItsCommission(t *testing.T) {
	day, events := path([]quoted{{0, 9}, {600, 9.45}, {1200, 8.9}}, nil, bought)
	trade := parted(t, func(s *settings.Settings) { s.CommissionPerOrder = pynum.Whole(1) }, day, events).Trades[0]
	// 11 at 9 are 99 €, 1 € over it; then 5 at 9.45 and 6 at 8.90, 1 € less each.
	if trade.Commission != 3 || trade.Proceeds != 98.65 || trade.Profit != -1.35 || trade.CashAfter != 98.65 {
		t.Errorf("%v € of commissions, %v € of proceeds, %v € made", trade.Commission, trade.Proceeds, trade.Profit)
	}
}

func TestTheDaysTargetIsJudgedOnBothParts(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 10.3}, {1200, 10.45}, {1800, 10.5}}, nil, bought)
	account := parted(t, func(s *settings.Settings) { s.DayTarget = pynum.Whole(4) }, day, events)
	trade := account.Trades[0]
	// At 10.45 the rest makes 4.5 %, both 3.75 %; at 10.50 both make 4 %.
	if trade.Exit.FilledAt != at(1800) || trade.Exit.Kind != rules.DayTarget || trade.Result != 4 || account.Days[0].Percent != 4 {
		t.Errorf("sold at %s by %s, it made %v%%", trade.Exit.FilledAt, trade.Exit.Kind, trade.Result)
	}
}

func TestTheRestIsNotSoldWithinASecondOfTheFirstPart(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 10.3}, {700, 9}}, nil, bought, asked{599.2, "close-position"})
	trade := parted(t, func(s *settings.Settings) { s.OrderTime = pynum.Real(0.9) }, day, events).Trades[0]
	first, rest := trade.Parts[0], trade.Parts[1]
	if rest.At != first.At+1 || rest.Kind != Explicit || rest.Price != 10.3 {
		t.Errorf("the first at %v, the rest at %v by %s", first.At, rest.At, rest.Kind)
	}
}

// Two looks of the same ten seconds: the first part at their high, the rest not before the next ones.
func TestTheRestIsNotJudgedWhileTheFirstPartIsSold(t *testing.T) {
	day, events := path([]quoted{{0, 10}, {600, 9.95}}, nil, bought)
	bar := &day.Long[0].Bars[60]
	bar.High, bar.Low = 10.4, 9.9 // it closed lower: the high comes first
	trade := parted(t, nil, day, events).Trades[0]
	if first, rest := trade.Parts[0], trade.Parts[1]; first.Price != 10.4 || first.At != float64(losingDay.Unix()+nine+610) || rest.Price != 9.95 || rest.At != first.At+10 {
		t.Errorf("sold %+v, then %+v", first, rest)
	}
	if trade.Worst != -1 {
		t.Errorf("the bid it was seen at meanwhile counts all the same: %v%%", trade.Worst)
	}
}

// Saxo quotes the turbo at 10 and no more; the index rises 40 points, 0.344 € of turbo, then falls back under where it was.
func TestBothPartsAreSoldOnTheIndexBetweenTwoQuotes(t *testing.T) {
	index := func(second int) float64 {
		switch {
		case second < 30:
			return 25000
		case second < 60:
			return 25040
		}
		return 24990
	}
	day, events := path([]quoted{{0, 9.99}, {20, 10}}, index, bought)
	trade := parted(t, func(s *settings.Settings) { s.IndexBetweenQuotes, s.IndexEpic = true, "US100" }, day, events).Trades[0]
	first, rest := trade.Parts[0], trade.Parts[1]
	if first.Kind != twoparts.FirstTarget || first.Price != 10.34 || !strings.Contains(first.Reason, "; US100 between quotes: ") {
		t.Errorf("the first part: %+v", first)
	}
	if rest.Kind != twoparts.RestStop || rest.Price != 9.91 || rest.At != float64(losingDay.Unix()+nine+60) {
		t.Errorf("the rest: %+v", rest)
	}
}
