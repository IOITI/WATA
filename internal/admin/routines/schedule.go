package routines

import (
	"regexp"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// How often a routine comes back.
const (
	TradingDay = "trading_day" // each trading day, once its hours are over
	Week       = "week"        // a weekday (0 Monday) at HH:MM of the trading timezone
)

var clockTime = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)\n?$`)

// whole is a number that is an integer and no boolean.
func whole(value any) (int64, bool) {
	if _, is := value.(bool); is {
		return 0, false
	}
	return pyjson.Whole(value)
}

func checkedSchedule(value any) (*pyjson.Object, error) {
	schedule, is := value.(*pyjson.Object)
	if !is || (schedule.Get("every") != TradingDay && schedule.Get("every") != Week) {
		return nil, refuse.Invalidf("A routine comes back each trading day, or each week")
	}
	if schedule.Get("every") == TradingDay {
		return pyjson.Obj("every", TradingDay), nil
	}
	weekday, is := whole(schedule.Get("weekday"))
	if !is || weekday < 0 || weekday > 6 {
		return nil, refuse.Invalidf("A weekly routine names its weekday, 0 for Monday to 6 for Sunday")
	}
	at, is := schedule.Get("time").(string)
	if !is || !clockTime.MatchString(at) {
		return nil, refuse.Invalidf("A weekly routine names its time, HH:MM")
	}
	return pyjson.Obj("every", Week, "weekday", schedule.Get("weekday"), "time", at), nil
}

// weekly is the day of this week a weekly schedule names, and its moment then.
type weekly struct {
	zone         *time.Location
	weekday      int // 0 Monday
	hour, minute int
}

func weeklyOf(schedule, config *pyjson.Object) (weekly, error) {
	zone, err := hours.Zone(config)
	if err != nil {
		return weekly{}, err
	}
	at := clockTime.FindStringSubmatch(schedule.Text("time"))
	weekday, is := whole(schedule.Get("weekday"))
	if at == nil || !is {
		return weekly{}, refuse.Invalidf("A weekly routine names its weekday and its time")
	}
	hour, _ := strconv.Atoi(at[1])
	minute, _ := strconv.Atoi(at[2])
	return weekly{zone: zone, weekday: int(weekday), hour: hour, minute: minute}, nil
}

func monday0(day pytime.Date) int { return (int(day.Weekday()) + 6) % 7 }

func modulo(a, b int) int { return ((a % b) + b) % b }

// DueMoment is when a routine's latest turn came, at or before now: the end of the newest weekday's trading hours that
// is over, or this week's (else last week's) weekday and time in the trading timezone. False when there is none.
func DueMoment(schedule, config *pyjson.Object, now time.Time) (time.Time, bool, error) {
	if schedule.Get("every") == TradingDay {
		trading, err := hours.Of(config)
		if err != nil {
			return time.Time{}, false, err
		}
		day := pytime.DateOf(now.In(trading.Zone))
		for range 8 {
			end := day.At(trading.End, 0, 0, trading.Zone)
			if !day.Weekend() && !end.After(now) {
				return end, true, nil
			}
			day = day.Add(-1)
		}
		return time.Time{}, false, nil
	}
	week, err := weeklyOf(schedule, config)
	if err != nil {
		return time.Time{}, false, err
	}
	today := pytime.DateOf(now.In(week.zone))
	day := today.Add(-modulo(monday0(today)-week.weekday, 7))
	moment := day.At(week.hour, week.minute, 0, week.zone)
	if moment.After(now) {
		moment = day.Add(-7).At(week.hour, week.minute, 0, week.zone)
	}
	return moment, true, nil
}

func stamp(at time.Time) string { return at.UTC().Format(pytime.Zulu) }

// NextTurn is when a routine next comes back, for the pages (the market's close then may still hold it back), "" when
// there is none: a week's day and time on the trading timezone's clock, whichever way it changed in between.
func NextTurn(schedule, config *pyjson.Object, now time.Time) (string, error) {
	if schedule.Get("every") == Week {
		week, err := weeklyOf(schedule, config)
		if err != nil {
			return "", err
		}
		today := pytime.DateOf(now.In(week.zone))
		day := today.Add(modulo(week.weekday-monday0(today), 7))
		moment := day.At(week.hour, week.minute, 0, week.zone)
		if !moment.After(now) {
			moment = day.Add(7).At(week.hour, week.minute, 0, week.zone)
		}
		return stamp(moment), nil
	}
	trading, err := hours.Of(config)
	if err != nil {
		return "", err
	}
	day := pytime.DateOf(now.In(trading.Zone))
	for range 8 {
		end := day.At(trading.End, 0, 0, trading.Zone)
		if !day.Weekend() && end.After(now) {
			return stamp(end), nil
		}
		day = day.Add(1)
	}
	return "", nil
}
