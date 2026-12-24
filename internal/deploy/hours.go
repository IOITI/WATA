package deploy

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Moment is an instant as Docker, a journal or the database writes it: Docker's has nanoseconds, and one without a zone is
// UTC's. It is false for what is none, and for Docker's year 1, a container that never started.
func Moment(text string) (time.Time, bool) {
	if text == "" || strings.HasPrefix(text, "0001-") {
		return time.Time{}, false
	}
	text = strings.ReplaceAll(text, "Z", "+00:00")
	if head, rest, found := strings.Cut(text, "."); found {
		// Six digits of the fraction are kept. Those of what follows it are counted with them, as they always were: an
		// offset other than UTC's is lost, and nothing WATA reads has one.
		digits := strings.Map(func(r rune) rune {
			if r < '0' || r > '9' {
				return -1
			}
			return r
		}, rest)
		text = head + "." + digits[:min(6, len(digits))] + pytext.Tail(rest, pytext.Len(rest)-len(digits))
	}
	moment, _, err := pytime.Parse(text)
	return moment, err == nil
}

// Hours are those WATA trades in on a weekday, on the clocks of a zone.
type Hours struct {
	Zone       *time.Location
	Start, End int
}

// TradingHours reads them from the live rules (market_hours): in the rule's own zone, New York's for one, or in the trading
// one when it names none. Days are always counted in the trading zone.
func TradingHours(config *pyjson.Object) (Hours, error) {
	rule, err := ruleOf(config, "market_hours")
	if err != nil {
		return Hours{}, err
	}
	if rule == nil {
		return Hours{}, &Crash{"KeyError", "'market_hours'"}
	}
	name := rule.Get("timezone")
	if !pyjson.Truthy(name) {
		if name, err = nameOfTheZone(config); err != nil {
			return Hours{}, err
		}
	}
	start, err := hourOf(rule, "trading_start_hour")
	if err != nil {
		return Hours{}, err
	}
	end, err := hourOf(rule, "trading_end_hour")
	if err != nil {
		return Hours{}, err
	}
	zone, err := zoneOf(name)
	return Hours{zone, start, end}, err
}

// Hold says whether a moment falls within them, on a weekday.
func (h Hours) Hold(now float64) bool {
	local := pytime.FromTimestamp(now, h.Zone)
	return !pytime.DateOf(local).Weekend() && h.Start <= local.Hour() && local.Hour() < h.End
}

// MarketOpen says whether a moment is in WATA's hours, on a weekday. Hours that cannot be read count as open.
//
// What waits for the day's close (days traded on paper, nightly runs, downloads) reads this one: it has nothing to do on a
// holiday that it would not do in the evening. A restart and a deploy read MayTrade.
func MarketOpen(config *pyjson.Object, now float64) (bool, error) {
	hours, err := TradingHours(config)
	switch {
	case unanswered(err):
		return true, nil
	case err != nil:
		return false, err
	}
	return hours.Hold(now), nil
}

// ClosedDay is the day of a moment, on the market's clocks, once the hours of that weekday are over. It is "" until then, on a
// weekend, and when the hours cannot be read.
func ClosedDay(config *pyjson.Object, now float64) (string, error) {
	hours, err := TradingHours(config)
	switch {
	case unanswered(err):
		return "", nil
	case err != nil:
		return "", err
	}
	local := pytime.FromTimestamp(now, hours.Zone)
	today := pytime.DateOf(local)
	if today.Weekend() || hours.Hold(now) || local.Hour() < hours.End {
		return "", nil
	}
	return today.String(), nil
}

// MayTrade says whether WATA may take or hold a trade at a moment: its hours, less the days on which the trader takes no
// entry (the configuration's closed dates and the US market's holidays, on the day of the market's clocks), and less what
// follows the close of a day the US market closes early. A holiday is a Sunday with a weekday's name: on Thanksgiving 2026
// the hours alone held eight containers back, with no position open and every entry refused.
//
// What cannot be read counts as open. A nil calendar leaves the hours alone.
func MayTrade(config *pyjson.Object, now float64, days *market.DaysCalendar) (bool, error) {
	hours, err := TradingHours(config)
	switch {
	case unanswered(err):
		return true, nil
	case err != nil || !hours.Hold(now):
		return false, err
	}
	local := pytime.FromTimestamp(now, hours.Zone)
	if closed, err := closedByRule(config, local.Format("02/01/2006")); err != nil || closed {
		return false, err
	}
	if days == nil {
		return true, nil
	}
	today := pytime.DateOf(local)
	if _, closed := days.Closed(today); closed {
		return false, nil
	}
	if early, is := days.EarlyClose(today); is {
		return now < early.Close, nil
	}
	return true, nil
}

