// Package portfolio computes what several strategies make together of one account: the days of backtest configurations set
// side by side, each on its share of the account, put back every morning; whether they lose the same days; and which
// configuration would complement another. It computes from what it is given, and changes nothing a run finds.
package portfolio

import (
	"cmp"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Deal is a trade as a portfolio reads it.
type Deal struct {
	Opened, Closed float64 // in seconds
	Long           bool
	Made           float64 // in percent of what its account held that morning
}

// Day is what a strategy made of a session that it tested.
type Day struct {
	Made    float64 // in percent of what its account held that morning, commissions paid
	Deals   []Deal  // as they were opened
	Partial bool    // the recorder missed hours of it
}

// Days are what a run made of each session that it tested, by its day. The account is followed from one trade to the next, as
// a run's projection does it: a trade counts in the day it was bought, whenever it was sold.
func Days(days, trades []*pyjson.Object) map[string]*Day {
	found := map[string]*Day{}
	if len(days) == 0 {
		return found
	}
	ofDay := map[string][]*pyjson.Object{}
	for _, trade := range trades {
		ofDay[trade.Text("day")] = append(ofDay[trade.Text("day")], trade)
	}
	ordered := slices.Clone(days)
	slices.SortStableFunc(ordered, func(a, b *pyjson.Object) int { return cmp.Compare(a.Text("day"), b.Text("day")) })
	account := number(ordered[0].Get("equity")) - number(ordered[0].Get("profit_loss"))
	for _, row := range ordered {
		if row.Get("status") != dayresults.Tested {
			continue
		}
		day, morning, made := &Day{Partial: row.Get("partial") == true}, account, 0.0
		for _, trade := range ofDay[row.Text("day")] {
			profit := number(trade.Get("profit_loss"))
			made += profit
			opened, one := dayresults.MomentOf(trade.In("entry").Get("filled_at"))
			closed, other := dayresults.MomentOf(trade.In("exit").Get("filled_at"))
			if one && other {
				day.Deals = append(day.Deals, Deal{opened, closed, trade.Get("direction") == "long", part(profit, morning)})
			}
		}
		slices.SortStableFunc(day.Deals, func(a, b Deal) int { return cmp.Compare(a.Opened, b.Opened) })
		day.Made, account = part(made, morning), account+made
		found[row.Text("day")] = day
	}
	return found
}

func number(value any) float64 {
	x, _ := pyjson.Real(value)
	return x
}

func part(of, whole float64) float64 {
	if whole <= 0 {
		return 0 // an account that is empty makes nothing more
	}
	return float64(of/whole) * 100
}

// Member is a strategy of a portfolio.
type Member struct {
	ID, Name string
	Share    float64 // of the account, in percent
	Days     map[string]*Day
}

// common are the days that all of them tested, in order.
func common(members ...*Member) []string {
	days := []string{}
	for day := range members[0].Days {
		if !slices.ContainsFunc(members[1:], func(other *Member) bool { return other.Days[day] == nil }) {
			days = append(days, day)
		}
	}
	slices.Sort(days)
	return days
}

// made is what a member made of each of these days, which it all tested.
func (m *Member) made(days []string) []float64 {
	found := make([]float64, len(days))
	for i, day := range days {
		found[i] = m.Days[day].Made
	}
	return found
}

func (m *Member) trades(days []string) int {
	count := 0
	for _, day := range days {
		count += len(m.Days[day].Deals)
	}
	return count
}

// entries are what it bought on these days, as they are paired with another's.
func (m *Member) entries(days []string) []paired.Entry {
	found := []paired.Entry{}
	for _, day := range days {
		for _, deal := range m.Days[day].Deals {
			way := "short"
			if deal.Long {
				way = "long"
			}
			found = append(found, paired.Entry{At: pytime.FromTimestamp(deal.Opened, time.UTC), Direction: way})
		}
	}
	return found
}
