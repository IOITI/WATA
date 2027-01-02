package feed

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
)

// shelf is a made-up Capital.com: an instrument quoted each minute of the weekdays from a moment on.
type shelf struct {
	begins   time.Time
	shut     string // a day without trading
	refuses  string // its word for a period without a candle, "" when it gives an empty list
	oneSided bool   // it gives a bid alone
	fails    int    // the question from which it asks to slow down, 0 for none
	asked    []time.Time
}

func (s *shelf) next() error {
	s.asked = append(s.asked, time.Now())
	if s.fails > 0 && len(s.asked) >= s.fails {
		return fmt.Errorf("Capital.com asked to slow down: %w", capital.ErrSlowDown)
	}
	return nil
}

func (s *shelf) Market(_ context.Context, epic string) (capital.Market, error) {
	if epic == "NONE" {
		return capital.Market{}, &capital.Error{Code: "error.not-found.epic"}
	}
	return capital.Market{Epic: epic, Name: new("Germany 40"), Type: new("INDICES"), Currency: new("EUR"), Status: new("CLOSED")}, s.next()
}

func (s *shelf) Minutes(_ context.Context, _ string, from, to time.Time, most int) (candles []capital.Candle, err error) {
	if err := s.next(); err != nil {
		return nil, err
	}
	if most > 1000 || to.Sub(from) >= 1000*time.Minute || to.After(time.Now()) {
		return nil, fmt.Errorf("asked for %d candles from %s to %s", most, from, to)
	}
	for at := from; !at.After(to); at = at.Add(time.Minute) {
		if day := at.Weekday(); at.Before(s.begins) || day == time.Saturday || day == time.Sunday || at.Format(time.DateOnly) == s.shut {
			continue
		}
		one := capital.Candle{At: at, Bid: bars.OHLC{Open: 1, High: 1, Low: 1, Close: 1}, Ask: bars.OHLC{Open: 2, High: 2, Low: 2, Close: 2}}
		if s.oneSided {
			one.Ask.Close = bars.Missing()
		}
		candles = append(candles, one)
	}
	if len(candles) == 0 && s.refuses != "" {
		return nil, &capital.Error{Code: s.refuses}
	}
	return candles, nil
}

func (s *shelf) reach(t *testing.T, epic string) (r reach, err error) {
	t.Helper()
	l := &looking{in: s, now: time.Now(), every: betweenAsks}
	r, err = l.reachOf(t.Context(), epic)
	for i, at := range s.asked {
		if i > 0 && at.Sub(s.asked[i-1]) != betweenAsks {
			t.Errorf("question %d left %s after the one before", i+1, at.Sub(s.asked[i-1]))
		}
	}
	return r, err
}

// TestTheOldestCandleIsFoundToTheMinute: whenever the candles begin, and whatever the day it is asked on.
func TestTheOldestCandleIsFoundToTheMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // which begins on Saturday, 1 January 2000
		most := 0
		for i := range 300 {
			time.Sleep(29 * time.Hour)
			s := &shelf{begins: time.Now().UTC().Truncate(time.Minute).Add(-time.Duration(i*i) * 51 * time.Minute)}
			if s.refuses = ""; i%2 > 0 {
				s.refuses = "error.prices.not-found"
			}
			l := &looking{now: time.Now()}
			if s.begins.After(l.wednesday().Add(opens)) {
				continue // after the day that is looked at first
			}
			first := s.begins
			for first.Weekday() == time.Saturday || first.Weekday() == time.Sunday {
				first = first.Truncate(aDay).Add(aDay)
			}
			r, err := s.reach(t, "DE40")
			if err != nil || !r.first.Equal(first) {
				t.Errorf("on %s, candles since %s: found %s, %v", time.Now().UTC(), first, r.first, err)
			}
			most = max(most, len(s.asked))
		}
		if most > 40 || most < 20 {
			t.Errorf("up to %d questions for an instrument", most)
		}
	})
}

