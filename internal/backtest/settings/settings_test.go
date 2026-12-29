package settings

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func object(text string) (*pyjson.Object, error) {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		return nil, err
	}
	read, is := value.(*pyjson.Object)
	if !is {
		return nil, fmt.Errorf("%s is no object", text)
	}
	return read, nil
}

func said(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func TestARunsSettingsAreReadAsPythonReadsThem(t *testing.T) {
	type question struct {
		File       string  `json:"file"`
		Whole      string  `json:"whole"`
		MarketZone string  `json:"market_zone"`
		News       []any   `json:"news"`
		Options    *string `json:"options"`
	}
	reference.Each(t, "read", func(c question) error {
		file, err := object(c.File)
		if err != nil {
			return err
		}
		kept, err := Read(file)
		if err != nil {
			return err
		}
		if got := said(kept.Object()); got != c.Whole {
			return reference.Different(c.File, got, c.Whole)
		}
		if got := kept.MarketZone(); got != c.MarketZone {
			return reference.Different(c.File, got, c.MarketZone)
		}
		rule, got := kept.NewsRule(), "[]"
		if rule != nil {
			got = fmt.Sprint([]any{rule.Kinds, rule.MinutesBefore, rule.MinutesAfter, rule.MinutesAfterFOMC, rule.FlattenMinutesBefore})
		}
		if want := fmt.Sprint(c.News); got != want {
			return reference.Different(c.File+": releases", got, want)
		}
		if c.Options != nil {
			// The Python has none of those that came since.
			options := slices.DeleteFunc(kept.Options(), func(one *pyjson.Object) bool { return writtenWhen[one.Text("name")] != nil })
			if got := said(options); got != *c.Options {
				return reference.Different("the form", got, *c.Options)
			}
		}
		return nil
	})
}

func TestARunChangesItsSettingsAsPythonDoes(t *testing.T) {
	type question struct {
		File    string  `json:"file"`
		Asked   string  `json:"asked"`
		Refused *string `json:"refused"`
		Whole   *string `json:"whole"`
		Kept    *string `json:"kept"`
		Before  *string `json:"before"`
	}
	reference.Each(t, "changes", func(c question) error {
		file, err := object(c.File)
		if err != nil {
			return err
		}
		asked, err := object(c.Asked)
		if err != nil {
			return err
		}
		live, err := Read(file)
		if err != nil {
			return err
		}
		untouched := pyjson.MustMarshal(live.Object(), pyjson.Style{})
		changed, changes, err := live.With(asked)
		if !bytes.Equal(pyjson.MustMarshal(live.Object(), pyjson.Style{}), untouched) {
			return fmt.Errorf("%s changed the settings it was made from", c.Asked)
		}
		if c.Refused != nil || err != nil {
			if c.Refused == nil || err == nil || err.Error() != *c.Refused {
				return reference.Different(c.Asked, err, c.Refused)
			}
			return nil
		}
		if kept, before := said(changes.Kept), said(changes.Before); kept != *c.Kept || before != *c.Before {
			return reference.Different(c.Asked, kept+" "+before, *c.Kept+" "+*c.Before)
		}
		want, err := object(*c.Whole)
		if err != nil {
			return err
		}
		whole, err := Read(want)
		if err != nil {
			return err
		}
		if got, want := said(changed.Object()), said(whole.Object()); got != want {
			return reference.Different(c.Asked, got, want)
		}
		return nil
	})
}

func TestASettingOfAnotherKindIsRefused(t *testing.T) {
	for _, wrong := range []string{
		`{"stoploss_percent": "-7"}`, `{"news_window": 1}`, `{"timezone": null}`, `{"closed_dates": [1]}`, `{"closed_dates": "05/11/2026"}`,
		`{"time_periods": [{"start_minute": 0, "end_minute": "a", "scale_percent": 5}]}`, `{"confidence_bands": [5]}`,
	} {
		file, err := object(wrong)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Read(file); err == nil {
			t.Errorf("%s was read", wrong)
		}
	}
	kept := Default()
	kept.Timezone = "Europe/Pariss"
	if _, err := kept.Rules(); err == nil {
		t.Error("a timezone that is none was taken")
	}
	kept = Default()
	kept.MarketTimezone = "Mars"
	if _, err := kept.Rules(); err == nil {
		t.Error("a timezone of the hours that is none was taken")
	}
}

func TestTheLiveConfigurationIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Config   string           `json:"config"`
		Capital  *reference.Float `json:"capital"`
		Settings string           `json:"settings"`
	}
	reference.Each(t, "live", func(c question) error {
		config, err := object(c.Config)
		if err != nil {
			return err
		}
		live := Live(config, (*float64)(c.Capital))
		if got := said(live.Object()); got != c.Settings {
			return reference.Different(c.Config, got, c.Settings)
		}
		return nil
	})
}

