package message

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// ClosedTrade is a trade that is over, as the report counts it. A result the database does not hold counts as 0.
type ClosedTrade struct {
	Position        string // its id: of two closed at the same moment, the lower one comes first
	Direction       string // long or short
	Closed          time.Time
	Percent, Profit float64
}

func (t ClosedTrade) day() pytime.Date { return pytime.DateOf(t.Closed) }

// summary is what some trades made together.
type summary struct {
	trades, wins, losses, even int
	winRate                    float64
	average                    float64
	averageWin, averageLoss    *float64 // nil without one
	best, worst                float64
	net                        float64
	factor                     float64 // the profits over the losses: +Inf without a loss
	drawdown                   float64 // the deepest fall from the highest, one trade after the other
	compounded                 float64
}

// summarize counts trades in the order they were closed.
func summarize(trades []ClosedTrade) summary {
	s := summary{trades: len(trades), compounded: compounded(trades), drawdown: drawdown(trades)}
	var all, won, lost, net, profits, losses pynum.Accumulator
	for i, trade := range trades {
		made := trade.Percent
		all.Add(made)
		switch {
		case made > 0:
			s.wins++
			won.Add(made)
		case made < 0:
			s.losses++
			lost.Add(made)
		default:
			s.even++
		}
		if i == 0 || made > s.best {
			s.best = made
		}
		if i == 0 || made < s.worst {
			s.worst = made
		}
		net.Add(trade.Profit)
		profits.Add(max(trade.Profit, 0))
		losses.Add(min(trade.Profit, 0))
	}
	s.net = pynum.Round(net.Sum(), 2)
	mean := func(of *pynum.Accumulator, count int) *float64 {
		if count == 0 {
			return nil
		}
		value := of.Sum() / float64(count)
		return &value
	}
	s.averageWin, s.averageLoss = mean(&won, s.wins), mean(&lost, s.losses)
	if s.trades > 0 {
		s.average = *mean(&all, s.trades)
		s.winRate = float64(s.wins) / float64(s.trades) * 100
	}
	switch gross, loss := profits.Sum(), math.Abs(losses.Sum()); {
	case loss != 0:
		s.factor = gross / loss
	case gross > 0:
		s.factor = math.Inf(1)
	}
	return s
}

// object is the summary as the admin's page reads it, where what has no end is null.
func (s summary) object() *pyjson.Object {
	var net any = s.net
	if s.trades == 0 {
		net = 0 // Python's sum of nothing is a whole number
	}
	var factor any
	if !math.IsInf(s.factor, 0) {
		factor = s.factor
	}
	return pyjson.Obj(
		"wins", s.wins, "losses", s.losses, "break_even", s.even, "total", s.trades, "win_rate", s.winRate,
		"avg_trade", s.average, "avg_win", orNull(s.averageWin), "avg_loss", orNull(s.averageLoss),
		"best_trade", s.best, "worst_trade", s.worst, "trade_count", s.trades, "net_profit", net, "profit_factor", factor,
		"max_drawdown", s.drawdown, "compounded_percent", s.compounded,
	)
}

func orNull(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

// compounded is what trades made one after the other, each with all that the one before left, in percent.
func compounded(trades []ClosedTrade) float64 {
	equity := 1.0
	for _, trade := range trades {
		multiplier := 1 + trade.Percent/100
		if multiplier <= 0 {
			return -100
		}
		equity *= multiplier
	}
	return pynum.Round((equity-1)*100, 2)
}

// drawdown is the deepest fall from the highest the trades had reached, in percent, 0 or less.
func drawdown(trades []ClosedTrade) float64 {
	equity, highest, deepest := 1.0, 1.0, 0.0
	for _, trade := range trades {
		multiplier := 1 + trade.Percent/100
		if multiplier <= 0 {
			return -100
		}
		equity *= multiplier
		highest = max(highest, equity)
		deepest = min(deepest, (equity/highest-1)*100)
	}
	return pynum.Round(deepest, 2)
}

// period is a stretch of the calendar trades are counted over: a week, a month, a year.
type period struct {
	// start is the first day of the one a day is in.
	start func(day pytime.Date) pytime.Date
	// longest is how many days it has at most: so many after its start, the next one has begun.
	longest int
}

var (
	weekly = period{func(day pytime.Date) pytime.Date {
		sinceMonday := (int(day.Weekday()) + 6) % 7
		return day.Add(-sinceMonday)
	}, 7}
	monthly = period{func(day pytime.Date) pytime.Date {
		year, month, _ := day.Parts()
		return pytime.NewDate(year, month, 1)
	}, 31}
	yearly = period{func(day pytime.Date) pytime.Date {
		year, _, _ := day.Parts()
		return pytime.NewDate(year, time.January, 1)
	}, 366}
)

// next is the first day of the period after the one that starts on a day.
func (p period) next(start pytime.Date) pytime.Date { return p.start(start.Add(p.longest)) }

// split are the trades of each period that has one, by its first day.
func (p period) split(trades []ClosedTrade) map[pytime.Date][]ClosedTrade {
	of := map[pytime.Date][]ClosedTrade{}
	for _, trade := range trades {
		start := p.start(trade.day())
		of[start] = append(of[start], trade)
	}
	return of
}

// stretch is what the trades of a stretch of days made.
type stretch struct {
	summary
	from pytime.Date
}

func (s stretch) empty() bool { return s.trades == 0 }

// line is the end of a stretch's line in the report, after its name.
func (s stretch) line() string {
	return fmt.Sprintf("%8s (%10s) | 🎯 %7s", percent(s.compounded), euros(s.net), share(s.winRate))
}

// last are the last periods until the one of a day, the latest first.
func (p period) last(count int, trades []ClosedTrade, until pytime.Date) []stretch {
	of := p.split(trades)
	start := p.start(until)
	var found []stretch
	for range count {
		found = append(found, stretch{summarize(of[start]), start})
		start = p.start(start.Add(-1))
	}
	return found
}

// average is what a period made on average, in percent, from the first trade's to the one of a day: a period without a
// trade made nothing.
func (p period) average(trades []ClosedTrade, until pytime.Date) float64 {
	if len(trades) == 0 || trades[0].day().After(until) {
		return 0
	}
	of := p.split(trades)
	var made []float64
	for start := p.start(trades[0].day()); !start.After(until); start = p.next(start) {
		made = append(made, compounded(of[start]))
	}
	return pynum.Round(pynum.Sum(made)/float64(len(made)), 2)
}

// bought are the trades of one direction, long or short.
func bought(trades []ClosedTrade, direction string) []ClosedTrade {
	var of []ClosedTrade
	for _, trade := range trades {
		if strings.ToLower(trade.Direction) == direction {
			of = append(of, trade)
		}
	}
	return of
}

// between are the trades closed from a day until another, both included.
func between(trades []ClosedTrade, from, until pytime.Date) []ClosedTrade {
	var of []ClosedTrade
	for _, trade := range trades {
		if day := trade.day(); !day.Before(from) && !day.After(until) {
			of = append(of, trade)
		}
	}
	return of
}
