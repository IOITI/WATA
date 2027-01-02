package projection

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func said(day pytime.Date, one marketDay) string {
	kind, clock := "closed", "None"
	if one.early {
		kind, clock = "early_close", one.clock
	}
	return day.String() + " " + kind + " " + clock + " " + one.name
}

func listed(days map[pytime.Date]marketDay) (found []string) {
	for day, one := range days {
		found = append(found, said(day, one))
	}
	slices.Sort(found)
	return found
}

func TestNYSEsRulesArePythons(t *testing.T) {
	reference.Each(t, "nyse", func(c struct {
		Year int
		Days []string
	}) error {
		if got := listed(nyseDays(c.Year)); !slices.Equal(got, c.Days) {
			return fmt.Errorf("%d: got %q, wanted %q", c.Year, got, c.Days)
		}
		return nil
	})
}

func TestTheLastDayProjected(t *testing.T) {
	for first, last := range map[pytime.Date]string{
		pytime.NewDate(2028, time.February, 29): "2030-02-28", pytime.NewDate(2028, time.March, 1): "2030-02-28",
		pytime.NewDate(2026, time.November, 30): "2028-11-29",
	} {
		if got := lastDay(first).String(); got != last {
			t.Errorf("from %v: %s, want %s", first, got, last)
		}
	}
}

// The rules are held to every row of the calendar: a holiday NYSE adds shows here.
func TestTheRulesGiveTheCalendarsYears(t *testing.T) {
	held := map[int]map[pytime.Date]marketDay{}
	us := newUSMarket(market.Days())
	for year, days := range us.known {
		held[year] = days
	}
	if len(held) == 0 {
		t.Fatal("no year in the calendar")
	}
	for year, days := range held {
		got, want := listed(nyseDays(year)), listed(days)
		if len(got) != len(want) {
			t.Errorf("%d: the rules give %q, the calendar %q", year, got, want)
			continue
		}
		for day, one := range days {
			// The calendar's names are NYSE's own; the rules say the same days, closed or early.
			if by := nyseDays(year)[day]; by.early != one.early || by.name == "" {
				t.Errorf("%d: %s: the rules give %+v, the calendar %+v", year, day, by, one)
			}
		}
	}
}

func objects(value any) (found []*pyjson.Object) {
	list, _ := value.([]any)
	for _, one := range list {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

func TestProjectionsArePythons(t *testing.T) {
	markettest.Pythons(t)
	reference.Each(t, "projections", func(c struct{ In, Short, Whole string }) error {
		value, err := pyjson.UnmarshalString(c.In)
		if err != nil {
			return err
		}
		in := value.(*pyjson.Object)
		now, _, err := pytime.Parse(in.Get("now").(string))
		if err != nil {
			return err
		}
		asked := Input{
			Run: in.Get("run").(*pyjson.Object), Days: objects(in.Get("days")), Trades: objects(in.Get("trades")),
			Settings: in.Get("settings").(*pyjson.Object), Rules: in.Get("rules").([]any), Zone: "Europe/Paris", Now: now,
			Signals: func() ([]*pyjson.Object, error) { return objects(in.Get("signals")), nil }, Calendar: market.Days(),
		}
		if why, is := in.Get("error").(string); is {
			asked.Calendar, asked.CalendarError = nil, why
		}
		found, err := Project(asked)
		if err != nil {
			return fmt.Errorf("%s: %w", c.In, err)
		}
		whole, err := pyjson.Marshal(found, pyjson.Style{})
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(reference.Uncounted(string(whole))))
		if hex.EncodeToString(sum[:]) != c.Whole {
			found.Delete("days")
			found.Delete("skipped")
			short := reference.Uncounted(string(pyjson.MustMarshal(found, pyjson.Style{})))
			at := 0
			for at < len(short) && at < len(c.Short) && short[at] == c.Short[at] {
				at++
			}
			return fmt.Errorf("differ at %d: got …%.200s\nwanted …%.200s", at, short[max(0, at-100):], c.Short[max(0, at-100):])
		}
		return nil
	})
}

func TestDaysRecordedInPartAreCountedInWords(t *testing.T) {
	for days, said := range map[int]string{
		1: "1 of its days was recorded for less than its whole hours",
		3: "3 of its days were recorded for less than their whole hours",
	} {
		if found := partialSaid(days); found != said {
			t.Errorf("%d: %q, not %q", days, found, said)
		}
	}
}
