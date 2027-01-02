package protections

import (
	"fmt"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

func TestTheDaysLimitsSayWhetherOrdersAreSizedToThem(t *testing.T) {
	const from = `{"trade": {"rules": [{"rule_type": "day_trading", "rule_config": {"max_day_loss_percent": -14}},
		{"rule_type": "risk_management", "rule_config": {"size_to_day_loss": %t}}],
		"config": {"position_management": {"performance_thresholds": {"stoploss_percent": -8}}}}}`
	for on, words := range map[bool]string{
		false: "orders are not sized to it", true: "its stop (-8%, counted 2 points further) leaves the account's day above -14%. No new entry",
	} {
		said := dayLimits(read(t, fmt.Sprintf(from, on)).(*pyjson.Object))
		if said.Get("state") != pass || !strings.Contains(said.Text("detail"), words) || !strings.Contains(said.Text("detail"), "No new entry once the day is at") {
			t.Errorf("sized %v: %s", on, written(said))
		}
	}
}

func TestTheFirstOrderOfADayIsWhatTheAccountBuys(t *testing.T) {
	live := settings.Default()
	live.MaxDayLoss, live.StopLoss, live.SafetyUnits = pynum.Whole(-1), pynum.Whole(-8), pynum.Whole(0)
	entries := []Entry{{Ask: 5}, {Ask: 12}}
	for on, want := range map[bool][3]any{ // 1 of the 100 may go, and a turbo is counted to lose 10 %: one of 10 at most
		false: {100.0, 2, 12.0}, true: {10.0, 1, 120.0},
	} {
		live.SizeToDayLoss = on
		found, err := FundsWhatIf(&live, new(100.0), entries, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := [3]any{found.Get("dearest_ask"), found.Get("affordable"), found.Get("needed_for_all")}; got != want {
			t.Errorf("sized %v: %v, not %v", on, got, want)
		}
	}
}
