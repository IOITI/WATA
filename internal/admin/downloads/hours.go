package downloads

import (
	"errors"
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Hours are those WATA trades in on a weekday, on the clocks of a zone.
type Hours struct {
	Zone       *time.Location
	Start, End int
}

// TradingHours are the live rules' (market_hours): on the clocks of the zone the rule names, New York's for one, or else of
// the trading zone, which days are always counted in.
func TradingHours(config *pyjson.Object) (Hours, error) {
	for _, rule := range config.In("trade").Objects("rules") {
		if rule.Get("rule_type") != "market_hours" {
			continue
		}
		own := rule.In("rule_config")
		start, errStart := whole(own.Get("trading_start_hour"))
		end, errEnd := whole(own.Get("trading_end_hour"))
		zone, errZone := TradingZone(config)
		if named := own.Get("timezone"); pyjson.Truthy(named) {
			zone, errZone = zoneNamed(named)
		}
		return Hours{zone, start, end}, errors.Join(errStart, errEnd, errZone)
	}
	return Hours{}, errors.New("the configuration has no market_hours rule")
}

// TradingZone is the zone WATA's days are counted in (trade.config.general.timezone).
func TradingZone(config *pyjson.Object) (*time.Location, error) {
	name := any("Europe/Paris")
	if general := config.In("trade").In("config").In("general"); general.Has("timezone") {
		name = general.Get("timezone")
	}
	return zoneNamed(name)
}

func zoneNamed(name any) (*time.Location, error) {
	text, _ := name.(string)
	zone, err := pytime.Zone(text)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, pytext.ReprOf(name))
	}
	return zone, nil
}

// Hold says whether a moment is within them, on a weekday.
func (h Hours) Hold(now time.Time) bool {
	local := now.In(h.Zone)
	return !pytime.DateOf(local).Weekend() && h.Start <= local.Hour() && local.Hour() < h.End
}

// DayOver is the newest weekday whose hours are over at a moment: the day a debrief is of, and the last one a backtest made
// again each evening goes to.
func (h Hours) DayOver(now time.Time) pytime.Date {
	local := now.In(h.Zone)
	today := pytime.DateOf(local)
	if !today.Weekend() && local.Hour() >= h.End {
		return today
	}
	return WeekdayBefore(today)
}

// WeekdayBefore is the newest weekday before a day.
func WeekdayBefore(day pytime.Date) pytime.Date {
	for day = day.Add(-1); day.Weekend(); {
		day = day.Add(-1)
	}
	return day
}

// MarketOpen says whether a moment is in WATA's hours, on a weekday. What cannot be read counts as open: the downloads, the
// research export and the paper days wait for it to be closed.
func MarketOpen(config *pyjson.Object, now time.Time) bool {
	hours, err := TradingHours(config)
	return err != nil || hours.Hold(now)
}