func TestOrdersSizedToTheDaysLossAreWrittenOnlyWhileTheyAre(t *testing.T) {
	const from = `{"trade": {"rules": [{"rule_type": "day_trading", "rule_config": {"max_day_loss_percent": -12}},
		{"rule_type": "risk_management", "rule_config": {%s}}],
		"config": {"position_management": {"performance_thresholds": {"stoploss_percent": -8}}}}}`
	read := func(risk string) Settings {
		config, err := object(fmt.Sprintf(from, risk))
		if err != nil {
			t.Fatal(err)
		}
		return Live(config, nil)
	}
	off, before := read(`"stop_overshoot_percent": 4`), read(``)
	if off.SizeToDayLoss || said(off.Object()) != said(before.Object()) || off.Object().Has("size_to_day_loss") {
		t.Error("a run whose orders are not sized to the day's loss says something of it")
	}
	on := read(`"size_to_day_loss": true, "stop_overshoot_percent": 4`)
	file, err := object(said(on.Object()))
	if err != nil {
		t.Fatal(err)
	}
	again, err := Read(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []Settings{on, again} {
		traded, err := s.Rules()
		if err != nil {
			t.Fatal(err)
		}
		if limit := traded.DayLimit; !limit.On || limit.Overshoot != 4 || limit.MaxLoss.Float() != -12 || limit.StopLoss.Float() != -8 {
			t.Errorf("the limit is %+v", limit)
		}
	}
	asked, _ := object(`{"size_to_day_loss": true, "max_day_loss": -10}`)
	changed, changes, err := off.With(asked)
	if err != nil || !changed.SizeToDayLoss || said(changes.Before) != `{"size_to_day_loss": false, "max_day_loss": -12}` {
		t.Errorf("changed to %+v, before %s: %v", changed.SizeToDayLoss, said(changes.Before), err)
	}
	wrong, _ := object(`{"stop_overshoot_percent": 21}`)
	if _, _, err := off.With(wrong); err == nil {
		t.Error("an allowance of 21 points was taken")
	}
}

// The rules that only a backtest has are written in its file while they are on, and read again from there.
func TestTheRulesOfABacktestAloneAreWrittenOnlyWhileTheyAreOn(t *testing.T) {
	plain := Default()
	for _, field := range Fields {
		if (strings.HasPrefix(field.Name, "limit_") || strings.HasPrefix(field.Name, "first_") || strings.HasPrefix(field.Name, "rest_")) &&
			(plain.Object().Has(field.Name) || field.Source != "") {
			t.Errorf("%s is written by a run without it, or said to be WATA's", field.Name)
		}
	}
	for _, one := range []struct{ asked, written string }{
		{`{"first_target_percent": 3}`, `"first_target_percent": 3, "first_share_percent": 50, "rest_stop": "price_paid", "turbo_min_price"`},
		{`{"first_target_percent": 2.5, "first_share_percent": 30, "rest_stop": "result", "rest_stop_percent": -2}`,
			`"first_target_percent": 2.5, "first_share_percent": 30, "rest_stop": "result", "rest_stop_percent": -2, "turbo_min_price"`},
		{`{"limit_reference": "ask", "limit_percent": 0.5}`,
			`"limit_reference": "ask", "limit_percent": 0.5, "limit_wait_seconds": 30, "limit_unfilled": "nothing", "limit_paid": "live", "no_entry_above`},
	} {
		asked, _ := object(one.asked)
		changed, _, err := plain.With(asked)
		if err != nil {
			t.Fatal(err)
		}
		file := said(changed.Object())
		if !strings.Contains(file, one.written) {
			t.Errorf("%s is written as %s", one.asked, file)
		}
		kept, _ := object(file)
		again, err := Read(kept)
		if err != nil || said(again.Object()) != file {
			t.Errorf("read again, it is %s: %v", said(again.Object()), err)
		}
	}
}
