package downloads

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// WATA's hours as config.json says them, whether they hold at a moment, and the newest day they are over for, as Python has
// them: conformance/reference/console_evenings.py.
func TestTheHoursAreThoseOfPython(t *testing.T) {
	reference.Each(t, "hours", func(c struct {
		Config  string    `json:"config"`
		Hours   *[]string `json:"hours"`
		Zone    string    `json:"zone"`
		Moments []struct {
			Now  reference.Float `json:"now"`
			Open bool            `json:"open"`
			Day  *string         `json:"day"`
		} `json:"moments"`
		Today  string `json:"today"`
		Before string `json:"before"`
	}) error {
		read, err := pyjson.UnmarshalString(c.Config)
		if err != nil {
			return err
		}
		config := read.(*pyjson.Object)

		hours, err := TradingHours(config)
		known := err == nil
		if c.Hours == nil && known {
			return reference.Different("the hours of "+c.Config, hours, "none")
		}
		if want := c.Hours; want != nil && known {
			if found := []string{hours.Zone.String(), strconv.Itoa(hours.Start), strconv.Itoa(hours.End)}; fmt.Sprint(found) != fmt.Sprint(*want) {
				return reference.Different("the hours of "+c.Config, found, *want)
			}
		}
		if zone, err := TradingZone(config); err == nil && zone.String() != c.Zone {
			return reference.Different("the zone of "+c.Config, zone, c.Zone)
		}
		for _, at := range c.Moments {
			now := pytime.FromTimestamp(float64(at.Now), time.UTC)
			if open := MarketOpen(config, now); open != at.Open {
				return reference.Different(fmt.Sprintf("open at %s, %s", now, c.Config), open, at.Open)
			}
			// A zone nobody knows is a name to Python's hours, and stops what reads the time in it.
			if (at.Day != nil) != known {
				return reference.Different(fmt.Sprintf("a day that is over at %s, %s", now, c.Config), known, at.Day)
			}
			if known {
				if day := hours.DayOver(now); day.String() != *at.Day {
					return reference.Different(fmt.Sprintf("the day that is over at %s, %s", now, c.Config), day, *at.Day)
				}
			}
		}
		today, err := pytime.ParseDate(c.Today)
		if err != nil {
			return err
		}
		if before := WeekdayBefore(today); before.String() != c.Before {
			return reference.Different("the weekday before "+c.Today, before, c.Before)
		}
		return nil
	})
}
