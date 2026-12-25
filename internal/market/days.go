package market

import (
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

//go:embed data/us_market_calendar.csv
var daysFile string

const (
	closedAllDay = "closed"
	earlyClose   = "early_close"
)

// Day is a day the US market is closed, or closes early.
type Day struct {
	Day  pytime.Date
	Name string
	// Close is when an early close comes; 0 for a day closed all day.
	Close   float64
	NewYork string // the hour of an early close, in New York
}

// DaysCalendar holds the days the US stock market is closed or closes early: Nasdaq, where the Nasdaq 100 is listed,
// keeps NYSE's days. It holds whole years: past Until nothing is known, and the days are traded as ordinary ones.
type DaysCalendar struct {
	Digest string
	Until  pytime.Date // the 31 December of its last year
	byDay  map[pytime.Date]Day
}

// Days is the calendar the program was built with.
var Days = sync.OnceValue(func() *DaysCalendar {
	calendar, err := ReadDays(daysFile)
	if err != nil {
		panic("market: the calendar of US market days: " + err.Error())
	}
	return calendar
})

// ReadDays reads a calendar of market days.
func ReadDays(content string) (*DaysCalendar, error) {
	rows, err := table(content)
	if err != nil {
		return nil, err
	}
	c := &DaysCalendar{Digest: digest(content), byDay: map[pytime.Date]Day{}}
	last := 0
	for _, row := range rows {
		kind, clock := row["kind"], row["close_new_york"]
		if kind != closedAllDay && kind != earlyClose {
			return nil, fmt.Errorf("us_market_calendar: %s is %s, neither %s nor %s", row["date"], pytext.Repr(kind), closedAllDay, earlyClose)
		}
		if (kind == earlyClose) != (clock != "") {
			return nil, fmt.Errorf("us_market_calendar: %s: an early close has a time, a closed day none", row["date"])
		}
		date, err := pytime.ParseDate(row["date"])
		if err != nil {
			return nil, err
		}
		day := Day{Day: date, Name: row["name"], NewYork: clock}
		if clock != "" {
			if day.Close, err = inNewYork(date, clock); err != nil {
				return nil, err
			}
		}
		c.byDay[date] = day
		year, _, _ := date.Parts()
		last = max(last, year)
	}
	if last > 0 {
		c.Until = pytime.NewDate(last, time.December, 31)
	}
	return c, nil
}

// All are the days it holds, the first one first.
func (c *DaysCalendar) All() []Day {
	return slices.SortedFunc(maps.Values(c.byDay), func(a, b Day) int { return a.Day.Compare(b.Day) })
}

// Closed is the day, when the US market is closed on it.
func (c *DaysCalendar) Closed(day pytime.Date) (Day, bool) {
	found, known := c.byDay[day]
	return found, known && found.Close == 0
}

// EarlyClose is the day, when the US market closes early on it.
func (c *DaysCalendar) EarlyClose(day pytime.Date) (Day, bool) {
	found, known := c.byDay[day]
	return found, known && found.Close != 0
}

// Upkeep is what to say of the calendar from 30 days before its last known day, "" before.
func (c *DaysCalendar) Upkeep(today pytime.Date) string {
	if len(c.byDay) == 0 {
		return "The calendar of US market days is empty: holidays and early closes are not known"
	}
	switch left := c.Until.Sub(today); {
	case left > warnDays:
		return ""
	case left < 0:
		return fmt.Sprintf("The calendar of US market days ended on %s: holidays and early closes "+
			"are not known since. Add the next year to internal/market/data/us_market_calendar.csv, then deploy", c.Until)
	default:
		return fmt.Sprintf("The calendar of US market days ends on %s, in %d day(s): add the next "+
			"year to internal/market/data/us_market_calendar.csv, then deploy", c.Until, left)
	}
}

// NewYorkDay is the market's day at a moment.
func NewYorkDay(moment float64) pytime.Date {
	return pytime.DateOf(pytime.FromTimestamp(moment, newYork))
}

// Clock is an hour and a minute of the day, as the configuration gives them.
type Clock struct{ Hour, Minute int }

// ParseClock reads "21:55".
func ParseClock(text string) (Clock, error) {
	hour, minute, err := clockTime(text)
	return Clock{hour, minute}, err
}

// before is how many minutes it is before an hour o'clock of the same day.
func (c Clock) before(hour int) int { return hour*60 - (c.Hour*60 + c.Minute) }

// EntriesEnd is when entries stop on a day that closes early: as long before its early close as the risky minutes
// start before a normal end of day, endHour o'clock.
func (d Day) EntriesEnd(endHour int, riskyStart Clock) float64 {
	return d.Close - float64(riskyStart.before(endHour)*60)
}

// SaleMoment is when what is held is sold on a day of zone: at sale, or on a day the US market closes early, as long
// before its early close as sale is before endHour o'clock.
func (c *DaysCalendar) SaleMoment(day pytime.Date, sale Clock, zone *time.Location, endHour int) float64 {
	if early, is := c.EarlyClose(day); is {
		return early.Close - float64(sale.before(endHour)*60)
	}
	return float64(day.Localize(sale.Hour, sale.Minute, 0, zone).Unix())
}

// ClosedRefusal is what the trader says of an entry on a day the US market is closed.
func (d Day) ClosedRefusal() string {
	return fmt.Sprintf("Breaking trading rule : Today, %s, the US market is closed (%s).", d.Day, d.Name)
}

// EarlyCloseRefusal is what the trader says of an entry after the end of entries of a day that closes early.
func (d Day) EarlyCloseRefusal(entriesEnd float64, trading *time.Location) string {
	return fmt.Sprintf("Breaking trading rule: the US market closes early today (%s, %s): no entry from %s.",
		d.Name, clockAt(d.Close, trading), clockAt(entriesEnd, trading))
}
