package trading

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// indexStands is how old the index's newest price may be for a distance to be said from it. The feed writes ten seconds at
// a time.
const indexStands = time.Minute

// The names of what sells by the clock.
const (
	endOfDay      = "end_of_day"
	beforeRelease = "release"
)

// sales are what WATA sells a position on: the exits of config.json, what the day has made, the next sale by the clock, and
// the index a turbo is knocked out by.
type sales struct {
	exits rules.Exits
	day   float64
	clock *pyjson.Object
	index *indexPrice // nil while none is recorded, or none lately
}

// indexPrice is what the index stood at, between its bid and its ask, and when.
type indexPrice struct {
	price float64
	at    time.Time
}

// level is where a position is sold: what sells it there, and its result there, in percent of the price paid.
type level struct {
	why     string
	percent float64
}

// open are the positions held now, each with where WATA sells it.
func (p *Pages) open(ctx context.Context, now time.Time) ([]*pyjson.Object, error) {
	held, err := p.Book.OpenPositions(ctx)
	if err != nil || len(held) == 0 {
		return held, err
	}
	sold, err := p.sales(ctx, now)
	if err != nil {
		return nil, err
	}
	for _, position := range held {
		position.Set("exits", pyjson.ObjectOrNull(sold.of(position)))
	}
	return held, nil
}

// sales reads them as they are now, nil while config.json cannot be read: where a position is sold is not known then, and
// the position is listed all the same.
func (p *Pages) sales(ctx context.Context, now time.Time) (*sales, error) {
	written, err := p.Written()
	if err != nil {
		return nil, nil //nolint:nilerr // the Configuration page says what is wrong with it
	}
	s, epic := configuredSales(written, now)
	if s == nil {
		return nil, nil
	}
	if s.day, err = p.Book.DB.PercentToday(ctx); err != nil {
		return nil, err
	}
	s.index, err = p.indexNow(ctx, epic, now)
	return s, err
}

// configuredSales is what config.json says of them, by which the position monitor sells from its next start, and the
// Capital.com instrument of the index, "" when none is followed.
func configuredSales(written *pyjson.Object, now time.Time) (s *sales, epic string) {
	live := settings.Live(written, nil)
	set, err := live.Rules()
	if err != nil {
		return nil, ""
	}
	s = &sales{exits: set.Exits}
	if sale, err := market.ParseClock(live.CloseAt); err == nil {
		s.clock = byClock(&set.Entry, sale, now)
	}
	return s, live.IndexEpic
}

// indexNow is the index as the Capital.com feed last wrote it, nil when that is not of now.
func (p *Pages) indexNow(ctx context.Context, epic string, now time.Time) (*indexPrice, error) {
	if epic == "" {
		return nil, nil
	}
	last, err := p.Book.DB.Object(ctx, `
            SELECT b.ts, b.bid_close, b.ask_close
            FROM capital_instrument i JOIN capital_bar_10s b ON b.instrument_id = i.id
            WHERE i.epic = $1 AND b.ts >= $2
            ORDER BY b.ts DESC
            LIMIT 1`, epic, now.Add(-indexStands))
	if last == nil || err != nil {
		return nil, err
	}
	began, _ := last.Get("ts").(time.Time)
	bid, hasBid := pyjson.Number(last.Get("bid_close"))
	ask, hasAsk := pyjson.Number(last.Get("ask_close"))
	if !hasBid || !hasAsk {
		return nil, nil
	}
	return &indexPrice{price: (bid + ask) / 2, at: began.Add(10 * time.Second)}, nil
}

// byClock is when what is held is next sold whatever its price: at the end of the day, or before a US release while WATA
// sells before them. It is due from that moment on, and through the night until the next day's hours begin.
func byClock(entry *rules.Entry, sale market.Clock, now time.Time) *pyjson.Object {
	hours, moment := &entry.Hours, pytime.Timestamp(now)
	local := now.In(hours.Zone)
	day := pytime.DateOf(local)
	if local.Hour() < hours.Start {
		day = day.Add(-1)
	}
	at, why, release := hours.Days.SaleMoment(day, sale, hours.Zone, hours.End), endOfDay, any(nil)
	if news := entry.News; news != nil && news.FlattenMinutesBefore > 0 {
		if window, ahead := news.NextWindow(entry.Releases, moment); ahead {
			if flat := window.Release.Moment - float64(news.FlattenMinutesBefore*60); flat < at {
				at, why, release = flat, beforeRelease, window.Release.Kind
			}
		}
	}
	return pyjson.Obj("at", pytime.FromTimestamp(at, time.UTC), "why", why, "release", release, "due", moment >= at)
}

