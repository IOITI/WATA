package book

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// What a backtest is asked for with, beside what WATA traded: the signals a rule raised, and what was recorded of the
// prices on each day.

// traderColumns are what the trader wrote of a signal that was sent to it.
const traderColumns = "decided_at, outcome, reason, position_id"

// RaisedBy are the signals with an action that a rule raised on some days, the first one first, each with what the trader
// made of it (trader, nil for one it never received). There are so many at most: the newest.
func (b *Book) RaisedBy(ctx context.Context, rule string, days Days, most int) ([]*pyjson.Object, error) {
	var which clauses
	which.add("s.rule_id = %s", which.give(rule))
	which.add("s.action IS NOT NULL")
	which.within("s.raised_at", days, b.Zone)
	rows, err := b.signalsRaised(ctx, which, min(max(most, 1), mostReplayed))
	if err != nil {
		return nil, err
	}
	slices.Reverse(rows)
	return rows, nil
}

func (b *Book) signalsRaised(ctx context.Context, which clauses, most int) ([]*pyjson.Object, error) {
	names := strings.Split(traderColumns, ", ")
	traders := make([]string, len(names))
	for i, name := range names {
		traders[i] = fmt.Sprintf("j.%s AS trader__%s", name, name)
	}
	rows, err := b.DB.Objects(ctx, fmt.Sprintf(`
            SELECT %s, %s
            FROM ta_signal s
            LEFT JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
            %s
            ORDER BY s.raised_at DESC, s.id DESC
            LIMIT %d`, columns("s.", signalColumns), strings.Join(traders, ", "), which.where(), most), which.given...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		trader := &pyjson.Object{}
		for _, name := range names {
			trader.Set(name, row.Get("trader__"+name))
			row.Delete("trader__" + name)
		}
		row.Set("trader", nil)
		if trader.Get("decided_at") != nil {
			row.Set("trader", trader)
		}
	}
	return rows, nil
}

// Raised are the signals the TA engine raised on some days, live or shadow, the newest first, each with what the trader
// made of it; one rule's when rule is not "". There are so many at most.
func (b *Book) Raised(ctx context.Context, rule string, days Days, most int) ([]*pyjson.Object, error) {
	var which clauses
	which.within("s.raised_at", days, b.Zone)
	if rule != "" {
		which.add("s.rule_id = %s", which.give(rule))
	}
	return b.signalsRaised(ctx, which, min(max(most, 1), mostRows))
}

// TurboDay is what the price recorder kept of an indice's turbos on a day, those of one direction.
type TurboDay struct {
	Day         pytime.Date
	Direction   string
	Turbos      int64
	First, Last time.Time // of their bars
}

// TurboDays are those of an indice, long and short, over some days. Each turbo's bars are reached through their key: two
// probes for each turbo and day.
func (b *Book) TurboDays(ctx context.Context, indice string, first, last pytime.Date) ([]TurboDay, error) {
	type counted struct {
		Day         time.Time
		Direction   string
		Turbos      int64
		First, Last time.Time
	}
	rows, err := postgres.IfMade(postgres.Rows[counted](ctx, b.DB, `
            WITH days AS (
                SELECT d::date AS day,
                       (d::timestamp AT TIME ZONE $2) AS day_start,
                       ((d + interval '1 day')::timestamp AT TIME ZONE $2) AS day_end
                FROM generate_series($3::date, $4::date, interval '1 day') AS d
            )
            SELECT days.day, i.direction, count(*) AS turbos, min(b.first_ts) AS first_ts, max(b.last_ts) AS last_ts
            FROM days
            JOIN price_instrument i
              ON i.role = 'turbo' AND i.indice = $1 AND i.barrier IS NOT NULL AND i.direction IN ('long', 'short')
             AND i.first_seen_at < days.day_end AND i.last_seen_at >= days.day_start - interval '1 day'
            CROSS JOIN LATERAL (
                SELECT (SELECT ts FROM price_bar_10s
                        WHERE instrument_id = i.id AND ts >= days.day_start AND ts < days.day_end
                        ORDER BY ts ASC LIMIT 1) AS first_ts,
                       (SELECT ts FROM price_bar_10s
                        WHERE instrument_id = i.id AND ts >= days.day_start AND ts < days.day_end
                        ORDER BY ts DESC LIMIT 1) AS last_ts
            ) b
            WHERE b.first_ts IS NOT NULL
            GROUP BY days.day, i.direction
            ORDER BY days.day, i.direction`, indice, b.Zone.String(), first.String(), last.String()))
	days := make([]TurboDay, len(rows))
	for i, row := range rows {
		days[i] = TurboDay{pytime.DateOf(row.Day), row.Direction, row.Turbos, row.First, row.Last}
	}
	return days, err
}

// Listened is how many ten seconds of each day the price recorder listened to quotes in.
func (b *Book) Listened(ctx context.Context, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return b.byDay(ctx, "count(*) FILTER (WHERE feed_ok)", "price_recorder_coverage WHERE ts >= $1 AND ts < $2", first, last)
}

// RecorderBars is how many ten-second bars of an instrument the price recorder kept of each day.
func (b *Book) RecorderBars(ctx context.Context, instrument int64, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return b.byDay(ctx, "count(*)", "price_bar_10s WHERE ts >= $1 AND ts < $2 AND instrument_id = $4", first, last, instrument)
}

// FeedBars is how many of an epic the Capital.com feed kept.
func (b *Book) FeedBars(ctx context.Context, epic string, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return b.byDay(ctx, "count(*)", "capital_bar_10s WHERE ts >= $1 AND ts < $2 AND instrument_id = (SELECT id FROM capital_instrument WHERE epic = $4)",
		first, last, epic)
}

// byDay counts the rows of a table over some days, by the day of the trading timezone that their ts falls on: from is told
// the first moment of those days, the one that ends them, the zone, then what else it is given.
func (b *Book) byDay(ctx context.Context, counted, from string, first, last pytime.Date, given ...any) (map[pytime.Date]int64, error) {
	type row struct {
		Day   time.Time
		Count int64
	}
	given = append([]any{first.Localize(0, 0, 0, b.Zone), last.Add(1).Localize(0, 0, 0, b.Zone), b.Zone.String()}, given...)
	rows, err := postgres.IfMade(postgres.Rows[row](ctx, b.DB, "SELECT (ts AT TIME ZONE $3)::date, "+counted+" FROM "+from+" GROUP BY 1", given...))
	days := make(map[pytime.Date]int64, len(rows))
	for _, one := range rows {
		days[pytime.DateOf(one.Day)] = one.Count
	}
	return days, err
}
