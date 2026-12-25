// Package markettest gives the tests that hold the Go to the Python's answers the calendars those were given on. The Go's go
// on (internal/market/data); the Python's stay as they were when it was left (src/trade/data). Only tests import it.
package markettest

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/reference"
)

// Pythons puts the Python's calendars in the place of the program's until the test ends.
func Pythons(t *testing.T) {
	t.Helper()
	news, err := market.ReadNews(reference.File(t, "src/trade/data/macro_calendar.csv"))
	if err != nil {
		t.Fatal(err)
	}
	days, err := market.ReadDays(reference.File(t, "src/trade/data/us_market_calendar.csv"))
	if err != nil {
		t.Fatal(err)
	}
	ourNews, ourDays := market.News, market.Days
	t.Cleanup(func() { market.News, market.Days = ourNews, ourDays })
	market.News = func() *market.NewsCalendar { return news }
	market.Days = func() *market.DaysCalendar { return days }
}

var words = strings.NewReplacer(
	"Add the next ones to internal/market/data/macro_calendar.csv", "Update it (python -m lab calendar check)",
	"add the next ones to internal/market/data/macro_calendar.csv", "update it (python -m lab calendar check)",
	"internal/market/data/us_market_calendar.csv", "src/trade/data/us_market_calendar.csv",
)

// Said is what the Go says of its calendars, as the Python said it of its own.
func Said(text string) string { return words.Replace(text) }
