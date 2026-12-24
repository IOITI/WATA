package backtest

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/regimes"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// trade makes the accounts trade the days, one at a time.
func (r *run) trade(ctx context.Context) error {
	entries := map[pytime.Date]int{}
	for day, events := range r.cells[0].events {
		for _, event := range events {
			if simulated.Enters(event.Action) {
				entries[day]++
			}
		}
	}
	// What kind of day each was is read in the rules' trading hours, on the clocks they are written in: New York's, say.
	clocks, err := pytime.Zone(r.settings.MarketZone())
	if err != nil {
		return err
	}
	hoursOf := func(day pytime.Date) regimes.Hours {
		return regimes.HoursOf(day, clocks, int(r.settings.StartHour.Float()), int(r.settings.EndHour.Float()))
	}
	news, before := market.News(), 0.0
	for back := 1; back <= 5 && before == 0; back++ {
		day := r.days[0].Add(-back)
		start, end := recorded.Bounds(day, r.zone)
		asset, err := r.asset(ctx, start, end)
		if err != nil {
			return err
		}
		before, _ = hoursOf(day).Close(asset)
	}
	for i, date := range r.days {
		if err := r.progress.at("days", i, len(r.days), date); err != nil {
			return err
		}
		start, end := recorded.Bounds(date, r.zone)
		day, err := r.turbos.Day(ctx, r.indice, date, start, end)
		if err != nil {
			return err
		}
		if day.Asset, err = r.asset(ctx, start, end); err != nil {
			return err
		}
		// The index the position monitor follows between the turbos' quotes: what a frozen quote is priced from, what tells a
		// knock-out, and what the monitor judges on between quotes when an account does.
		if r.settings.IndexEpic != "" {
			rows, err := r.rows(ctx, "capital", r.settings.IndexEpic, start, end)
			if postgres.Failed(err) {
				return err
			}
			if err == nil { // or else on the turbos' quotes alone
				day.Index = recorded.NewIndex(rows)
			}
		}
		r.tradeDay(day, entries[date])
		shape := regimes.Of(day.Asset, before, date, hoursOf(date), news.On(date))
		r.shapes[date.String()] = shape
		if last, known := hoursOf(date).Close(day.Asset); known && last != 0 {
			before = last
		}
	}
	// What is still to be sold when the run ends was never quoted again: said unresolved, on the last day.
	for _, one := range r.cells {
		one.account.Finish()
	}
	if r.chance != nil {
		r.chance.finish()
	}
	r.typeDays()
	return nil
}

func (r *run) tradeDay(day *recorded.Day, entries int) {
	date := day.Date
	for _, one := range r.cells {
		made := one.account.Trade(day, slices.Concat(one.events[date], one.closing[date]))
		switch {
		case made.Long+made.Short > 0 && (!r.scripts() || r.bars[made.Day] > 0):
			made.Status = simulated.Tested
		case made.Long+made.Short > 0:
			made.Status = simulated.NoBars
		case date.Weekend():
			made.Status = simulated.MarketClosed
		default:
			made.Status = simulated.NoTurbos
		}
		if r.scripts() {
			made.StrategyBars = new(r.bars[made.Day])
		}
	}
	first := r.cells[0]
	if r.chance != nil && first.account.Days[len(first.account.Days)-1].Status == simulated.Tested {
		r.chance.trade(day, entries, first.closing[date])
	}
	if r.edge != nil {
		r.edge.Add(date.String(), day.Asset, first.events[date])
	}
}

// asset gives the ten-second closes of the chart's asset over a day, noted beside each trade. It is nil when they cannot be
// read, unless it is the database that failed.
func (r *run) asset(ctx context.Context, start, end int64) (*recorded.Asset, error) {
	chart := r.chart()
	if chart.Len() == 0 {
		return nil, nil
	}
	named, _ := chart.Get("asset").(*pyjson.Object)
	provider, _ := named.Get("provider").(string)
	key, _ := named.Get("key").(string)
	rows, err := r.rows(ctx, provider, key, start, end)
	if postgres.Failed(err) {
		return nil, err
	}
	if err != nil {
		return nil, nil //nolint:nilerr // an index that cannot be read is none, as Python has it
	}
	side := bars.BidSide
	if chart.Get("side") == "ask" {
		side = bars.AskSide
	}
	return recorded.NewAsset(rows, side), nil
}

// typeDays gives each day the type of its session, as the admin's Market days has it, which hands it over when a run starts.
// A run made by hand has none, and its days no shape.
func (r *run) typeDays() {
	if kinds, err := jsonfile.Object(r.folder.path(regimes.KindsFile)); err == nil {
		if days, is := kinds.Get("days").(*pyjson.Object); is {
			r.kinds = kinds
			for day, shape := range r.shapes {
				shape.Kind, _ = days.Get(day).(*pyjson.Object)
			}
		}
	}
	said := map[string]*pyjson.Object{}
	for day, shape := range r.shapes {
		said[day] = shape.Object()
	}
	for _, one := range r.cells {
		for _, day := range one.account.Days {
			day.Regime = said[day.Day]
		}
	}
	// The releases the run keeps entries away from, or those a day is known by.
	calendar, kinds, rule := market.News(), market.DefaultKinds, r.settings.NewsRule()
	if rule != nil {
		kinds = rule.Kinds
	}
	first, last := r.days[0], r.days[len(r.days)-1]
	if until, known := calendar.KnownUntil(kinds); known {
		r.newsUntil = &until
		if until.Before(last) {
			r.warnings = append(r.warnings, fmt.Sprintf("The macro calendar ends on %s: later days have no news marked", until))
		}
	}
	if rule == nil {
		return
	}
	var newer []string
	for _, kind := range kinds {
		if since, known := calendar.KnownFrom([]string{kind}); known && first.Before(since) {
			newer = append(newer, kind)
		}
	}
	if len(newer) > 0 {
		since, _ := calendar.KnownFrom(newer)
		r.warnings = append(r.warnings, fmt.Sprintf(
			"The macro calendar knows %s from %s on: the days before keep no window around them", strings.Join(newer, ", "), since,
		))
	}
}
