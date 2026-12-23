package history

import (
	"os"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheRecordersSettings(t *testing.T) {
	reference.Each(t, "recorder", func(c struct {
		Section string          `json:"section"`
		Hours   string          `json:"hours"`
		Refused string          `json:"refused"`
		Read    string          `json:"read"`
		Quoted  map[string]bool `json:"quoted"`
	}) error {
		held, err := configured(c.Section, c.Hours)
		if err != nil {
			return err
		}
		read, err := RecorderFrom(held)
		if err != nil {
			if err.Error() != c.Refused {
				return reference.Different("refused", err.Error(), c.Refused)
			}
			return nil
		}
		if c.Refused != "" {
			return reference.Different("refused", "nothing", c.Refused)
		}
		extras := make([]any, len(read.Extras))
		for i, one := range read.Extras {
			extras[i] = []any{one.Label, one.UIC, one.AssetType}
		}
		got := string(pyjson.MustMarshal([]any{
			read.On, int(read.RefreshEvery / time.Second), read.Most, read.RefreshRate, extras, read.MonthsKept, int(read.AlertAfter / time.Second), read.RecordsVolume,
		}, pyjson.Style{Unicode: true}))
		if got != c.Read {
			return reference.Different("read", got, c.Read)
		}
		for moment, quoted := range c.Quoted {
			at, err := time.Parse(time.RFC3339, moment)
			if err != nil {
				return err
			}
			if got := read.TradingAt(at); got != quoted {
				return reference.Different("quoted at "+moment, got, quoted)
			}
		}
		return nil
	})
}

// configured is the example's configuration with a section of the recorder's, and some trading hours.
func configured(section, hours string) (*config.Config, error) {
	content, err := os.ReadFile("../../etc/config_example.json")
	if err != nil {
		return nil, err
	}
	var read [3]*pyjson.Object
	var recorder any
	for i, text := range []string{string(content), hours, section} {
		value, err := pyjson.UnmarshalString(text)
		if err != nil {
			return nil, err
		}
		recorder = value
		read[i], _ = value.(*pyjson.Object)
	}
	file, trade := read[0], read[0].Get("trade").(*pyjson.Object)
	trade.Get("config").(*pyjson.Object).Set("price_recorder", recorder)
	for _, one := range trade.Get("rules").([]any) {
		rule := one.(*pyjson.Object)
		settings := rule.Get("rule_config").(*pyjson.Object)
		switch rule.Get("rule_type") {
		case "market_hours":
			for key, value := range read[1].All() {
				settings.Set(key, value)
			}
		case "market_closed_dates":
			settings.Set("market_closed_dates", []any{"24/12/2026", "01/01/2027"})
		}
	}
	return config.New(file)
}
