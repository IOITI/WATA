package book

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Report gives the figures of a day's report, which Telegram is told each evening, with the account's values recorded so
// far. milestones are the balances to reach; without any, the usual ones.
func (b *Book) Report(ctx context.Context, day pytime.Date, milestones []pynum.Number) (*pyjson.Object, error) {
	year, _, _ := day.Parts()
	trades, err := b.DB.ClosedTrades(ctx, pytime.NewDate(year-4, time.January, 1), day)
	if err != nil {
		return nil, err
	}
	profits, err := b.DB.DailyProfits(ctx, day)
	if err != nil {
		return nil, err
	}
	balances, err := b.Balances(ctx)
	if err != nil {
		return nil, err
	}
	const lately = 7
	last, err := b.DB.LastDays(ctx, lately)
	if err != nil {
		return nil, err
	}
	history := message.History{
		Milestones: milestones, Real: map[pytime.Date]float64{}, Best: map[pytime.Date]float64{}, Max: map[pytime.Date]float64{},
	}
	for _, one := range trades {
		history.Trades = append(history.Trades, message.ClosedTrade{
			Position: one.PositionID, Direction: one.Direction, Closed: one.ClosedAt, Percent: known(one.Percent), Profit: known(one.Profit),
		})
	}
	for _, one := range profits {
		history.Days = append(history.Days, message.DayProfit{Day: one.Day, Profit: known(one.Profit)})
	}
	for _, one := range last {
		history.Real[one.Day], history.Best[one.Day], history.Max[one.Day] = one.Real, one.Best, one.AtBest
	}
	var recorded any
	if len(balances) > 0 {
		newest := balances[len(balances)-1]
		if value, is := newest.Get("total_value").(float64); is {
			history.Balance = &value
		}
		recorded = newest.Get("date_day")
	}
	report, err := message.NewReport(day, history)
	if err != nil {
		return nil, err
	}
	return report.Object().Set("balance_recorded_on", recorded).Set("balance_history", balances), nil
}
