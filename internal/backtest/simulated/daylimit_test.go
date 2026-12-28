package simulated

import (
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

var losingDay = time.Date(2026, 10, 14, 0, 0, 0, 0, pytime.MustZone("Europe/Paris"))

// losing is a day of long entries at each hour from 9:00, the turbo bought at 5 and falling by a tenth half an hour later,
// each time: every stop at -8 % is hit, and sold at -10 %.
func losing() (*recorded.Day, []Event) {
	series := &recorded.Series{Turbo: recorded.Turbo{UIC: new(int64(5001)), AssetType: "WarrantKnockOut", Direction: turbo.Long}}
	var events []Event
	for at := 8 * 3600; at < 16*3600; at += recorded.Step {
		price := 5.0
		if at%3600 >= 1800 && at%3600 < 3000 {
			price = 4.5
		}
		series.Bars = append(series.Bars, recorded.Bar{
			At: losingDay.Unix() + int64(at), Open: price, High: price, Low: price, Close: price, AskOpen: price, AskClose: price,
		})
	}
	for hour := 9; hour < 15; hour++ {
		moment := float64(losingDay.Unix() + int64(hour*3600+1))
		events = append(events, Event{ID: len(events) + 1, Source: FromPine, Action: "long", ArrivedAt: moment, AlertAt: moment,
			Indice: "us100", Detail: &pyjson.Object{}})
	}
	return recorded.NewDay(pytime.DateOf(losingDay), losingDay.Unix(), losingDay.Unix()+24*3600, "us100", []*recorded.Series{series}, nil), events
}

// lived trades the day with 1,000 € and the settings changed so.
func lived(t *testing.T, change func(*settings.Settings)) *Account {
	t.Helper()
	s := settings.Default()
	s.MaxDayLoss, s.StopLoss, s.SafetyUnits = pynum.Whole(-14), pynum.Whole(-8), pynum.Whole(0)
	change(&s)
	fills, err := FillsFor(&s, &s, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	account, err := NewAccount(&s, fills)
	if err != nil {
		t.Fatal(err)
	}
	account.Trade(losing())
	account.Finish()
	return account
}

func units(trades []*Trade) (all []int) {
	for _, one := range trades {
		all = append(all, one.Units)
	}
	return all
}

func TestALosingDayEndsWithinItsLimit(t *testing.T) {
	whole := lived(t, func(*settings.Settings) {})
	if got := units(whole.Trades); len(got) != 2 || got[0] != 200 || got[1] != 180 {
		t.Fatalf("without the limit, the orders are of %v turbos", got)
	}
	if day := whole.Days[0]; day.Percent != -19 || day.Equity != 810 {
		t.Errorf("without the limit, the day ends at %v%%, %v €", day.Percent, day.Equity)
	}

	held := lived(t, func(s *settings.Settings) { s.SizeToDayLoss = true })
	// The first loses 100 of the 1,000: 40 more may go, a turbo at 5 being counted to lose 0.50. The day's trades one after
	// the other are then at -19 %, which refuses the next, as it always did.
	if got := units(held.Trades); len(got) != 2 || got[0] != 200 || got[1] != 80 {
		t.Fatalf("with the limit, the orders are of %v turbos", got)
	}
	if held.Made != 2 || held.Results != -20 { // each of its own stake, whatever that was
		t.Errorf("its %d trades made %v%% together", held.Made, held.Results)
	}
	day := held.Days[0]
	if day.Percent != -14 || day.Equity != 860 || day.Profit != -140 {
		t.Errorf("with the limit, the day ends at %v%%, %v €", day.Percent, day.Equity)
	}
	if notes := strings.Join(held.Trades[1].Notes, " "); !strings.Contains(notes, "Held to the day's limit: 80 turbos in the place of 180, 40.00 more may be lost today") {
		t.Errorf("the second trade does not say why it is smaller: %q", notes)
	}
	if held.Trades[1].DayBefore != -10 || held.Signals[2].Rule != rules.DayLoss {
		t.Errorf("the day's rules count %v%% before the second trade, and the third is stopped by %q", held.Trades[1].DayBefore, held.Signals[2].Rule)
	}
}

func TestAnEntryWithoutRoomBuysNothing(t *testing.T) {
	account := lived(t, func(s *settings.Settings) {
		// 20 turbos lose 10 of the 100 €: 0.30 may still go, and one turbo is counted to lose 0.40.
		s.SizeToDayLoss, s.StopOvershoot, s.Capital, s.MaxDayLoss = true, pynum.Whole(0), pynum.Whole(100), pynum.Real(-10.3)
	})
	if got := units(account.Trades); len(got) != 1 || got[0] != 20 {
		t.Fatalf("the orders are of %v turbos", got)
	}
	const said = "DayLimitReached: No room left under the day's limit (-10.3%): 0.30 more may be lost today, and one turbo at 5.0 may lose 0.40 " +
		"(its stop -8%, and 0 points for a late sale)"
	for _, signal := range account.Signals[1:] {
		if signal.Fate != Failed || signal.Rule != rules.NoRoomToday || signal.Reason != said {
			t.Errorf("signal %d: %s, %s: %s", signal.ID, signal.Fate, signal.Rule, signal.Reason)
		}
	}
	if day := account.Days[0]; day.Percent != -10 {
		t.Errorf("the day ends at %v%%", day.Percent)
	}
}
