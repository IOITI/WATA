package reconciliation

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/turbo"
)

// rows are those of a question, given as the text of a file.
func rows(written string) ([]any, error) {
	read, err := pyjson.UnmarshalString(written)
	if err != nil {
		return nil, err
	}
	return read.([]any), nil
}

func whole(value any) int {
	n, _ := pyjson.Whole(value)
	return int(n)
}

func real(value any) float64 {
	x, _ := pyjson.Number(value)
	return x
}

func written(answer any) string {
	return string(pyjson.MustMarshal(answer, pyjson.Style{Compact: true}))
}

func TestAReplayBesideWATAsPositionsIsPythons(t *testing.T) {
	type question struct {
		Trades    string   `json:"trades"`
		Signals   [][4]any `json:"signals"`
		Journal   string   `json:"journal"`
		Positions string   `json:"positions"`
		Want      string   `json:"want"`
		Headline  struct {
			Want  string `json:"want"`
			Error string `json:"error"`
		} `json:"headline"`
	}
	reference.Each(t, "real", func(c question) error {
		told, err := rows(c.Trades)
		if err != nil {
			return err
		}
		var made []*simulated.Trade
		for _, row := range told {
			of := row.([]any)
			trade := &simulated.Trade{
				ID: whole(of[0]), SignalID: whole(of[1]), Day: of[2].(string), Direction: turbo.Direction(of[3].(string)), Result: real(of[4]),
				Turbo: &recorded.Turbo{},
				Entry: simulated.Entry{FilledAt: of[6].(string), Price: real(of[7])},
				Exit:  simulated.Exit{FilledAt: of[8].(string), Bid: real(of[9]), Reason: of[10].(string)},
			}
			if of[5] != nil {
				trade.Turbo.UIC = new(int64(whole(of[5])))
			}
			made = append(made, trade)
		}
		var signals []*simulated.Signal
		for _, of := range c.Signals {
			signal := &simulated.Signal{ID: int(of[0].(float64)), Source: of[1].(string), Detail: pyjson.Obj("signal_uuid", of[2])}
			signal.Fate, _ = of[3].(string)
			signals = append(signals, signal)
		}
		journal, err := rows(c.Journal)
		if err != nil {
			return err
		}
		positions, err := rows(c.Positions)
		if err != nil {
			return err
		}
		said := fmt.Sprintf("trades %s of signals %v beside %s and %s", c.Trades, c.Signals, c.Journal, c.Positions)
		report := Of(made, signals, journal, positions)
		if got := written(report.Object()); got != c.Want {
			return reference.Different(said, got, c.Want)
		}
		var got struct{ said, failed string }
		if headline, err := report.Headline(); err != nil {
			got.failed = "TypeError: " + err.Error()
		} else {
			got.said = written(headline)
		}
		if got.said != c.Headline.Want || got.failed != c.Headline.Error {
			return reference.Different("what is said of "+said, got, c.Headline)
		}
		return nil
	})
}

func TestAModelsCheckIsPythons(t *testing.T) {
	type question struct {
		Recorded string `json:"recorded"`
		Modelled string `json:"modelled"`
		Want     string `json:"want"`
	}
	reference.Each(t, "model", func(c question) error {
		kept, err := rows(c.Recorded)
		if err != nil {
			return err
		}
		told, err := rows(c.Modelled)
		if err != nil {
			return err
		}
		var modelled []*simulated.Trade
		for _, row := range told {
			of := row.([]any)
			modelled = append(modelled, &simulated.Trade{
				SignalID: whole(of[0]), Result: real(of[1]), Entry: simulated.Entry{Price: real(of[2])}, Exit: simulated.Exit{Reason: of[3].(string)},
			})
		}
		if got := written(ModelCheck(kept, modelled)); got != c.Want {
			return reference.Different(c.Recorded+" beside "+c.Modelled, got, c.Want)
		}
		return nil
	})
}
