package rules

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// object reads settings as config.json gives them: the kinds of its numbers kept. The answers write a float in
// hexadecimal, as a text.
func object(t *testing.T, raw json.RawMessage) *pyjson.Object {
	t.Helper()
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return floats(value).(*pyjson.Object)
}

func floats(value any) any {
	switch v := value.(type) {
	case string:
		var x reference.Float
		if err := json.Unmarshal(fmt.Appendf(nil, "%q", v), &x); err == nil {
			return float64(x)
		}
	case *pyjson.Object:
		for key, one := range v.All() {
			v.Set(key, floats(one))
		}
	}
	return value
}

func TestTheAccountGuardIsPythons(t *testing.T) {
	type question struct {
		Settings json.RawMessage  `json:"settings"`
		Value    reference.Float  `json:"value"`
		Peak     *reference.Float `json:"peak"`
		On       bool             `json:"on"`
		Want     *string          `json:"want"`
	}
	reference.Each(t, "guard", func(c question) error {
		guard := AccountGuardFrom(object(t, c.Settings))
		if guard.On() != c.On {
			return reference.Different(string(c.Settings)+": on", guard.On(), c.On)
		}
		peak, want := 0.0, ""
		if c.Peak != nil {
			peak = float64(*c.Peak)
		}
		if c.Want != nil {
			want = *c.Want
		}
		if got := guard.Trip(float64(c.Value), peak); got != want {
			return reference.Different(fmt.Sprintf("%s, worth %v, highest %v", c.Settings, c.Value, peak), got, want)
		}
		return nil
	})
}

func TestTheDaysBreakersArePythons(t *testing.T) {
	type question struct {
		Settings json.RawMessage  `json:"settings"`
		Results  reference.Floats `json:"results"`
		Best     reference.Float  `json:"best"`
		Now      reference.Float  `json:"now"`
		On       bool             `json:"on"`
		Want     [2]string        `json:"want"`
	}
	reference.Each(t, "breakers", func(c question) error {
		breakers, results := DayBreakersFrom(object(t, c.Settings)), c.Results.Values()
		asked := fmt.Sprintf("%s after %v", c.Settings, results)
		if breakers.On() != c.On {
			return reference.Different(asked+": on", breakers.On(), c.On)
		}
		if best, now := BestAndNow(results); !c.Best.Is(best) || !c.Now.Is(now) {
			return reference.Different(asked+": the day's best and now", []float64{best, now}, []reference.Float{c.Best, c.Now})
		}
		if name, words := breakers.Refusal(results); [2]string{name, words} != c.Want {
			return reference.Different(asked, []string{name, words}, c.Want)
		}
		return nil
	})
}

func TestAnOrderRefusedForFundsIsSizedAgainAsPythonDoes(t *testing.T) {
	type question struct {
		BuyingPower json.RawMessage `json:"buying_power"`
		Percent     reference.Float `json:"percent"`
		Retries     int             `json:"retries"`
		On          bool            `json:"on"`
		Ask         reference.Float `json:"ask"`
		Attempt     int             `json:"attempt"`
		SizingAsk   reference.Float `json:"sizing_ask"`
		Previous    int             `json:"previous"`
		Sized       int             `json:"sized"`
		Next        int             `json:"next"`
	}
	reference.Each(t, "funds", func(c question) error {
		section := object(t, c.BuyingPower)
		if margins, is := section.Get("safety_margins").(*pyjson.Object); is {
			section.Set("safety_margins", floats(margins))
		}
		retry := FundsRetryFrom(section)
		asked := string(c.BuyingPower)
		if !c.Percent.Is(retry.Percent) || retry.Retries != c.Retries || retry.On() != c.On {
			return reference.Different(asked, retry, []any{c.Percent, c.Retries, c.On})
		}
		if got := SizingAsk(float64(c.Ask), retry.Margin(c.Attempt)); !c.SizingAsk.Is(got) {
			return reference.Different(fmt.Sprintf("%s: %v at attempt %d", asked, c.Ask, c.Attempt), got, c.SizingAsk)
		}
		if got := NextAmount(c.Previous, c.Sized); got != c.Next {
			return reference.Different(fmt.Sprintf("after %d turbos refused, %d sized", c.Previous, c.Sized), got, c.Next)
		}
		return nil
	})
}

func TestTheSourcesOfSignalsArePythons(t *testing.T) {
	type question struct {
		Value      json.RawMessage   `json:"value"`
		Live       []string          `json:"live"`
		Of         map[string]Source `json:"of"`
		Unattended []string          `json:"unattended"`
		Unheard    []string          `json:"unheard"`
	}
	reference.Each(t, "sources", func(c question) error {
		value, err := pyjson.Unmarshal(c.Value)
		if err != nil {
			return err
		}
		sources := SourcesFrom(value)
		for index, want := range c.Of {
			if got := sources.Of(index); got != want {
				return reference.Different(fmt.Sprintf("%s: the source of %s", c.Value, index), got, want)
			}
		}
		if got := sources.Unattended(c.Live); !slices.Equal(got, c.Unattended) {
			return reference.Different(fmt.Sprintf("%s, live on %v: unattended", c.Value, c.Live), got, c.Unattended)
		}
		if got := sources.Unheard(c.Live); !slices.Equal(got, c.Unheard) {
			return reference.Different(fmt.Sprintf("%s, live on %v: unheard", c.Value, c.Live), got, c.Unheard)
		}
		return nil
	})
}
