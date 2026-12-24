package downloads

import (
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Hours are those WATA trades in on a weekday, on the clocks of a zone: read as what holds a deploy back reads them.
type Hours struct{ deploy.Hours }

// TradingHours are the live rules' (market_hours): on the clocks of the zone the rule names, New York's for one, or else of
// the trading zone, which days are always counted in.
func TradingHours(config *pyjson.Object) (Hours, error) {
	hours, err := deploy.TradingHours(config)
	return Hours{hours}, err
}

// TradingZone is the zone WATA's days are counted in (trade.config.general.timezone).
func TradingZone(config *pyjson.Object) (*time.Location, error) { return deploy.TradingZone(config) }

// Hold says whether a moment is within them, on a weekday.
func (h Hours) Hold(now time.Time) bool { return h.Hours.Hold(pytime.Timestamp(now)) }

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
	open, err := deploy.MarketOpen(config, pytime.Timestamp(now))
	return err != nil || open
}
