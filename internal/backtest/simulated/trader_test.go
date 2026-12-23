package simulated

import (
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded/recordedtest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/turbo"
)

func TestABusyTraderReadsWhatTheWebServerKept(t *testing.T) {
	type question struct {
		Events []struct {
			ID      int             `json:"id"`
			Action  string          `json:"action"`
			Arrived reference.Float `json:"arrived"`
			Alert   reference.Float `json:"alert"`
			Indice  string          `json:"indice"`
		} `json:"events"`
		Kept []int `json:"kept"`
	}
	reference.Each(t, "store", func(c question) error {
		var waiting []Event
		for _, one := range c.Events {
			waiting = append(waiting, Event{
				ID: one.ID, Action: one.Action, ArrivedAt: float64(one.Arrived), AlertAt: float64(one.Alert), Indice: one.Indice,
			})
		}
		var read []int
		for _, one := range kept(waiting) {
			read = append(read, one.ID)
		}
		if !slices.Equal(read, c.Kept) {
			return reference.Different("the signals read", read, c.Kept)
		}
		return nil
	})
}

// number is one of a question's settings, which says whether it is written as a whole number.
func number(written any) pynum.Number {
	if whole, is := written.(int64); is {
		return pynum.Whole(whole)
	}
	return pynum.Real(written.(float64))
}

func TestATurboIsChosenAsPythonChoosesIt(t *testing.T) {
	type question struct {
		Day        recordedtest.Day `json:"day"`
		Direction  turbo.Direction  `json:"direction"`
		Boundary   int64            `json:"boundary"`
		Range      string           `json:"range"` // the lowest and the highest price, as they are written
		Spread     *reference.Float `json:"spread"`
		Chosen     *int64           `json:"chosen"`
		Bid        reference.Float  `json:"bid"`
		Ask        reference.Float  `json:"ask"`
		Failed     []string         `json:"failed"`
		Candidates string           `json:"candidates"`
	}
	reference.Each(t, "choice", func(c question) error {
		day, err := c.Day.Recorded()
		if err != nil {
			return err
		}
		ends, err := pyjson.UnmarshalString(c.Range)
		if err != nil {
			return err
		}
		preference := turbo.Preference{MinPrice: number(ends.([]any)[0]), MaxPrice: number(ends.([]any)[1])}
		if c.Spread != nil {
			preference.MaxSpread = pynum.Real(float64(*c.Spread))
		}
		found := choose(day, c.Direction, c.Boundary, preference)
		if looked := string(pyjson.MustMarshal(candidates(found.candidates), pyjson.Style{})); looked != c.Candidates {
			return reference.Different("the candidates", looked, c.Candidates)
		}
		if found.failed != nil {
			failed := []string{found.failed.fate, found.failed.rule, found.failed.reason}
			if !slices.Equal(failed, c.Failed) {
				return reference.Different("why there is none", failed, c.Failed)
			}
			return nil
		}
		if c.Chosen == nil {
			return fmt.Errorf("turbo %d is chosen, none by Python: %v", found.series.Turbo.ID, c.Failed)
		}
		if found.series.Turbo.ID != *c.Chosen || found.bid != float64(c.Bid) || found.ask != float64(c.Ask) {
			return fmt.Errorf("turbo %d at %v/%v, Python %d at %v/%v", found.series.Turbo.ID, found.bid, found.ask, *c.Chosen, c.Bid, c.Ask)
		}
		return nil
	})
}
