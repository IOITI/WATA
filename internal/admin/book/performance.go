package book

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// ended is a trade that is over, on the day of the trading timezone it was closed.
type ended struct {
	On              time.Time
	Direction, Name *string
	Percent, Euros  *float64
}

// Day is what the trades closed on a day made.
type Day struct {
	Day     pytime.Date
	Figures Figures
	Total   float64 // in euros, with all that was made before it
	Percent float64 // each trade on what the one before left
}

// Figures are those of some trades. An amount that comes from nothing is the whole number 0, as Python writes it.
type Figures struct {
	Trades, Won, Lost int
	Euros             pynum.Number
	Average           *float64 // of their results in percent, nil without a trade
}

// Performance is what WATA's trades made over some days.
type Performance struct {
	All         Figures
	Days        []Day
	byDirection []direction
	byTurbo     []turbo
}

type direction struct {
	name string
	Figures
}

type turbo struct {
	name, direction string
	trades          int
	euros           pynum.Number
}

// Performance counts the trades closed on some days.
func (b *Book) Performance(ctx context.Context, days Days) (*Performance, error) {
	which := clauses{given: []any{b.Zone.String()}, all: []string{"position_status = 'Closed'", "execution_time_close IS NOT NULL"}}
	const day = "(execution_time_close AT TIME ZONE $1)::date"
	if days.From != nil {
		which.add("%s >= %s::date", day, which.give(days.From.String()))
	}
	if days.To != nil {
		which.add("%s <= %s::date", day, which.give(days.To.String()))
	}
	trades, err := postgres.Rows[ended](ctx, b.DB, "SELECT "+day+`, action, instrument_name, position_total_performance_percent, position_profit_loss
            FROM turbo_data_position `+which.where()+" ORDER BY execution_time_close ASC, position_id ASC", which.given...)
	if err != nil {
		return nil, err
	}
	before := 0.0
	if days.From != nil { // the total goes on from all that was made before these days
		sum, err := postgres.Rows[struct{ Euros float64 }](ctx, b.DB, `
            SELECT COALESCE(SUM(position_profit_loss), 0)
            FROM turbo_data_position
            WHERE position_status = 'Closed' AND execution_time_close IS NOT NULL AND `+day+" < $2::date", b.Zone.String(), days.From.String())
		if err != nil {
			return nil, err
		}
		if x := sum[0].Euros; !math.IsNaN(x) && !math.IsInf(x, 0) {
			before = x
		}
	}
	return performanceOf(trades, before), nil
}

func performanceOf(trades []ended, before float64) *Performance {
	p := &Performance{}
	p.All, _ = figuresOf(trades)
	total := before
	for _, group := range grouped(trades, func(t *ended) pytime.Date { return pytime.DateOf(t.On) }) {
		figures, euros := figuresOf(group.trades)
		total += euros
		percents := make([]float64, len(group.trades))
		for i := range group.trades {
			percents[i] = known(group.trades[i].Percent)
		}
		p.Days = append(p.Days, Day{group.of, figures, pynum.Round(total, 2), rules.Compounded(percents)})
	}
	for _, group := range grouped(trades, func(t *ended) string { return orUnknown(t.Direction) }) {
		figures, _ := figuresOf(group.trades)
		p.byDirection = append(p.byDirection, direction{group.of, figures})
	}
	slices.SortFunc(p.byDirection, func(a, b direction) int { return cmp.Compare(a.name, b.name) })
	type named struct{ name, direction string }
	for _, group := range grouped(trades, func(t *ended) named { return named{orUnknown(t.Name), orUnknown(t.Direction)} }) {
		figures, _ := figuresOf(group.trades)
		p.byTurbo = append(p.byTurbo, turbo{group.of.name, group.of.direction, figures.Trades, figures.Euros})
	}
	slices.SortStableFunc(p.byTurbo, func(a, b turbo) int { return cmp.Compare(a.euros.Float(), b.euros.Float()) })
	return p
}

