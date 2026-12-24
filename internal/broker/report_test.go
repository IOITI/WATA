package broker

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
)

// quiet are the rows of years without a trade.
type quiet struct{ Days }

func (quiet) ClosedTrades(context.Context, pytime.Date, pytime.Date) ([]postgres.ClosedTrade, error) {
	return nil, nil
}
func (quiet) DailyProfits(context.Context, pytime.Date) ([]postgres.DayProfit, error) {
	return nil, nil
}
func (quiet) LastDays(context.Context, int) ([]postgres.DayPercents, error) { return nil, nil }
func (quiet) KeepToday(context.Context) error                               { return nil }

// stopping is a Saxo asked for the balance as the service is told to stop.
type stopping struct {
	Saxo
	stop func()
}

func (s stopping) Balance(ctx context.Context, _ saxo.Account) (saxo.Balance, error) {
	s.stop()
	return saxo.Balance{}, ctx.Err()
}

func TestNoReportGoesWithoutTheBalanceThatAStopCut(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	sent := 0
	r := DailyReport{
		Broker: &Broker{saxo: stopping{stop: stop}}, Days: quiet{}, Log: slog.New(slog.DiscardHandler),
		Say: func(context.Context, string) error { sent++; return nil },
	}
	if err := r.Send(ctx); !errors.Is(err, context.Canceled) || sent != 0 {
		t.Errorf("%d reports are sent, and it ends with %v", sent, err)
	}
}
