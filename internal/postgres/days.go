package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// The days: what the positions closed on one came to, which the entry rules, the daily report and the dashboard read.
//
// A day is one of UTC. The containers have no zone of their own: today is the day of their clocks, and the server reads
// the day of a moment in its own zone, UTC too. The trading day is Paris's: the two part for an hour or two at midnight,
// when nothing trades.

func today() pytime.Date { return pytime.DateOf(pytime.Now()) }

// TradesToday counts the positions opened today.
func (db *DB) TradesToday(ctx context.Context) (int, error) {
	count, _, err := one(ctx, db, pgx.RowTo[int], `
            SELECT COUNT(*) FROM turbo_data_position
            WHERE execution_time_open::date = $1::date
            `, today().String())
	return count, err
}

// PercentToday is the result of the positions closed today, in percent, each on what the one before left.
func (db *DB) PercentToday(ctx context.Context) (float64, error) { return db.percentOf(ctx, today()) }

func (db *DB) percentOf(ctx context.Context, day pytime.Date) (float64, error) {
	results, err := all(ctx, db, percent, `
            SELECT position_total_performance_percent
            FROM turbo_data_position
            WHERE position_status = 'Closed'
              AND execution_time_close::date = $1::date
            `, day.String())
	return rules.Compounded(results), err
}

// ResultsToday are the results of the positions closed today, in percent, in the order they closed: the day's breakers
// count them.
func (db *DB) ResultsToday(ctx context.Context) ([]float64, error) {
	return all(ctx, db, percent, `
            SELECT position_total_performance_percent
            FROM turbo_data_position
            WHERE position_status = 'Closed'
              AND execution_time_close::date = $1::date
            ORDER BY execution_time_close, position_id
            `, today().String())
}

// ProfitToday is what the positions closed today made, in the account's currency.
func (db *DB) ProfitToday(ctx context.Context) (float64, error) {
	made, _, err := one(ctx, db, pgx.RowTo[float64], `
            SELECT COALESCE(SUM(position_profit_loss), 0.0)::float8 FROM turbo_data_position
            WHERE position_status = 'Closed'
              AND execution_time_close::date = $1::date
            `, today().String())
	return made, err
}

// percent reads a row of one result: a position without one counts for 0.
func percent(row pgx.CollectableRow) (float64, error) {
	var kept *float64
	err := row.Scan(&kept)
	return orZero(kept), err
}

func orZero(x *float64) float64 {
	if x == nil {
		return 0
	}
	return *x
}

// DayFigures are the figures of the positions closed on a day, all of them or those of a direction.
type DayFigures struct {
	Day                      string // 2026/12/23
	Direction                string
	Trades                   int
	Average, Highest, Lowest *float64 // of their results, in percent
	Profit                   *float64
}

// FiguresToday are those of the positions closed today: a row for all of them, then one for each direction. There is none
// before the first is closed.
func (db *DB) FiguresToday(ctx context.Context) (together, byDirection []DayFigures, err error) {
	together, err = all(ctx, db, func(row pgx.CollectableRow) (f DayFigures, err error) {
		err = row.Scan(&f.Day, &f.Trades, &f.Average, &f.Highest, &f.Lowest, &f.Profit)
		return f, err
	}, `
            SELECT
                to_char(execution_time_close, 'YYYY/MM/DD') AS day_date,
                COUNT(*) AS position_count,
                AVG(position_total_performance_percent) AS avg_percent,
                MAX(position_total_performance_percent) AS max_percent,
                MIN(position_total_performance_percent) AS min_percent,
                SUM(position_profit_loss) AS sum_profit
            FROM turbo_data_position
            WHERE position_status = 'Closed'
              AND execution_time_close::date = $1::date
            GROUP BY day_date
            ORDER BY day_date DESC
            `, today().String())
	if err != nil {
		return nil, nil, err
	}
	byDirection, err = all(ctx, db, func(row pgx.CollectableRow) (f DayFigures, err error) {
		err = row.Scan(&f.Day, (*orNull)(&f.Direction), &f.Trades, &f.Average, &f.Highest, &f.Lowest, &f.Profit)
		return f, err
	}, `
            SELECT
                to_char(execution_time_close, 'YYYY/MM/DD') AS day_date,
                action,
                COUNT(*) AS position_count,
                AVG(position_total_performance_percent) AS avg_percent,
                MAX(position_total_performance_percent) AS max_percent,
                MIN(position_total_performance_percent) AS min_percent,
                SUM(position_profit_loss) AS sum_profit
            FROM turbo_data_position
            WHERE position_status = 'Closed'
              AND execution_time_close::date = $1::date
            GROUP BY day_date, action
            ORDER BY day_date DESC, action ASC
            `, today().String())
	return together, byDirection, err
}

// ClosedTrade is a closed position, as the daily report counts it.
type ClosedTrade struct {
	PositionID, Direction string
	Percent, Best         *float64 // its result, and the best it reached
	Profit                *float64
	ClosedAt              time.Time
}

