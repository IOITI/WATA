package simulated

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/reference"
)

func TestOrdersAreFilledAsPythonFillsThem(t *testing.T) {
	type question struct {
		Settings string                      `json:"settings"`
		Base     string                      `json:"base"`
		Seed     string                      `json:"seed"`
		Samples  map[string]reference.Floats `json:"samples"`
		Refused  *string                     `json:"refused"`
		AtFill   *bool                       `json:"at_fill"`
		Asked    []struct {
			What   string          `json:"what"`
			Day    string          `json:"day"`
			Left   reference.Float `json:"left"`
			Filled reference.Float `json:"filled"`
			Answer reference.Float `json:"answer"`
		} `json:"asked"`
	}
	read := func(text string) (*settings.Settings, error) {
		file, err := object(text)
		if err != nil {
			return nil, err
		}
		kept, err := settings.Read(file)
		return &kept, err
	}
	reference.Each(t, "fills", func(c question) error {
		run, err := read(c.Settings)
		if err != nil {
			return err
		}
		base, err := read(c.Base)
		if err != nil {
			return err
		}
		samples := Samples{}
		for name, values := range c.Samples {
			samples[name] = values.Values()
		}
		fills, err := FillsFor(run, base, samples, c.Seed)
		if c.Refused != nil || err != nil {
			if c.Refused == nil || err == nil || err.Error() != *c.Refused {
				return reference.Different(c.Settings, err, c.Refused)
			}
			return nil
		}
		if got := fills.AtFill(); got != *c.AtFill {
			return reference.Different(c.Settings+": priced at the fill", got, *c.AtFill)
		}
		for i, one := range c.Asked {
			var got float64
			switch left, filled := float64(one.Left), float64(one.Filled); one.What {
			case "day":
				fills.StartDay(one.Day)
				continue
			case "order":
				got = fills.OrderTime()
			case "exit":
				got = fills.ExitTime()
			case "buy":
				got = fills.Purchase(left, filled)
			case "sell", "sell_decided":
				got = fills.Sale(left, filled, one.What == "sell_decided")
			}
			if !one.Answer.Is(got) {
				return reference.Different(fmt.Sprintf("%s, %s %d", c.Settings, one.What, i), got, one.Answer)
			}
		}
		return nil
	})
}