func TestWhatIsKnownOfThePastIsTold(t *testing.T) {
	day := func(text string) time.Time {
		at, err := time.Parse("2006-01-02 15:04", text)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	const title = "DE40: Germany 40 (INDICES, EUR), market CLOSED\n"
	for name, c := range map[string]struct {
		shelf shelf
		epic  string
		says  string
		asked int
		ends  error
	}{
		"found": {shelf{begins: day("2026-11-10 14:30")}, "DE40", title +
			"  1-minute candles since 2026-11-10 14:30 UTC\n" +
			"  from 08:00 to 24:00 UTC: 960 on 2026-12-30, each with a bid and an ask; 960 on 2026-11-11", 16, nil},
		"refused before": {shelf{begins: day("2026-11-10 14:30"), refuses: "error.prices.not-found"}, "DE40", title +
			"  1-minute candles since 2026-11-10 14:30 UTC\n" +
			"  from 08:00 to 24:00 UTC: 960 on 2026-12-30, each with a bid and an ask; 960 on 2026-11-11\n" +
			"  Capital.com refused 10 of the periods asked about: error.prices.not-found", 16, nil},
		"a holiday": {shelf{begins: day("2026-11-10 14:30"), shut: "2026-12-30", oneSided: true}, "DE40", title +
			"  1-minute candles since 2026-11-10 14:30 UTC\n" +
			"  from 08:00 to 24:00 UTC: 960 on 2026-12-29, 0 of them with a bid and an ask; 960 on 2026-11-11", 17, nil},
		"further than is asked": {shelf{}, "DE40", title +
			"  1-minute candles on 2017-03-08, the oldest day asked about: they may go further back\n" +
			"  from 08:00 to 24:00 UTC: 960 on 2026-12-30, each with a bid and an ask; 960 on 2017-03-08", 10, nil},
		"none": {shelf{begins: day("2026-12-31 08:00")}, "DE40", title +
			"  no 1-minute candle on 2026-12-29, nor on the day after", 3, nil},
		"unknown": {shelf{}, "NONE", "NONE: Capital.com does not have it (error.not-found.epic). --search finds its names.", 0, nil},
		"a limit at once": {shelf{fails: 2}, "DE40", title +
			"  nothing was learnt of its past", 2, capital.ErrSlowDown},
		"a limit on the way back": {shelf{fails: 5}, "DE40", title +
			"  1-minute candles on 2026-11-04, the oldest day asked about: they may go further back\n" +
			"  from 08:00 to 24:00 UTC: 960 on 2026-12-30, each with a bid and an ask; 960 on 2026-11-04", 5, capital.ErrSlowDown},
		"a limit between the two": {shelf{begins: day("2026-11-10 14:30"), fails: 6}, "DE40", title +
			"  1-minute candles on 2026-12-02 and none on 2026-11-03: the days between are not known\n" +
			"  from 08:00 to 24:00 UTC: 960 on 2026-12-30, each with a bid and an ask; 960 on 2026-12-02", 6, capital.ErrSlowDown},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Until(day("2027-01-02 09:00")))
				s := c.shelf
				r, err := s.reach(t, c.epic)
				if got := r.said(); got != c.says || len(s.asked) != c.asked || !errors.Is(err, c.ends) {
					t.Errorf("%d questions, %v\n%s\nand not\n%s", len(s.asked), err, got, c.says)
				}
			})
		})
	}
}

func TestOnlyAWordOfCapitalsSaysThatThereIsNothing(t *testing.T) {
	for _, one := range []struct {
		err  error
		word string
	}{
		{nil, ""},
		{context.Canceled, ""},
		{capital.ErrLoginRefused, ""},
		{&capital.Error{Code: "None"}, ""},
		{fmt.Errorf("asked: %w", &capital.Error{Code: "error.invalid.daterange"}), "error.invalid.daterange"},
	} {
		if got := wordOf(one.err); got != one.word {
			t.Errorf("%v: %q", one.err, got)
		}
	}
}