// figuresOf counts some trades. euros is what they made before it is rounded.
func figuresOf(trades []ended) (f Figures, euros float64) {
	var sum, percents pynum.Accumulator
	some := false
	for i := range trades {
		percent, made := known(trades[i].Percent), known(trades[i].Euros)
		percents.Add(percent)
		sum.Add(made)
		some = some || made != 0
		switch {
		case percent > 0:
			f.Won++
		case percent < 0:
			f.Lost++
		}
	}
	f.Trades, euros = len(trades), sum.Sum()
	if some {
		f.Euros = pynum.Real(pynum.Round(euros, 2))
	}
	if f.Trades > 0 {
		f.Average = new(pynum.Round(percents.Sum()/float64(f.Trades), 2))
	}
	return f, euros
}

// known is a figure, 0 when it was not recorded or is no number.
func known(x *float64) float64 {
	if x == nil || math.IsNaN(*x) || math.IsInf(*x, 0) {
		return 0
	}
	return *x
}

func orUnknown(name *string) string {
	if name == nil || *name == "" {
		return "unknown"
	}
	return *name
}

type group[K comparable] struct {
	of     K
	trades []ended
}

// grouped puts trades together, the groups in the order their first ones come.
func grouped[K comparable](trades []ended, key func(*ended) K) []group[K] {
	var groups []group[K]
	places := map[K]int{}
	for i := range trades {
		of := key(&trades[i])
		place, is := places[of]
		if !is {
			place = len(groups)
			places[of] = place
			groups = append(groups, group[K]{of: of})
		}
		groups[place].trades = append(groups[place].trades, trades[i])
	}
	return groups
}

func (f *Figures) object(o *pyjson.Object) *pyjson.Object {
	return o.Set("trade_count", f.Trades).Set("win_count", f.Won).Set("loss_count", f.Lost).Set("profit_loss", f.Euros)
}

// Daily are the days as the pages read them.
func (p *Performance) Daily() []*pyjson.Object {
	days := make([]*pyjson.Object, len(p.Days))
	for i := range p.Days {
		day := &p.Days[i]
		days[i] = day.Figures.object(pyjson.Obj("day_date", day.Day)).Set("cumulative_profit_loss", day.Total).Set("performance_percent", day.Percent)
	}
	return days
}

// Object is how the Performance page reads it.
func (p *Performance) Object() *pyjson.Object {
	var best, worst *Day
	winning := 0
	for i := range p.Days {
		day := &p.Days[i]
		made := day.Figures.Euros.Float()
		if made > 0 {
			winning++
		}
		if best == nil || made > best.Figures.Euros.Float() {
			best = day
		}
		if worst == nil || made < worst.Figures.Euros.Float() {
			worst = day
		}
	}
	short := func(day *Day) any {
		if day == nil {
			return nil
		}
		return pyjson.Obj("day_date", day.Day, "profit_loss", day.Figures.Euros)
	}
	var rate any
	if p.All.Trades > 0 {
		rate = pynum.Round(100*float64(p.All.Won)/float64(p.All.Trades), 2)
	}
	directions := make([]*pyjson.Object, len(p.byDirection))
	for i, one := range p.byDirection {
		directions[i] = one.object(pyjson.Obj("action", one.name)).Set("average_percent", pyjson.OrNull(one.Average))
	}
	turbos := make([]*pyjson.Object, len(p.byTurbo))
	for i, one := range p.byTurbo {
		turbos[i] = pyjson.Obj("instrument_name", one.name, "action", one.direction, "trade_count", one.trades, "profit_loss", one.euros)
	}
	return pyjson.Obj(
		"summary", pyjson.Obj(
			"trade_count", p.All.Trades, "win_count", p.All.Won, "loss_count", p.All.Lost, "win_rate", rate, "profit_loss", p.All.Euros,
			"trading_days", len(p.Days), "winning_days", winning, "average_trade_percent", pyjson.OrNull(p.All.Average),
			"best_day", short(best), "worst_day", short(worst),
		),
		"daily", p.Daily(), "by_action", directions, "by_instrument", turbos,
	)
}
