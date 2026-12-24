// Package hours reads of config.json when WATA trades, and on which clocks its days are counted: once for the whole console,
// as what holds a deploy back reads them.
package hours

import (
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Trading are the hours WATA trades in on a weekday, on the clocks of a zone.
type Trading struct{ deploy.Hours }

// Of reads the live rules' (market_hours): on the clocks of the zone the rule names, New York's for one, or else of the
// trading zone, which days are always counted in.
func Of(config *pyjson.Object) (Trading, error) {
	hours, err := deploy.TradingHours(config)
	return Trading{hours}, err
}

// Hold says whether a moment is within them, on a weekday.
func (t Trading) Hold(now time.Time) bool { return t.Hours.Hold(pytime.Timestamp(now)) }

// DayOver is the newest weekday whose hours are over at a moment: the day a debrief is of, and the last one a backtest made
// again each evening goes to.
func (t Trading) DayOver(now time.Time) pytime.Date {
	local := now.In(t.Zone)
	today := pytime.DateOf(local)
	if !today.Weekend() && local.Hour() >= t.End {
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
	open, err := deploy.MarketOpen(config, pytime.Timestamp(now))
	return err != nil || open
}

// Timezone is the name of the zone WATA's days are counted in (trade.config.general.timezone), as it is written.
func Timezone(config *pyjson.Object) string {
	general := config.In("trade").In("config").In("general")
	if general.Has("timezone") {
		return pytext.Str(general.Get("timezone"))
	}
	return "Europe/Paris"
}

// Zone is that zone.
func Zone(config *pyjson.Object) (*time.Location, error) { return deploy.TradingZone(config) }
