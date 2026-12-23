package backtest

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded/recordedtest"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// signal is an event as a question holds it.
type signal struct{ simulated.Event }

func (s *signal) UnmarshalJSON(data []byte) error {
	var detail string
	var arrived, alert reference.Float
	var confidence *reference.Float
	fields := []any{&s.ID, &s.Source, &s.Action, &arrived, &alert, &s.Indice, &confidence, &detail}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	s.ArrivedAt, s.AlertAt, s.Confidence = float64(arrived), float64(alert), (*float64)(confidence)
	read, err := pyjson.UnmarshalString(detail)
	if err != nil {
		return err
	}
	s.Detail = read.(*pyjson.Object)
	return nil
}

func (s signal) String() string {
	confidence := "none"
	if s.Confidence != nil {
		confidence = fmt.Sprint(*s.Confidence)
	}
	detail := s.Detail
	if detail == nil {
		detail = &pyjson.Object{}
	}
	return fmt.Sprintf("%d %s %s at %v, of %v, on %s, confidence %s, %s", s.ID, s.Source, s.Action, s.ArrivedAt, s.AlertAt, s.Indice, confidence,
		pyjson.MustMarshal(detail, pyjson.Style{}))
}

// differing says where signals first differ from Python's.
func differing(got []simulated.Event, want []signal) error {
	for i := range max(len(got), len(want)) {
		mine, theirs := "none", "none"
		if i < len(got) {
			mine = signal{got[i]}.String()
		}
		if i < len(want) {
			theirs = want[i].String()
		}
		if mine != theirs {
			return reference.Different(fmt.Sprintf("signal %d of %d", i+1, len(want)), "\n  "+mine+"\n", "\n  "+theirs)
		}
	}
	return nil
}

func rows(text string) ([]any, error) {
	read, err := pyjson.UnmarshalString(text)
	if err != nil {
		return nil, err
	}
	return read.([]any), nil
}

func settingsOf(text string) (settings.Settings, error) {
	read, err := pyjson.UnmarshalString(text)
	if err != nil {
		return settings.Settings{}, err
	}
	return settings.Read(read.(*pyjson.Object))
}

func TestTheSignalsKeptAreTradedAsPythonReadsThem(t *testing.T) {
	type question struct {
		Rows   string          `json:"rows"`
		Delay  reference.Float `json:"delay"`
		Start  int64           `json:"start"`
		End    int64           `json:"end"`
		Events []signal        `json:"events"`
	}
	for subject, read := range map[string]func([]any, string, float64, int64, int64) []simulated.Event{"received": Received, "raised": Raised} {
		reference.Each(t, subject, func(c question) error {
			kept, err := rows(c.Rows)
			if err != nil {
				return err
			}
			if err := differing(read(kept, "us100", float64(c.Delay), c.Start, c.End), c.Events); err != nil {
				return fmt.Errorf("%s: %w", c.Rows, err)
			}
			return nil
		})
	}
}

func TestEachDayIsClosedWhenPythonClosesIt(t *testing.T) {
	type question struct {
		Settings string           `json:"settings"`
		Days     []string         `json:"days"`
		Events   []signal         `json:"events"`
		ByDay    map[string][]int `json:"by_day"`
	}
	reference.Each(t, "closes", func(c question) error {
		kept, err := settingsOf(c.Settings)
		if err != nil {
			return err
		}
		var days []pytime.Date
		for _, text := range c.Days {
			day, err := pytime.ParseDate(text)
			if err != nil {
				return err
			}
			days = append(days, day)
		}
		events, err := closes(days, &kept, pytime.MustZone(kept.MarketZone()), 7)
		if err != nil {
			return err
		}
		if err := differing(events, c.Events); err != nil {
			return fmt.Errorf("%s: %w", c.Settings, err)
		}
		shared := byDay(events, pytime.MustZone(kept.Timezone))
		if len(shared) != len(c.ByDay) {
			return reference.Different("days with a close", len(shared), len(c.ByDay))
		}
		for day, found := range shared {
			var ids []int
			for _, event := range found {
				ids = append(ids, event.ID)
			}
			if !slices.Equal(ids, c.ByDay[day.String()]) {
				return reference.Different(day.String(), ids, c.ByDay[day.String()])
			}
		}
		return nil
	})
}

func TestTheDaysAreTradedAgainAtRandomAsPythonDoes(t *testing.T) {
	type question struct {
		Settings    string                      `json:"settings"`
		Samples     map[string]reference.Floats `json:"samples"`
		Events      []signal                    `json:"events"`
		Hours       *[2]int                     `json:"hours"`
		Seed        int64                       `json:"seed"`
		Repetitions int                         `json:"repetitions"`
		Days        []struct {
			recordedtest.Day
			Events  []signal             `json:"events"`
			Entries int                  `json:"entries"`
			Moments recordedtest.Moments `json:"moments"`
			Drawn   []signal             `json:"drawn"`
		} `json:"days"`
		Tested  []string         `json:"tested"`
		Totals  reference.Floats `json:"totals"`
		Trades  []int            `json:"trades"`
		Entries int              `json:"entries"`
	}
	reference.Each(t, "random", func(c question) error {
		kept, err := settingsOf(c.Settings)
		if err != nil {
			return err
		}
		zone := pytime.MustZone(kept.Timezone)
		var entered []simulated.Event
		for _, one := range c.Events {
			entered = append(entered, one.Event)
		}
		hours, any := entryHours(entered, zone)
		if any != (c.Hours != nil) || any && hours != (minutes{c.Hours[0], c.Hours[1]}) {
			return reference.Different("the hours of entry", hours, c.Hours)
		}
		if !any {
			c.Repetitions = 0
		}
		samples := simulated.Samples{}
		for name, values := range c.Samples {
			samples[name] = values.Values()
		}
		again, err := newChance(&kept, zone, c.Repetitions, c.Seed, hours, samples)
		if err != nil {
			return err
		}
		for i := range c.Days {
			asked := &c.Days[i]
			day, err := asked.Recorded()
			if err != nil {
				return err
			}
			var moments []int64
			if any {
				moments = hours.moments(day, zone)
			}
			if !slices.Equal(moments, asked.Moments) {
				return reference.Different("the moments of "+asked.Day.Day, len(moments), len(asked.Moments))
			}
			if err := differing(randomEntries(day, moments, asked.Entries, c.Seed, 2), asked.Drawn); err != nil {
				return err
			}
			again.trade(day, asked.Entries, nil)
		}
		again.finish()
		tested := map[string]bool{}
		for _, day := range c.Tested {
			tested[day] = true
		}
		if got := again.totals(tested); !slices.Equal(got, c.Totals.Values()) {
			return reference.Different("totals", got, c.Totals.Values())
		}
		if got := again.trades(); !slices.Equal(got, c.Trades) {
			return reference.Different("trades", got, c.Trades)
		}
		if c.Repetitions > 0 && again.entries != c.Entries {
			return reference.Different("entries", again.entries, c.Entries)
		}
		return nil
	})
}
