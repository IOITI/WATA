package market

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// The rows as their official pages say them. A calendar that is made longer changes the counts of its last years here.
func TestEachReleaseIsThereOnceOnAWeekdayAtItsHour(t *testing.T) {
	hours := map[string]string{"FOMC": "14:00", "CPI": "08:30", "NFP": "08:30", "PPI": "08:30", "RETAIL": "08:30", "GDP": "08:30", "JOLTS": "10:00"}
	seen, years := map[string]bool{}, map[string]int{}
	var before string
	for _, one := range News().All() {
		at := one.Day.String() + " " + one.NewYork
		if at < before {
			t.Errorf("%s %s comes after %s", at, one.Kind, before)
		}
		before = at
		if key := one.Day.String() + one.Kind; seen[key] || !slices.Contains(Kinds, one.Kind) {
			t.Errorf("%s %s is there twice, or is of no kind", at, one.Kind)
		} else {
			seen[key] = true
		}
		if day := one.Day.Weekday(); day == time.Saturday || day == time.Sunday {
			t.Errorf("%s %s is on a %s", at, one.Kind, day)
		}
		// PCE came out at 10:00 three times in 2025-2026, the shutdown's delays among them.
		if want := hours[one.Kind]; want != "" && one.NewYork != want {
			t.Errorf("%s %s is not at %s", at, one.Kind, want)
		}
		years[one.Kind+" "+one.Day.String()[:4]]++
	}
	for of, want := range map[string]int{
		"FOMC 2024": 8, "FOMC 2025": 8, "FOMC 2026": 8, "FOMC 2027": 8,
		"CPI 2024": 12, "CPI 2025": 11, "NFP 2025": 11, // the shutdown cancelled a month of 2025
		"PCE 2027": 12, "PPI 2026": 2, "PPI 2027": 12, "RETAIL 2026": 2, "RETAIL 2027": 12, "GDP 2026": 1, "GDP 2027": 4,
		"JOLTS 2026": 2, "JOLTS 2027": 0, // kept until the BLS gives those of 2027
	} {
		if years[of] != want {
			t.Errorf("%s: %d releases, not %d", of, years[of], want)
		}
	}
}

func TestEachRowNamesThePageItWasReadFrom(t *testing.T) {
	for name, content := range map[string]string{"macro_calendar.csv": newsFile, "us_market_calendar.csv": daysFile} {
		rows, err := table(content)
		if err != nil || len(rows) < 30 {
			t.Fatal(name, len(rows), err)
		}
		for _, row := range rows {
			if !regexp.MustCompile(`^(https://)?[a-z0-9.-]+\.(gov|com)/`).MatchString(row["source"]) {
				t.Errorf("%s: %s names %q", name, row["date"], row["source"])
			}
		}
	}
}

func TestTheDaysOfTheMarketAreThoseItAnnounced(t *testing.T) {
	early := map[string]string{"2026-11-27": "13:00", "2026-12-24": "13:00", "2027-11-26": "13:00", "2028-07-03": "13:00", "2028-11-24": "13:00"}
	closed := 0
	for _, day := range Days().All() {
		name := day.Day.String()
		if on := day.Day.Weekday(); on == time.Saturday || on == time.Sunday {
			t.Errorf("%s is a %s", name, on)
		}
		if day.Name == "" {
			t.Errorf("%s lacks its name", name)
		}
		if day.Close == 0 {
			closed++
		} else if early[name] != day.NewYork {
			t.Errorf("%s closes early at %s", name, day.NewYork)
		} else {
			delete(early, name)
		}
	}
	if closed != 29 || len(early) != 0 {
		t.Errorf("%d days are closed, and these early closes are missing: %v", closed, early)
	}
	// 1 January 2028 is a Saturday: the exchange observes no day for it.
	for name, want := range map[string]bool{"2026-09-07": true, "2026-11-26": true, "2027-12-24": true, "2028-12-25": true, "2027-12-31": false} {
		day, err := pytime.ParseDate(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, found := Days().Closed(day); found != want {
			t.Errorf("%s is closed: %v", name, found)
		}
	}
}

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
	calendar := News()
	reference.Each(t, "news", func(c question) error {
		settings, err := pyjson.Unmarshal(c.Settings)
		if err != nil {
			return err
		}
		rule, err := NewsRuleFrom(settings)
		if err != nil {
			return err
		}
		zone, moment := pytime.MustZone(c.Zone), float64(c.Moment)
		same := func(name string, got NewsWindow, found bool, want *window) error {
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
		if got := calendar.Upkeep(today, rule.Kinds); got != said(c.Upkeep) {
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
	calendar := Days()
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
			end := early.EntriesEnd(c.EndHour, Clock{c.Risky[0], c.Risky[1]})
			if !c.EarlyClose.Is(early.Close) || !c.EntriesEnd.Is(end) || early.EarlyCloseRefusal(end, zone) != *c.EarlyText {
				return reference.Different(c.Day+" closing early", []any{early.Close, end, early.EarlyCloseRefusal(end, zone)}, []any{*c.EarlyClose, *c.EntriesEnd, *c.EarlyText})
			}
		}
		sale, err := ParseClock(c.Sale)
		if err != nil {
			return err
		}
		if got := calendar.SaleMoment(day, sale, zone, c.EndHour); !c.SaleMoment.Is(got) {
			return reference.Different(c.Day+": when what is held is sold", got, c.SaleMoment)
		}
		if got := calendar.Upkeep(day); got != said(c.Upkeep) || calendar.Digest != c.Digest {
			return reference.Different("the upkeep on "+c.Day, got, said(c.Upkeep))
		}
		if got := NewYorkDay(float64(c.Moment)); got.String() != c.NewYorkDay {
			return reference.Different(fmt.Sprint("the market's day at ", float64(c.Moment)), got, c.NewYorkDay)
		}
		return nil
	})
}

func TestACalendarThatIsWrongIsRefused(t *testing.T) {
	const header = "date,kind,close_new_york,name,source\n"
	for content, want := range map[string]string{
		header + "2026-01-01,holiday,,New Year,x\n":         "us_market_calendar: 2026-01-01 is 'holiday', neither closed nor early_close",
		header + "2026-01-01,closed,13:00,New Year,x\n":     "us_market_calendar: 2026-01-01: an early close has a time, a closed day none",
		header + "2026-11-27,early_close,,Black Friday,x\n": "us_market_calendar: 2026-11-27: an early close has a time, a closed day none",
		header + "2026-13-01,closed,,Nothing,x\n":           "month must be in 1..12, not 13",
		header + "2026-11-27,early_close,noon,Friday,x\n":   `"noon" is not an hour and a minute`,
	} {
		if _, err := ReadDays(content); err == nil || err.Error() != want {
			t.Errorf("%q: %v, not %s", strings.TrimPrefix(content, header), err, want)
		}
	}
	empty, err := ReadDays(header)
	if err != nil || empty.Upkeep(pytime.Date{}) != "The calendar of US market days is empty: holidays and early closes are not known" {
		t.Errorf("an empty calendar of days: %v, %v", empty, err)
	}
	news, err := ReadNews("date,time_new_york,event,covers,source\n")
	if err != nil || news.Upkeep(pytime.Date{}, DefaultKinds) != "The calendar of US releases is empty: no window is kept around them" {
		t.Errorf("an empty calendar of releases: %v, %v", news, err)
	}
}
