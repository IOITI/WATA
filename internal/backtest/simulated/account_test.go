package simulated

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded/recordedtest"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func object(text string) (*pyjson.Object, error) {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		return nil, err
	}
	return value.(*pyjson.Object), nil
}

type askedDay struct {
	recordedtest.Day
	Events []struct {
		ID         int              `json:"id"`
		Action     string           `json:"action"`
		Arrived    reference.Float  `json:"arrived"`
		Alert      reference.Float  `json:"alert"`
		Indice     string           `json:"indice"`
		Confidence *reference.Float `json:"confidence"`
		Detail     string           `json:"detail"`
	} `json:"events"`
}

func (d *askedDay) events() ([]Event, error) {
	events := make([]Event, len(d.Events))
	for i, one := range d.Events {
		detail, err := object(one.Detail)
		if err != nil {
			return nil, err
		}
		events[i] = Event{
			ID: one.ID, Source: FromPine, Action: one.Action, ArrivedAt: float64(one.Arrived), AlertAt: float64(one.Alert), Indice: one.Indice,
			Confidence: (*float64)(one.Confidence), Detail: detail,
		}
	}
	return events, nil
}

// compared says where the records kept first differ from Python's.
func compared[T interface{ Object() *pyjson.Object }](what string, got []T, want []string) error {
	for i := range max(len(got), len(want)) {
		mine, theirs := "none", "none"
		if i < len(got) {
			mine = string(pyjson.MustMarshal(got[i].Object(), pyjson.Style{}))
		}
		if i < len(want) {
			theirs = want[i]
		}
		if mine != theirs {
			return reference.Different(fmt.Sprintf("%s %d of %d", what, i+1, len(want)), "\n  "+mine+"\n", "\n  "+theirs)
		}
	}
	return nil
}

func TestAnAccountTradesAsPythons(t *testing.T) { tradesAsPythons(t, "account") }

// What the made-up days seldom reach: holes, a release inside one, a part of a day, the measures of before.
func TestAnAccountBearsGapsAsPythons(t *testing.T) { tradesAsPythons(t, "gaps") }

func tradesAsPythons(t *testing.T, name string) {
	t.Helper()
	type question struct {
		Settings string                      `json:"settings"`
		Samples  map[string]reference.Floats `json:"samples"`
		Seed     string                      `json:"seed"`
		Days     []askedDay                  `json:"days"`
		Signals  []string                    `json:"signals"`
		Trades   []string                    `json:"trades"`
		Kept     []string                    `json:"kept"`
	}
	fates := map[string]int{}
	reference.Each(t, name, func(c question) error {
		file, err := object(c.Settings)
		if err != nil {
			return err
		}
		kept, err := settings.Read(file)
		if err != nil {
			return err
		}
		samples := Samples{}
		for name, values := range c.Samples {
			samples[name] = values.Values()
		}
		var accounts [2]*Account
		for i := range accounts {
			fills, err := FillsFor(&kept, &kept, samples, c.Seed)
			if err != nil {
				return err
			}
			if accounts[i], err = NewAccount(&kept, fills); err != nil {
				return err
			}
		}
		loud, quiet := accounts[0], accounts[1]
		quiet.Quiet = true
		for i := range c.Days {
			day, err := c.Days[i].Recorded()
			if err != nil {
				return err
			}
			events, err := c.Days[i].events()
			if err != nil {
				return err
			}
			for _, account := range accounts {
				account.Trade(day, events)
			}
		}
		for _, account := range accounts {
			account.Finish()
		}
		for _, one := range loud.Signals {
			fates[one.Fate+" "+one.Rule]++
		}
		for _, one := range loud.Trades {
			fates["sold "+one.Exit.Kind]++
			for _, flag := range one.Flags {
				fates["rests on "+flag]++
			}
		}
		if err := compared("signal", loud.Signals, c.Signals); err != nil {
			return fmt.Errorf("%s: %w", c.Settings, err)
		}
		if err := compared("trade", loud.Trades, c.Trades); err != nil {
			return fmt.Errorf("%s: %w", c.Settings, err)
		}
		if err := compared("day", loud.Days, c.Kept); err != nil {
			return fmt.Errorf("%s: %w", c.Settings, err)
		}
		// One that keeps less of its days goes through the same ones.
		if len(quiet.Trades)+len(quiet.Signals) > 0 || quiet.Made != len(loud.Trades) {
			return fmt.Errorf("the quiet account kept %d trades and %d signals, and made %d trades of %d", len(quiet.Trades), len(quiet.Signals), quiet.Made, len(loud.Trades))
		}
		for i, one := range quiet.Days {
			if other := loud.Days[i]; one.Day != other.Day || one.Percent != other.Percent || one.Entries != other.Entries {
				return fmt.Errorf("the quiet account's day %+v, the other's %+v", one, other)
			}
		}
		return nil
	})
	t.Log("what became of the signals and the trades: ", fates)
}