// closedByRule says whether a day, DD/MM/YYYY, is one of the configuration's own closed dates.
func closedByRule(config *pyjson.Object, day string) (bool, error) {
	rule, err := ruleOf(config, "market_closed_dates")
	for _, date := range rule.List("market_closed_dates") {
		if pytext.Str(date) == day {
			return true, err
		}
	}
	return false, err
}

// SchedulerJobNear is the scheduler's job due within two minutes of a moment, before or after, said; "" for none.
func SchedulerJobNear(config *pyjson.Object, now float64) (string, error) {
	jobs, err := schedulerJobs(config)
	if err != nil {
		return "", err
	}
	for _, job := range jobs {
		hour, minute, err := clockOf(job.at)
		if err != nil {
			continue
		}
		zone, err := zoneOf(job.zone)
		if err != nil {
			continue
		}
		if hour < 0 || hour > 23 {
			return "", &Crash{"ValueError", fmt.Sprintf("hour must be in 0..23, not %d", hour)}
		}
		if minute < 0 || minute > 59 {
			return "", &Crash{"ValueError", fmt.Sprintf("minute must be in 0..59, not %d", minute)}
		}
		today := pytime.DateOf(pytime.FromTimestamp(now, zone))
		for day := range 3 {
			due := today.Add(day-1).At(hour, minute, 0, zone)
			if math.Abs(pytime.Timestamp(due)-now) <= jobMargin.Seconds() {
				return fmt.Sprintf("%s at %02d:%02d (%s)", job.what, hour, minute, zone), nil
			}
		}
	}
	return "", nil
}

// job is one the scheduler does each day: at what time, on the clocks of which zone, as the configuration has them.
type job struct {
	what     string
	at, zone any
}

// schedulerJobs are those of the scheduler, as it schedules them itself.
func schedulerJobs(config *pyjson.Object) ([]job, error) {
	zone, err := nameOfTheZone(config)
	if err != nil {
		return nil, err
	}
	jobs := []job{{"the daily report", "22:00", zone}, {"the calendars' check", "09:00", zone}}
	day, err := ruleOf(config, "day_trading")
	if err != nil {
		return nil, err
	}
	if closes := day.Get("close_position_time"); pyjson.Truthy(closes) {
		hours, err := ruleOf(config, "market_hours")
		if err != nil {
			return nil, err
		}
		if own := hours.Get("timezone"); pyjson.Truthy(own) {
			zone = own
		}
		jobs = append(jobs, job{"the close of the day", closes, zone})
	}
	return jobs, nil
}

// TradingZone is the zone WATA's days are counted in (trade.config.general.timezone).
func TradingZone(config *pyjson.Object) (*time.Location, error) {
	name, err := nameOfTheZone(config)
	if err != nil {
		return nil, err
	}
	return zoneOf(name)
}

// nameOfTheZone is the trading zone as it is written.
func nameOfTheZone(config *pyjson.Object) (any, error) {
	trade, err := Part(config, "trade")
	if err != nil {
		return nil, err
	}
	settings, err := Part(trade, "config")
	if err != nil {
		return nil, err
	}
	const usual = "Europe/Paris"
	if !settings.Has("general") {
		return usual, nil
	}
	general, is := settings.Get("general").(*pyjson.Object)
	if !is {
		return nil, NoObject(settings.Get("general"))
	}
	if !general.Has("timezone") {
		return usual, nil
	}
	return general.Get("timezone"), nil
}

