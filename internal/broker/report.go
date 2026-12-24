package broker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Days are what the report of a day is made from, and what it leaves behind (postgres.DB).
type Days interface {
	ClosedTrades(ctx context.Context, from, to pytime.Date) ([]postgres.ClosedTrade, error)
	DailyProfits(ctx context.Context, to pytime.Date) ([]postgres.DayProfit, error)
	LastDays(ctx context.Context, days int) ([]postgres.DayPercents, error)
	RecordBalance(ctx context.Context, day pytime.Date, value float64)
	KeepToday(ctx context.Context) error
}

// DailyReport tells the operator what the day made, and the days before it: the trader's once the day made what was wanted
// of it, the position monitor's when the scheduler asks for it each evening.
type DailyReport struct {
	Broker     *Broker
	Days       Days
	Milestones []pynum.Number // the balances to reach, the usual ones for none
	Say        func(ctx context.Context, text string) error
	Log        *slog.Logger
}

// MilestonesOf gives the balances the operator wants to reach (reporting.milestones_eur); none for the usual ones.
func MilestonesOf(c *config.Config) []pynum.Number {
	list, _ := c.Value("reporting.milestones_eur").([]any)
	var all []pynum.Number
	for _, one := range list {
		if value, is := pyjson.Kept(one); is {
			all = append(all, value)
		}
	}
	return all
}

// Send makes the report of today and sends it, and keeps the day's figures.
func (r *DailyReport) Send(ctx context.Context) error {
	const lately = 7
	today := pytime.DateOf(time.Now())
	year, _, _ := today.Parts()
	h := message.History{
		Real: map[pytime.Date]float64{}, Best: map[pytime.Date]float64{}, Max: map[pytime.Date]float64{}, Milestones: r.Milestones,
	}
	trades, err := r.Days.ClosedTrades(ctx, pytime.NewDate(year-4, time.January, 1), today)
	if err != nil {
		return err
	}
	for _, one := range trades {
		h.Trades = append(h.Trades, message.ClosedTrade{
			Position: one.PositionID, Direction: one.Direction, Closed: one.ClosedAt, Percent: orZero(one.Percent), Profit: orZero(one.Profit),
		})
	}
	days, err := r.Days.DailyProfits(ctx, today)
	if err != nil {
		return err
	}
	for _, one := range days {
		h.Days = append(h.Days, message.DayProfit{Day: one.Day, Profit: orZero(one.Profit)})
	}
	last, err := r.Days.LastDays(ctx, lately)
	if err != nil {
		return err
	}
	for _, one := range last {
		h.Real[one.Day], h.Best[one.Day], h.Max[one.Day] = one.Real, one.Best, one.AtBest
	}
	value, err := r.Broker.Value(ctx)
	if ctx.Err() != nil {
		return ctx.Err() // the stop cut it: no report goes without its balance
	}
	if err != nil {
		r.Log.Error(fmt.Sprintf("Failed to fetch account balance for daily report: %s", err))
	} else {
		h.Balance = &value
		r.Days.RecordBalance(ctx, today, value)
	}
	report, err := message.NewReport(today, h)
	if err != nil {
		return err
	}
	if err := r.Say(ctx, report.String()); err != nil {
		return err
	}
	if err := r.Days.KeepToday(ctx); err != nil {
		return err
	}
	r.Log.Info("Daily stats sent.")
	return nil
}

func orZero(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}
