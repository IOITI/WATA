// Package hours reads of config.json the hours WATA trades in, for what the AI agent starts by itself: the timezone days
// are counted in (trade.config.general.timezone), and the hours of the market_hours rule, in their own timezone when
// they give one.
package hours

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Timezone is the trading timezone: the one WATA's days are counted in.
func Timezone(config *pyjson.Object) string {
	general := config.In("trade").In("config").In("general")
	if general.Has("timezone") {
		return pytext.Str(general.Get("timezone"))
	}
	return "Europe/Paris"
}

// Zone loads the trading timezone.
func Zone(config *pyjson.Object) (*time.Location, error) { return pytime.Zone(Timezone(config)) }

// Trading are the hours of the market_hours rule.
type Trading struct {
	Zone       *time.Location
	Start, End int
}

// Of reads the hours; an error without a market_hours rule, or one that says no hours.
func Of(config *pyjson.Object) (Trading, error) {
	for _, rule := range config.In("trade").Objects("rules") {
		if rule.Get("rule_type") != "market_hours" {
			continue
		}
		said := rule.In("rule_config")
		name := Timezone(config)
		if pyjson.Truthy(said.Get("timezone")) {
			name = pytext.Str(said.Get("timezone"))
		}
		var found Trading
		for _, hour := range []struct {
			key  string
			into *int
		}{{"trading_start_hour", &found.Start}, {"trading_end_hour", &found.End}} {
			value := said.Get(hour.key)
			if number, is := pyjson.Real(value); is {
				*hour.into = int(number)
				continue
			}
			text, _ := value.(string)
			number, err := strconv.Atoi(pytext.Strip(text))
			if err != nil {
				return Trading{}, fmt.Errorf("'%s'", hour.key)
			}
			*hour.into = number
		}
		zone, err := pytime.Zone(name)
		found.Zone = zone
		return found, err
	}
	return Trading{}, errors.New("'market_hours'")
}

// Within says whether a moment falls in the hours, on a weekday.
func (t Trading) Within(now time.Time) bool {
	local := now.In(t.Zone)
	return !pytime.DateOf(local).Weekend() && t.Start <= local.Hour() && local.Hour() < t.End
}

// DebriefedDay is the newest weekday whose trading hours are over: today once its end hour passed, else the one before.
func DebriefedDay(config *pyjson.Object, now time.Time) (pytime.Date, error) {
	trading, err := Of(config)
	if err != nil {
		return pytime.Date{}, err
	}
	local := now.In(trading.Zone)
	day := pytime.DateOf(local)
	if !day.Weekend() && local.Hour() >= trading.End {
		return day, nil
	}
	for day = day.Add(-1); day.Weekend(); day = day.Add(-1) {
	}
	return day, nil
}