// ruleOf is what the first trading rule of a type says, nil when there is none.
func ruleOf(config *pyjson.Object, kind string) (*pyjson.Object, error) {
	trade, err := Part(config, "trade")
	if err != nil {
		return nil, err
	}
	rules, err := items(trade.Get("rules"))
	for _, rule := range rules {
		if rule, is := rule.(*pyjson.Object); is && rule.Get("rule_type") == kind {
			settings, err := Part(rule, "rule_config")
			if settings == nil && err == nil {
				settings = &pyjson.Object{} // a rule all the same
			}
			return settings, err
		}
	}
	return nil, err
}

// items are what a value is made of when it is gone through: nothing at all for one that is empty, and texts for a text or an
// object (its letters, its keys), told as one here since none of them is what is looked for.
func items(value any) ([]any, error) {
	if !pyjson.Truthy(value) {
		return nil, nil
	}
	switch value := value.(type) {
	case []any:
		return value, nil
	case string, *pyjson.Object:
		return []any{""}, nil
	}
	return nil, &Crash{"TypeError", fmt.Sprintf("'%s' object is not iterable", pyjson.TypeName(value))}
}

// Part is the object that a key of the configuration holds, nil when it holds nothing there. It is a Crash when it holds
// something else.
func Part(of *pyjson.Object, key string) (*pyjson.Object, error) {
	held := of.Get(key)
	if !pyjson.Truthy(held) {
		return nil, nil
	}
	if object, is := held.(*pyjson.Object); is {
		return object, nil
	}
	return nil, NoObject(held)
}

// NoObject is the Crash of a configuration, or of a part of one, that holds something else than an object.
func NoObject(value any) error {
	return &Crash{"AttributeError", fmt.Sprintf("'%s' object has no attribute 'get'", pyjson.TypeName(value))}
}

// zoneOf is the zone of a name, its capitals included: europe/paris is none on the server.
func zoneOf(name any) (*time.Location, error) {
	text, is := name.(string)
	if !is {
		return nil, &Crash{"TypeError", "expected str, bytes or os.PathLike object, not " + pyjson.TypeName(name)}
	}
	zone, err := pytime.Zone(text)
	if err != nil || zone.String() != text {
		return nil, &Crash{"KeyError", "No time zone found with key " + text}
	}
	return zone, nil
}

// hourOf is an hour of a rule.
func hourOf(rule *pyjson.Object, key string) (int, error) {
	if !rule.Has(key) {
		return 0, &Crash{"KeyError", pytext.Repr(key)}
	}
	return wholeOf(rule.Get(key))
}

// wholeOf is int(value).
func wholeOf(value any) (int, error) {
	if text, is := value.(string); is {
		return whole(text)
	}
	x, is := pyjson.Real(value)
	switch {
	case !is:
		return 0, &Crash{"TypeError", fmt.Sprintf(
			"int() argument must be a string, a bytes-like object or a real number, not '%s'", pyjson.TypeName(value))}
	case math.IsNaN(x):
		return 0, &Crash{"ValueError", "cannot convert float NaN to integer"}
	case math.IsInf(x, 0):
		return 0, &Crash{"OverflowError", "cannot convert float infinity to integer"}
	}
	return int(min(max(x, math.MinInt32), math.MaxInt32)), nil // past every hour and every count there is, all the same
}

// clockOf reads the hour and the minute of "21:55", or of "21:55:30".
func clockOf(at any) (hour, minute int, err error) {
	parts := strings.Split(pytext.Str(at), ":")
	if len(parts) < 2 {
		return 0, 0, &Crash{"ValueError", "not enough values to unpack (expected 2, got 1)"}
	}
	if hour, err = whole(parts[0]); err != nil {
		return 0, 0, err
	}
	minute, err = whole(parts[1])
	return hour, minute, err
}

var figures = regexp.MustCompile(`^[+-]?[0-9]+(_[0-9]+)*$`)

// whole is int(text).
func whole(text string) (int, error) {
	digits := pytext.Strip(text)
	if !figures.MatchString(digits) {
		return 0, &Crash{"ValueError", "invalid literal for int() with base 10: " + pytext.Repr(text)}
	}
	n, _ := strconv.ParseInt(strings.ReplaceAll(digits, "_", ""), 10, 32) // the nearest there is, for one past them
	return int(n), nil
}
