package message

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// History is what the report of a day is made from.
type History struct {
	Trades []ClosedTrade // those closed until that day, from the first day of the fourth year before
	Days   []DayProfit   // every day that closed one
	// What each of the last seven days made in percent, the best it had reached at a close, and what its trades would
	// have made sold at their best.
	Real, Best, Max map[pytime.Date]float64
	Balance         *float64       // what the account is worth, nil when it is not known
	Milestones      []pynum.Number // the balances to reach, in euros: the usual ones when none is given
}

// DayProfit is what the trades closed on a day made, in euros.
type DayProfit struct {
	Day    pytime.Date
	Profit float64
}

var usualMilestones = []pynum.Number{
	pynum.Whole(100_000), pynum.Whole(500_000), pynum.Whole(1_000_000), pynum.Whole(5_000_000), pynum.Whole(10_000_000),
}

// The report goes back so far, and a milestone further ahead than about five years is said to be a projection.
const (
	daysBack, weeksBack, monthsBack, yearsBack = 7, 10, 12, 5
	weeksAhead, monthsAhead                    = 260, 60
)

// Report is the report of a day: what that day made, and all that the account made since it trades.
type Report struct {
	day                 pytime.Date
	streak              streak
	today, longs, short summary
	balance             *float64
	lately              []stretch // the last 7, 30 and 60 days
	days                []dayResult
	weeks               []stretch // the last ones, one without a trade too
	months, years       []stretch // the last ones that had a trade
	traded              bool
	average             struct{ week, month, year float64 } // what each made on average, in percent
	byWeek, byMonth     []milestone
}

// streak is how many of the days that closed a trade made something in a row: until now, and at most.
type streak struct {
	now, longest int
	last         *pytime.Date // the last one that did
}

type dayResult struct {
	day             pytime.Date
	real, best, max float64
}

// milestone is a balance, and the day it is reached if every period makes what they made on average.
type milestone struct {
	balance pynum.Number
	day     pytime.Date
	periods int
	near    bool
}

// NewReport computes the report of a day. It fails when a milestone is so far that the calendar has no day for it.
func NewReport(day pytime.Date, h History) (*Report, error) {
	trades := slices.Clone(h.Trades)
	slices.SortStableFunc(trades, func(a, b ClosedTrade) int {
		return cmp.Or(a.Closed.Compare(b.Closed), cmp.Compare(a.Position, b.Position))
	})
	closed := between(trades, day, day)
	r := &Report{
		day: day, streak: streakOf(h.Days), balance: h.Balance, traded: len(trades) > 0,
		today: summarize(closed), longs: summarize(bought(closed, "long")), short: summarize(bought(closed, "short")),
		weeks:  weekly.last(weeksBack, trades, day),
		months: slices.DeleteFunc(monthly.last(monthsBack, trades, day), stretch.empty),
		years:  slices.DeleteFunc(yearly.last(yearsBack, trades, day), stretch.empty),
	}
	for _, days := range []int{7, 30, 60} {
		from := day.Add(1 - days)
		r.lately = append(r.lately, stretch{summarize(between(trades, from, day)), from})
	}
	for ago := range daysBack {
		at := day.Add(-ago)
		r.days = append(r.days, dayResult{at, h.Real[at], h.Best[at], h.Max[at]})
	}
	r.average.week = weekly.average(trades, day)
	r.average.month = monthly.average(trades, day)
	r.average.year = yearly.average(trades, day)

	balances := h.Milestones
	if len(balances) == 0 {
		balances = usualMilestones
	}
	var err error
	if r.byWeek, err = r.project(balances, r.average.week, weeksAhead, afterWeeks(day)); err != nil {
		return nil, err
	}
	if r.byMonth, err = r.project(balances, r.average.month, monthsAhead, afterMonths(day)); err != nil {
		return nil, err
	}
	return r, nil
}

// afterWeeks is the day so many weeks after another.
func afterWeeks(day pytime.Date) func(int) pytime.Date {
	return func(weeks int) pytime.Date { return day.Add(7 * weeks) }
}

// afterMonths is the first day of the month so many after another's.
func afterMonths(day pytime.Date) func(int) pytime.Date {
	year, month, _ := day.Parts()
	return func(months int) pytime.Date { return pytime.NewDate(year, month+time.Month(months), 1) }
}

func streakOf(days []DayProfit) (s streak) {
	days = slices.Clone(days)
	slices.SortStableFunc(days, func(a, b DayProfit) int { return a.Day.Compare(b.Day) })
	for _, one := range days {
		if one.Profit > 0 {
			s.now++
			s.last = &one.Day
		} else {
			s.now = 0
		}
		s.longest = max(s.longest, s.now)
	}
	return s
}