// of is where a position is sold, nil when that cannot be said.
func (s *sales) of(position *pyjson.Object) *pyjson.Object {
	if s == nil {
		return nil
	}
	opened, priced := pyjson.Number(position.Get("position_open_price"))
	if !priced || opened <= 0 {
		return nil
	}
	var best *float64
	if reached, is := pyjson.Number(position.Get("position_max_performance_percent")); is {
		best = &reached
	}
	shown := func(l *level) any {
		if l == nil {
			return nil
		}
		price := rules.Exit{Percent: l.percent}.Level(opened)
		return pyjson.Obj("why", l.why, "percent", l.percent, "price", pynum.Round(price, 4))
	}
	trailing, target := s.trailing(best), s.dayTarget()
	falls, rises := s.nearest(trailing, target)
	return pyjson.Obj(
		"falls_to", shown(falls), "rises_to", shown(rises),
		"stop_loss", shown(s.stopLoss()),
		"take_profit", shown(s.takeProfit()),
		"trailing", pyjson.Obj(
			"on", s.exits.Trailing.On, "activation_percent", s.exits.Trailing.Activation, "drawdown_percent", s.exits.Trailing.Drawdown,
			"sells_at", shown(trailing), // null until its best result has armed it
		),
		"day_target", pyjson.Obj("target_percent", s.exits.DayTarget, "sells_at", shown(target)),
		"by_clock", pyjson.ObjectOrNull(s.clock),
		"knock_out", pyjson.ObjectOrNull(s.knockOut(position)),
	)
}

// nearest are the two results a position is sold at, falling and rising: whatever is met first. Of two at one result, the
// monitor says the stop-loss, and the take-profit.
func (s *sales) nearest(trailing, target *level) (falls, rises *level) {
	falls, rises = s.stopLoss(), s.takeProfit()
	if trailing != nil && (falls == nil || trailing.percent > falls.percent) {
		falls = trailing
	}
	if target != nil && (rises == nil || target.percent < rises.percent) {
		rises = target
	}
	return falls, rises
}

// The exits are asked one at a time of the monitor's own rule, the others out of reach.
func unreached() rules.Exits {
	return rules.Exits{StopLoss: pynum.Real(math.Inf(-1)), TakeProfit: pynum.Real(math.Inf(1))}
}

func (s *sales) stopLoss() *level {
	alone := unreached()
	alone.StopLoss = s.exits.StopLoss
	return first(&alone, alone.StopLoss.Float(), falling, nil, nil)
}

func (s *sales) takeProfit() *level {
	alone := unreached()
	alone.TakeProfit = s.exits.TakeProfit
	return first(&alone, alone.TakeProfit.Float(), rising, nil, nil)
}

// trailing is nil until the position's best result has armed it.
func (s *sales) trailing(best *float64) *level {
	if best == nil {
		return nil
	}
	alone := unreached()
	alone.Trailing = s.exits.Trailing
	return first(&alone, *best-alone.Trailing.Drawdown.Float(), falling, best, nil)
}

// dayTarget is the result at which the position, added to what the day has made, reaches the day's target.
func (s *sales) dayTarget() *level {
	gained := 1 + s.day/100
	if gained <= 0 {
		return nil
	}
	alone := unreached()
	alone.DayTarget = s.exits.DayTarget
	return first(&alone, ((1+alone.DayTarget.Float()/100)/gained-1)*100, rising, nil, &s.day)
}

// How a threshold is met, a hundredth of a percent at a time.
const (
	falling = -0.01
	rising  = 0.01
)

// first is the first result that sells, going towards a threshold, nil when none does. A result is known to the hundredth of
// a percent, and what adds it to the day's rounds too: near the threshold, the rule itself says where it is crossed.
func first(exits *rules.Exits, threshold, towards float64, best, day *float64) *level {
	for step := -2.0; step <= 2; step++ {
		result := pynum.Round(threshold+float64(step*towards), 2)
		if exit, sold := exits.Decide(result, best, day); sold {
			return &level{why: exit.Kind, percent: result}
		}
	}
	return nil
}

// knockOut is the index's level at which a position's turbo is worth nothing, as its name says it, and how far the index is
// from it, null while the index is not known. nil for a name that says none: one is read only where the name gives the
// position's own way, since a number stands at the same place in other names ("... NASDAQ 100 Turbo").
func (s *sales) knockOut(position *pyjson.Object) *pyjson.Object {
	description, _ := position.Get("instrument_name").(string)
	action, _ := position.Get("action").(string)
	name, is := message.ReadTurboName(description)
	if !is || !strings.EqualFold(name.Direction, action) {
		return nil
	}
	at, err := strconv.ParseFloat(name.Level, 64)
	if err != nil {
		return nil
	}
	if s.index == nil {
		return pyjson.Obj("level", at, "index", nil, "index_at", nil, "points", nil, "percent", nil)
	}
	points := s.index.price - at
	if action == "short" {
		points = -points
	}
	return pyjson.Obj("level", at, "index", pynum.Round(s.index.price, 2), "index_at", s.index.at,
		"points", pynum.Round(points, 1), "percent", pynum.Round(points/s.index.price*100, 2))
}

// ifSoldNow is what the day would have made were everything held sold at its last bid, each on what the one before left:
// nil while nothing is held, or while one has no price yet.
func ifSoldNow(day float64, held []*pyjson.Object) any {
	results := []float64{day}
	for _, position := range held {
		result, known := pyjson.Number(position.Get("live_performance_percent"))
		if !known {
			return nil
		}
		results = append(results, result)
	}
	if len(results) == 1 {
		return nil
	}
	return rules.Compounded(results)
}
