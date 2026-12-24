package rules

import (
	"slices"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Hours are when a new position may be opened on a day of the market: the market_hours and market_closed_dates rules,
// and the US market's own days.
type Hours struct {
	Zone       *time.Location // the clock these hours are read on
	Start, End int            // from an hour of the day until another
	Risky      market.Clock   // and none from this one to the end of the day
	Closed     []string       // the days without trading the operator set, DD/MM/YYYY
	Days       *market.DaysCalendar
}

// HoursFrom reads them from the two rules. They are read on the trading clock, unless market_hours names another.
func HoursFrom(marketHours, closedDates *pyjson.Object, trading *time.Location) (Hours, error) {
	whole := func(key string) int {
		n, _ := pyjson.Kept(marketHours.Get(key))
		return int(n.Float())
	}
	h := Hours{
		Zone: trading, Start: whole("trading_start_hour"), End: whole("trading_end_hour"),
		Risky: market.Clock{Hour: whole("risky_trading_start_hour"), Minute: whole("risky_trading_start_minute")}, Days: market.Days(),
	}
	for _, day := range closedDates.List("market_closed_dates") {
		if text, is := day.(string); is {
			h.Closed = append(h.Closed, text)
		}
	}
	var err error
	if name := marketHours.Text("timezone"); name != "" {
		h.Zone, err = pytime.Zone(name)
	}
	return h, err
}

// Open says whether the market is open to WATA at a moment, by its days and its hours alone: what a service that watches
// itself asks between two signals. What else keeps an entry from being taken is Entry's.
func (h *Hours) Open(now time.Time) bool {
	local := now.In(h.Zone)
	today := pytime.DateOf(local)
	if today.Weekend() || slices.Contains(h.Closed, local.Format("02/01/2006")) {
		return false
	}
	if h.Days != nil {
		if _, is := h.Days.Closed(today); is {
			return false
		}
	}
	return h.Start <= local.Hour() && local.Hour() < h.End
}
