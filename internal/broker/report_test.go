package broker

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pynum"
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

// day are the rows of a day with a trade, and what the report does with them.
type day struct {
	quiet
	from, to pytime.Date
	recorded []float64
	kept     int
}

func (d *day) ClosedTrades(_ context.Context, from, to pytime.Date) ([]postgres.ClosedTrade, error) {
	d.from, d.to = from, to
	percent, profit := 2.5, 12.0
	return []postgres.ClosedTrade{{PositionID: "1", Direction: "long", ClosedAt: time.Now(), Percent: &percent, Profit: &profit}}, nil
}
func (d *day) RecordBalance(_ context.Context, _ pytime.Date, value float64) {
	d.recorded = append(d.recorded, value)
}
func (d *day) KeepToday(context.Context) error { d.kept++; return nil }

type worth struct {
	Saxo
	balance saxo.Balance
	err     error
}

func (w worth) Balance(context.Context, saxo.Account) (saxo.Balance, error) { return w.balance, w.err }

func TestTheDaysReportKeepsTheBalanceAndGoesWithoutOne(t *testing.T) {
	for name, c := range map[string]struct {
		saxo     worth
		recorded []float64
		said     bool
	}{
		"known":       {worth{balance: saxo.Balance{TotalValue: saxo.Figure{Number: pynum.Real(12345.67), Known: true}}}, []float64{12345.67}, true},
		"unavailable": {worth{err: errors.New("Saxo is unreachable")}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rows, sent := &day{}, []string{}
				r := DailyReport{
					Broker: &Broker{saxo: c.saxo, log: slog.New(slog.DiscardHandler)}, Days: rows, Log: slog.New(slog.DiscardHandler),
					Say: func(_ context.Context, text string) error { sent = append(sent, text); return nil },
				}
				if err := r.Send(t.Context()); err != nil {
					t.Fatal(err)
				}
				// The bubble begins on the first of January 2000.
				if rows.from != pytime.NewDate(1996, time.January, 1) || rows.to != pytime.NewDate(2000, time.January, 1) {
					t.Errorf("the trades are asked from %v to %v", rows.from, rows.to)
				}
				if !slices.Equal(rows.recorded, c.recorded) || rows.kept != 1 || len(sent) != 1 {
					t.Fatalf("%v is recorded, the day kept %d times, %d reports sent", rows.recorded, rows.kept, len(sent))
				}
				if strings.Contains(sent[0], "Current Account Balance: 12,345.67 €") != c.said {
					t.Error(sent[0])
				}
			})
		})
	}
}