// project says when each balance over the account's is reached, if a period makes what they made on average. after is
// the day so many periods from now.
func (r *Report) project(balances []pynum.Number, average float64, horizon int, after func(periods int) pytime.Date) ([]milestone, error) {
	if r.balance == nil || *r.balance <= 0 || average <= 0 {
		return nil, nil
	}
	growth := pynum.Log(1 + average/100)
	var found []milestone
	for _, balance := range balances {
		if balance.Float() <= *r.balance {
			continue
		}
		periods := max(1, int(math.Ceil(pynum.Log(balance.Float() / *r.balance)/growth)))
		day := after(periods)
		if year, _, _ := day.Parts(); year > 9999 {
			return nil, fmt.Errorf("year must be in 1..9999, not %d", year)
		}
		found = append(found, milestone{balance, day, periods, periods <= horizon})
	}
	return found, nil
}

// String is the report as it is sent.
func (r *Report) String() string {
	const day = "2006/01/02"
	won := "N/A"
	if r.streak.last != nil {
		won = r.streak.last.Format(day)
	}
	lines := []string{
		"📊 Trading Report | " + r.day.Format(day),
		fmt.Sprintf("🔥 Winning Streak: %d Days (Last win: %s)", r.streak.now, won),
		"",
		"--- 📝 DAILY SUMMARY ---",
		"💰 Net Profit: " + euros(r.today.net),
		fmt.Sprintf("🎯 Win Rate: %s (%dW | %dL | %dBE)", share(r.today.winRate), r.today.wins, r.today.losses, r.today.even),
		"⚖️ Profit Factor: " + factor(r.today.factor),
		"📉 Daily Max Drawdown: " + percent(r.today.drawdown),
	}
	if r.balance != nil {
		lines = append(lines, "💵 Current Account Balance: "+pynum.Grouped(*r.balance, 2)+" €")
	}
	lines = append(lines,
		"",
		"📊 Avg Trade: "+percent(r.today.average),
		"🟩 Avg Win: "+percentIfAny(r.today.averageWin)+" | 🟥 Avg Loss: "+percentIfAny(r.today.averageLoss),
		"📈 Best: "+percent(r.today.best)+" | 📉 Worst: "+percent(r.today.worst),
		"",
		"--- 🔍 BY DIRECTION ---",
	)
	lines = append(lines, direction("🟢 LONGS", r.longs)...)
	lines = append(lines, "")
	lines = append(lines, direction("🔴 SHORTS", r.short)...)

	lines = append(lines, "", "--- 🗓 CUMULATIVE P/L ---")
	for _, one := range r.lately {
		lines = append(lines, fmt.Sprintf("⏱ %2d Days: %8s | %10s (🎯 %7s WR)",
			r.day.Sub(one.from)+1, percent(one.compounded), euros(one.net), share(one.winRate)))
	}
	lines = append(lines, "", "--- 📊 LAST 7 DAYS (Real | Best | Max) ---")
	for _, one := range r.days {
		lines = append(lines, fmt.Sprintf("%s: %8s | %8s | %8s", one.day.Format("01/02"), percent(one.real), percent(one.best), percent(one.max)))
	}
	lines = append(lines, "", "--- 📅 LAST 10 WEEKS ---")
	for _, one := range r.weeks {
		_, week := one.from.ISOWeek()
		lines = append(lines, fmt.Sprintf("W%02d: ", week)+one.line())
	}
	if len(r.months) > 0 {
		lines = append(lines, "", "--- 📅 LAST 12 MONTHS ---")
	}
	for _, one := range r.months {
		lines = append(lines, fmt.Sprintf("%-11s ", one.from.Format("January:"))+one.line())
	}
	if len(r.years) > 0 {
		lines = append(lines, "", "--- 📅 LAST 5 YEARS ---")
	}
	for _, one := range r.years {
		lines = append(lines, one.from.Format("2006: ")+one.line())
	}
	if r.traded {
		lines = append(lines, "", "--- 🚀 AVERAGES & MILESTONES ---")
		lines = append(lines, aligned([][2]string{
			{"📈 Avg P/L per Week:", percent(r.average.week)},
			{"📈 Avg P/L per Month:", percent(r.average.month)},
			{"📈 Avg P/L per Year:", percent(r.average.year)},
		})...)
		lines = append(lines, ahead("Milestones (simu per week) :", r.byWeek)...)
		lines = append(lines, ahead("Milestones (simu per month) :", r.byMonth)...)
	}
	return strings.Join(lines, "\n")
}

