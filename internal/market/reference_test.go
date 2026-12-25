package market_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheWindowsAroundReleasesArePythons(t *testing.T) {
	type window struct {
		Kind     string          `json:"kind"`
		Day      string          `json:"day"`
		Released reference.Float `json:"released"`
		Start    reference.Float `json:"start"`
		End      reference.Float `json:"end"`
		Refusal  string          `json:"refusal"`
		Flat     string          `json:"flat"`
	}
	type question struct {
		Settings json.RawMessage `json:"settings"`
		Moment   reference.Float `json:"moment"`
		Zone     string          `json:"zone"`
		At       *window         `json:"at"`
		ToSell   *window         `json:"to_sell"`
		Next     *window         `json:"next"`
		Today    string          `json:"today"`
		Upkeep   *string         `json:"upkeep"`
		Until    string          `json:"until"`
		Since    string          `json:"since"`
		Digest   string          `json:"digest"`
	}
	markettest.Pythons(t)
	calendar := market.News()
	reference.Each(t, "news", func(c question) error {
		settings, err := pyjson.Unmarshal(c.Settings)
		if err != nil {
			return err
		}
		rule, err := market.NewsRuleFrom(settings)
		if err != nil {
			return err
		}
		zone, moment := pytime.MustZone(c.Zone), float64(c.Moment)
		same := func(name string, got market.NewsWindow, found bool, want *window) error {
			asked := fmt.Sprintf("%s at %v: %s", c.Settings, moment, name)
			if !found || want == nil {
				if found != (want != nil) {
					return reference.Different(asked, found, want)
				}
				return nil
			}
			said := window{got.Release.Kind, got.Release.Day.String(), reference.Float(got.Release.Moment), reference.Float(got.Start),
				reference.Float(got.End), got.Refusal(zone), got.FlatReason(zone)}
			if said != *want {
				return reference.Different(asked, said, *want)
			}
			return nil
		}
		at, found := rule.WindowAt(calendar, moment)
		if err := same("the window it is in", at, found, c.At); err != nil {
			return err
		}
		at, found = rule.FlatWindowAt(calendar, moment)
		if err := same("the window to sell in", at, found, c.ToSell); err != nil {
			return err
		}
		flats := rule.Flats(calendar, moment-3600*7, moment+3600*5)
		at, found = flats.At(moment)
		if err := same("the window to sell in, of a stretch", at, found, c.ToSell); err != nil {
			return err
		}
		at, found = rule.NextWindow(calendar, moment)
		if err := same("the next window", at, found, c.Next); err != nil {
			return err
		}
		today, err := pytime.ParseDate(c.Today)
		if err != nil {
			return err
		}
		if got := markettest.Said(calendar.Upkeep(today, rule.Kinds)); got != said(c.Upkeep) {
			return reference.Different(fmt.Sprintf("the upkeep of %v on %s", rule.Kinds, c.Today), got, said(c.Upkeep))
		}
		until, _ := calendar.KnownUntil(rule.Kinds)
		since, _ := calendar.KnownFrom(rule.Kinds)
		if until.String() != c.Until || since.String() != c.Since || calendar.Digest != c.Digest {
			return reference.Different(fmt.Sprintf("what is known of %v", rule.Kinds), []any{since, until, calendar.Digest}, []string{c.Since, c.Until, c.Digest})
		}
		return nil
	})
}

func said(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func TestTheDaysOfTheMarketArePythons(t *testing.T) {
	type question struct {
		Day        string           `json:"day"`
		Zone       string           `json:"zone"`
		EndHour    int              `json:"end_hour"`
		Sale       string           `json:"sale"`
		Risky      [2]int           `json:"risky"`
		Closed     *string          `json:"closed"`
		EarlyClose *reference.Float `json:"early_close"`
		EntriesEnd *reference.Float `json:"entries_end"`
		EarlyText  *string          `json:"early_text"`
		SaleMoment reference.Float  `json:"sale_moment"`
		Upkeep     *string          `json:"upkeep"`
		Digest     string           `json:"digest"`
		Moment     reference.Float  `json:"moment"`
		NewYorkDay string           `json:"new_york_day"`
	}
	markettest.Pythons(t)
	calendar := market.Days()
	reference.Each(t, "days", func(c question) error {
		day, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		zone := pytime.MustZone(c.Zone)
		closed, is := calendar.Closed(day)
		if is != (c.Closed != nil) || is && closed.ClosedRefusal() != *c.Closed {
			return reference.Different(c.Day+" closed", closed, said(c.Closed))
		}
		early, is := calendar.EarlyClose(day)
		if is != (c.EarlyClose != nil) {
			return reference.Different(c.Day+" closing early", is, c.EarlyClose)
		}
		if is {
			end := early.EntriesEnd(c.EndHour, market.Clock{Hour: c.Risky[0], Minute: c.Risky[1]})
			if !c.EarlyClose.Is(early.Close) || !c.EntriesEnd.Is(end) || early.EarlyCloseRefusal(end, zone) != *c.EarlyText {
				return reference.Different(c.Day+" closing early", []any{early.Close, end, early.EarlyCloseRefusal(end, zone)}, []any{*c.EarlyClose, *c.EntriesEnd, *c.EarlyText})
			}
		}
		sale, err := market.ParseClock(c.Sale)
		if err != nil {
			return err
		}
		if got := calendar.SaleMoment(day, sale, zone, c.EndHour); !c.SaleMoment.Is(got) {
			return reference.Different(c.Day+": when what is held is sold", got, c.SaleMoment)
		}
		if got := markettest.Said(calendar.Upkeep(day)); got != said(c.Upkeep) || calendar.Digest != c.Digest {
			return reference.Different("the upkeep on "+c.Day, got, said(c.Upkeep))
		}
		if got := market.NewYorkDay(float64(c.Moment)); got.String() != c.NewYorkDay {
			return reference.Different(fmt.Sprint("the market's day at ", float64(c.Moment)), got, c.NewYorkDay)
		}
		return nil
	})
}
