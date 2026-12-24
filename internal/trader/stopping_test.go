package trader

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

// stopped are the guard's rows, read as the trader is told to stop.
type stopped struct {
	guarded
	stop context.CancelFunc
}

func (s stopped) RiskState(ctx context.Context) (postgres.RiskState, error) {
	s.stop()
	return postgres.RiskState{}, ctx.Err()
}

// Python cancels the task that keeps the session warm: a guard cut by the stop has not failed.
func TestAGuardCutByTheStopIsNotSaidToHaveFailed(t *testing.T) {
	play := pyjson.Obj("login", []any{[]any{0, nil, 2400000}}, "rules", pyjson.Obj("allowed_indices", pyjson.Obj("indice_ids", pyjson.Obj("us100", "1909050")),
		"day_trading", pyjson.Obj("percent_profit_wanted_per_days", 1.7, "max_day_loss_percent", -25.0,
			"dont_enter_trade_if_day_profit_is_more_than", 1.25, "close_position_time", "21:55"),
		"risk_management", pyjson.Obj("pause_below_balance_eur", 1)))
	f := newFloor(t, play, &pyjson.Object{})
	f.Answer = func(context.Context, string, string, any) (*pyjson.Object, error) {
		return pyjson.Obj("TotalValue", 100.0, "SpendingPower", 100.0), nil
	}
	trader, _ := over(t, f, &interrupting{does: func() {}}, t.TempDir())
	said := &bytes.Buffer{}
	trader.log = slog.New(slog.NewTextHandler(said, nil))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	trader.checks.guard.rows = stopped{trader.checks.guard.rows, stop}
	trader.readyOnce(ctx)
	if ctx.Err() == nil {
		t.Fatal("the guard was not asked")
	}
	if strings.Contains(said.String(), "could not be checked") {
		t.Error(said.String())
	}
}