func direction(title string, s summary) []string {
	trades := "trades"
	if s.trades == 1 {
		trades = "trade"
	}
	even := ""
	if s.even > 0 {
		even = fmt.Sprintf(" - %dBE", s.even)
	}
	return []string{
		fmt.Sprintf("%s (%d %s | %dW - %dL%s)", title, s.trades, trades, s.wins, s.losses, even),
		"Avg: " + percent(s.average) + " | Max: " + percent(s.best) + " | Min: " + percent(s.worst),
	}
}

func ahead(title string, milestones []milestone) []string {
	if len(milestones) == 0 {
		return nil
	}
	var rows [][2]string
	for _, one := range milestones {
		word := "Proj."
		if one.near {
			word = "Reached"
		}
		rows = append(rows, [2]string{word, pynum.Grouped(one.balance.Float(), 0)})
	}
	lines := []string{"", title}
	for i, row := range aligned(rows) {
		icon := "⏳ "
		if milestones[i].near {
			icon = "🏆 "
		}
		lines = append(lines, icon+row+" €:  "+milestones[i].day.String())
	}
	return lines
}

// aligned puts each word and its value on a line, the values ending one under the other.
func aligned(rows [][2]string) []string {
	widest := 0
	for _, row := range rows {
		widest = max(widest, pytext.Len(row[0])+1+pytext.Len(row[1]))
	}
	var lines []string
	for _, row := range rows {
		lines = append(lines, row[0]+strings.Repeat(" ", widest-pytext.Len(row[0])-pytext.Len(row[1]))+row[1])
	}
	return lines
}

// signed is a figure with its sign, a plus before a gain alone.
func signed(value float64) string {
	if value > 0 {
		return "+" + pynum.Fixed(value, 2)
	}
	return pynum.Fixed(value, 2)
}

func percent(value float64) string { return signed(value) + "%" }
func euros(value float64) string   { return signed(value) + " €" }
func share(value float64) string   { return pynum.Fixed(value, 2) + "%" }

func percentIfAny(value *float64) string {
	if value == nil {
		return "N/A"
	}
	return percent(*value)
}

func factor(value float64) string {
	if math.IsInf(value, 1) {
		return "∞"
	}
	return pynum.Fixed(value, 2)
}

// Object is the report as the admin's page reads it.
func (r *Report) Object() *pyjson.Object {
	var lastWin any
	if r.streak.last != nil {
		lastWin = r.streak.last.String()
	}
	lately := &pyjson.Object{}
	for _, one := range r.lately {
		days := r.day.Sub(one.from) + 1
		lately.Set(fmt.Sprint(days), with(one.object(), "days", days, "start_date", one.from.String(), "end_date", r.day.String()))
	}
	var days, weeks, months, years []*pyjson.Object
	for _, one := range r.days {
		days = append(days, pyjson.Obj("day_date", one.day.String(), "day_key", one.day.Format("2006/01/02"),
			"real", one.real, "best", one.best, "max", one.max))
	}
	for _, one := range r.weeks {
		year, week := one.from.ISOWeek()
		weeks = append(weeks, with(one.object(), "week_start", one.from.String(), "iso_year", year, "iso_week", week,
			"week_label", fmt.Sprintf("W%02d", week)))
	}
	for _, one := range r.months {
		year, month, _ := one.from.Parts()
		months = append(months, with(one.object(), "month_start", one.from.String(), "year", year, "month", int(month),
			"month_label", month.String()))
	}
	for _, one := range r.years {
		year, _, _ := one.from.Parts()
		years = append(years, with(one.object(), "year", year))
	}
	return pyjson.Obj(
		"report_date", r.day.String(),
		"streak", pyjson.Obj("current_streak", r.streak.now, "best_streak", r.streak.longest, "last_win_date", lastWin),
		"daily_summary", r.today.object(),
		"current_balance", pyjson.OrNull(r.balance),
		"by_direction", pyjson.Obj("long", r.longs.object(), "short", r.short.object()),
		"cumulative", lately,
		"last_7_days", days,
		"last_10_weeks", weeks,
		"last_12_months", months,
		"last_5_years", years,
		"has_trade_history", r.traded,
		"averages", pyjson.Obj("weekly_percent", r.average.week, "monthly_percent", r.average.month, "yearly_percent", r.average.year),
		"milestones", pyjson.Obj("weekly", projected(r.byWeek), "monthly", projected(r.byMonth)),
	)
}

func projected(milestones []milestone) []*pyjson.Object {
	var all []*pyjson.Object
	for _, one := range milestones {
		all = append(all, pyjson.Obj("milestone", one.balance, "date", one.day.String(), "periods_needed", one.periods, "within_horizon", one.near))
	}
	return all
}

// with adds members at the end of an object.
func with(object *pyjson.Object, members ...any) *pyjson.Object {
	for key, value := range pyjson.Obj(members...).All() {
		object.Set(key, value)
	}
	return object
}
