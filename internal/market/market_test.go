package market

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pytime"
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

// What is said near the end names the file where the next days go, which is the one the program is built with.
func TestTheEndOfACalendarIsSaidWithItsFile(t *testing.T) {
	news, days := News(), Days()
	until, _ := news.KnownUntil(DefaultKinds)
	for _, one := range []struct{ said, file string }{
		{news.Upkeep(until.Add(-30), DefaultKinds), "macro_calendar.csv"}, {news.Upkeep(until.Add(1), DefaultKinds), "macro_calendar.csv"},
		{days.Upkeep(days.Until.Add(-30)), "us_market_calendar.csv"}, {days.Upkeep(days.Until.Add(1)), "us_market_calendar.csv"},
	} {
		if !strings.HasSuffix(one.said, " to internal/market/data/"+one.file+", then deploy") {
			t.Errorf("%s: %q", one.file, one.said)
		}
		if _, err := os.Stat("data/" + one.file); err != nil {
			t.Error(err)
		}
	}
	if said := news.Upkeep(until.Add(-31), DefaultKinds) + days.Upkeep(days.Until.Add(-31)); said != "" {
		t.Errorf("31 days before: %q", said)
	}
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