// ClosedTrades are the positions closed from a day to another, both included, in the order they closed.
func (db *DB) ClosedTrades(ctx context.Context, from, to pytime.Date) ([]ClosedTrade, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (c ClosedTrade, err error) {
		err = row.Scan((*orNull)(&c.Direction), &c.PositionID, &c.Percent, &c.Best, &c.Profit, &c.ClosedAt)
		return c, err
	}, `
            SELECT
                action,
                position_id,
                position_total_performance_percent AS performance_percent,
                position_max_performance_percent AS max_performance_percent,
                position_profit_loss AS profit_loss,
                execution_time_close
            FROM turbo_data_position
            WHERE position_status = 'Closed' AND execution_time_close::date >= $1::date AND execution_time_close::date <= $2::date
            ORDER BY execution_time_close ASC, position_id ASC
            `, from.String(), to.String())
}

// DayProfit is what the positions closed on a day made.
type DayProfit struct {
	Day    pytime.Date
	Profit *float64 // nil when none of them has one
	Trades int
}

// DailyProfits are those of every day a position was closed on, up to a day, the first one first.
func (db *DB) DailyProfits(ctx context.Context, to pytime.Date) ([]DayProfit, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (p DayProfit, err error) {
		var day time.Time
		err = row.Scan(&day, &p.Profit, &p.Trades)
		p.Day = pytime.DateOf(day)
		return p, err
	}, `
            SELECT
                execution_time_close::date AS day_date,
                SUM(position_profit_loss) AS sum_profit,
                COUNT(*) AS trade_count
            FROM turbo_data_position
            WHERE position_status = 'Closed' AND execution_time_close::date <= $1::date
            GROUP BY execution_time_close::date
            ORDER BY day_date ASC
            `, to.String())
}

// DayPercents are the results of the positions closed on a day, each on what the one before left, in percent.
type DayPercents struct {
	Day    pytime.Date
	Real   float64
	Best   float64 // the highest they stood at once one was closed: under 0 on a day that never rose above it
	AtBest float64 // had each been sold at the best it reached
}

// LastDays are the results of the last days, today first; a day without a closed position is at 0.
//
// One query for all of them, where the Python asks one for each figure of each day; and in the order in which they closed,
// where the Python asks for none: its best is that of the order in which the table gives them.
func (db *DB) LastDays(ctx context.Context, days int) ([]DayPercents, error) {
	type closed struct {
		day          time.Time
		result, best *float64
	}
	last := today()
	rows, err := all(ctx, db, func(row pgx.CollectableRow) (c closed, err error) {
		err = row.Scan(&c.day, &c.result, &c.best)
		return c, err
	}, `
            SELECT execution_time_close::date AS day, position_total_performance_percent, position_max_performance_percent
            FROM turbo_data_position
            WHERE position_status = 'Closed'
              AND execution_time_close::date > $1::date
              AND execution_time_close::date <= $2::date
            ORDER BY execution_time_close, position_id
            `, last.Add(-days).String(), last.String())
	if err != nil {
		return nil, err
	}
	results, bests := map[pytime.Date][]float64{}, map[pytime.Date][]float64{}
	for _, c := range rows {
		day := pytime.DateOf(c.day)
		results[day] = append(results[day], orZero(c.result))
		bests[day] = append(bests[day], orZero(c.best))
	}
	found := make([]DayPercents, days)
	for i := range found {
		day := last.Add(-i)
		found[i] = DayPercents{
			Day: day, Real: rules.Compounded(results[day]), Best: highestStood(results[day]), AtBest: rules.Compounded(bests[day]),
		}
	}
	return found, nil
}

// highestStood is the highest the results stood at, each on what the one before left, once the first is counted; 0
// without any.
func highestStood(results []float64) float64 {
	if len(results) == 0 {
		return 0
	}
	value := 1.0
	highest := 1 + results[0]/100
	for _, result := range results {
		value *= 1 + result/100
		if value > highest { // not max, for which a result that is no number would be the highest
			highest = value
		}
	}
	return pynum.Round((highest-1)*100, 2)
}

// KeepToday writes what today came to, for good: a day that has its row keeps it.
func (db *DB) KeepToday(ctx context.Context) error {
	type made struct {
		money  float64
		trades int
	}
	day := today()
	sum, _, err := one(ctx, db, func(row pgx.CollectableRow) (m made, err error) {
		err = row.Scan(&m.money, &m.trades)
		return m, err
	}, `
            SELECT
                COALESCE(SUM(position_profit_loss), 0.0) AS money_made_real,
                COUNT(position_id) AS trade_number_real
            FROM turbo_data_position
            WHERE position_status = 'Closed'
              AND execution_time_close::date = $1::date
            `, day.String())
	if err != nil {
		return err
	}
	result, err := db.percentOf(ctx, day)
	if err != nil {
		return err
	}
	_, err = db.exec(ctx, `
            INSERT INTO trade_performance (date_day, perf_day_real, money_made_real, trade_number_real, max_perf_day_simulated)
            VALUES ($1, $2, $3, $4, NULL)
            ON CONFLICT (date_day) DO NOTHING
            `, day.String(), result, sum.money, sum.trades)
	return err
}
