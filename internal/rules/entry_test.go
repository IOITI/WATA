package rules_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// asked are a backtest's settings in a question, as the rules take them.
type asked struct {
	*settings.Rules
	said string
}

func (a *asked) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, &a.said); err != nil {
		return err
	}
	value, err := pyjson.UnmarshalString(a.said)
	if err != nil {
		return err
	}
	read, err := settings.Read(value.(*pyjson.Object))
	if err != nil {
		return err
	}
	a.Rules, err = read.Rules()
	return err
}

func number(x *reference.Float) *float64 { return (*float64)(x) }

func TestAnEntryIsRefusedAsPythonRefusesIt(t *testing.T) {
	type question struct {
		Settings   asked             `json:"settings"`
		Action     turbo.Direction   `json:"action"`
		Indice     string            `json:"indice"`
		Decided    reference.Float   `json:"decided_at"`
		Alert      reference.Float   `json:"alert_at"`
		Open       []turbo.Direction `json:"open_directions"`
		Day        reference.Float   `json:"day_percent"`
		LastLoss   *reference.Float  `json:"last_loss_at"`
		Entries    int               `json:"entries_today"`
		Confidence *reference.Float  `json:"confidence"`
		Value      *reference.Float  `json:"account_value"`
		Peak       reference.Float   `json:"account_peak"`
		Guarded    *reference.Float  `json:"guard_paused_at"`
		Results    reference.Floats  `json:"day_results"`
		Want       *[2]string        `json:"want"`
		Stands     bool              `json:"stands"`
	}
	reference.Each(t, "entry", func(c question) error {
		moment := rules.Moment{
			Now: float64(c.Decided), SignalAt: float64(c.Alert), Direction: c.Action, Indice: c.Indice, Confidence: number(c.Confidence),
			Open: c.Open, Day: float64(c.Day), Results: c.Results.Values(), Trades: c.Entries, Peak: float64(c.Peak),
		}
		if c.LastLoss != nil {
			moment.LastLoss = float64(*c.LastLoss)
		}
		if c.Value != nil {
			moment.Value, moment.ValueKnown = float64(*c.Value), true
		}
		if c.Guarded != nil {
			moment.GuardedSince = float64(*c.Guarded)
		}
		got, want := "", ""
		if refused := c.Settings.Entry.Check(&moment); refused != nil {
			got = refused.Rule + ": " + refused.Error()
		}
		if c.Want != nil {
			want = c.Want[0] + ": " + c.Want[1]
		}
		if got != want {
			return reference.Different(fmt.Sprintf("%s\n%+v", c.Settings.said, moment), got, want)
		}
		if stands := c.Settings.Entry.SignalStands(moment.Now, moment.SignalAt, c.Indice, moment.Confidence); stands != c.Stands {
			return reference.Different(fmt.Sprintf("%s\n%+v stands", c.Settings.said, moment), stands, c.Stands)
		}
		return nil
	})
}

func TestAnOrderIsSizedAsPythonSizesIt(t *testing.T) {
	type question struct {
		Settings   asked            `json:"settings"`
		Minute     int              `json:"minute"`
		Confidence *reference.Float `json:"confidence"`
		Power      reference.Float  `json:"power"`
		Ask        reference.Float  `json:"ask"`
		Scale      reference.Float  `json:"scale"`
		Funds      reference.Float  `json:"funds"`
		Units      int              `json:"units"`
	}
	reference.Each(t, "size", func(c question) error {
		size := &c.Settings.Size
		scale := size.Scale(c.Minute, number(c.Confidence))
		if !c.Scale.Is(scale) {
			return reference.Different(fmt.Sprintf("%s\nscale at minute %d", c.Settings.said, c.Minute), scale, c.Scale)
		}
		if funds := size.Funds(float64(c.Power), scale); !c.Funds.Is(funds) {
			return reference.Different(fmt.Sprintf("%s\nfunds of %v", c.Settings.said, c.Power), funds, c.Funds)
		}
		if units := size.Units(float64(c.Power), float64(c.Ask), scale); units != c.Units {
			return reference.Different(fmt.Sprintf("%s\nturbos at %v for %v", c.Settings.said, c.Ask, c.Power), units, c.Units)
		}
		return nil
	})
}

func TestAPositionIsSoldAsPythonSellsIt(t *testing.T) {
	type question struct {
		Settings asked           `json:"settings"`
		Opened   reference.Float `json:"opened"`
		Bid      reference.Float `json:"bid"`
		Result   reference.Float `json:"result"`
		Best     reference.Float `json:"best"`
		Day      reference.Float `json:"day"`
		Want     *struct {
			Kind   string          `json:"kind"`
			Reason string          `json:"reason"`
			Level  reference.Float `json:"level"`
		} `json:"want"`
	}
	reference.Each(t, "exit", func(c question) error {
		result := rules.Result(float64(c.Opened), float64(c.Bid))
		if !c.Result.Is(result) {
			return reference.Different(fmt.Sprintf("result of %v at %v", c.Opened, c.Bid), result, c.Result)
		}
		asked := fmt.Sprintf("%s\nat %v, best %v, day %v", c.Settings.said, result, c.Best, c.Day)
		exit, sold := c.Settings.Exits.Decide(result, number(&c.Best), number(&c.Day))
		if sold != (c.Want != nil) {
			return reference.Different(asked, exit, c.Want)
		}
		if sold && (exit.Kind != c.Want.Kind || exit.Reason != c.Want.Reason || !c.Want.Level.Is(exit.Level(float64(c.Opened)))) {
			return reference.Different(asked, exit, *c.Want)
		}
		return nil
	})
}

func TestWhatIsNotKnownIsNotJudged(t *testing.T) {
	kept := settings.Default()
	kept.Trailing = true
	taken, err := kept.Rules()
	if err != nil {
		t.Fatal(err)
	}
	best, day := 30.0, 1.6
	if exit, sold := taken.Exits.Decide(2, &best, &day); !sold || exit.Kind != rules.Trailing {
		t.Errorf("fallen from its best, it gave %v", exit)
	}
	if exit, sold := taken.Exits.Decide(2, nil, &day); !sold || exit.Kind != rules.DayTarget {
		t.Errorf("its best not known, it gave %v", exit)
	}
	if exit, sold := taken.Exits.Decide(2, nil, nil); sold {
		t.Errorf("nor the day's result, it gave %v", exit)
	}
}

func TestTradesAreCompoundedAsPythonDoes(t *testing.T) {
	type question struct {
		Results reference.Floats `json:"results"`
		Want    reference.Float  `json:"want"`
	}
	reference.Each(t, "compounded", func(c question) error {
		if got := rules.Compounded(c.Results.Values()); !c.Want.Is(got) {
			return reference.Different(fmt.Sprint(c.Results), got, c.Want)
		}
		return nil
	})
}

func TestARefusedEntrySellsTheOtherSideAsPythonSays(t *testing.T) {
	type question struct {
		Config  json.RawMessage `json:"config"`
		Closes  bool            `json:"closes"`
		Reason  string          `json:"reason"`
		Side    turbo.Direction `json:"side"`
		Closed  int             `json:"closed"`
		Unsold  *string         `json:"unsold"`
		Said    string          `json:"said"`
		NotSold string          `json:"not_sold"`
	}
	reference.Each(t, "refused", func(c question) error {
		value, err := pyjson.Unmarshal(c.Config)
		if err != nil {
			return err
		}
		config, _ := value.(*pyjson.Object)
		if closes := rules.CloseOnRefusedEntry(config); closes != c.Closes {
			return reference.Different(string(c.Config), closes, c.Closes)
		}
		unsold := ""
		if c.Unsold != nil {
			unsold = *c.Unsold
		}
		if said := rules.SoldOtherSide(c.Reason, c.Side, c.Closed, unsold); said != c.Said {
			return reference.Different(c.Reason, said, c.Said)
		}
		if said := rules.OtherSideNotSold(c.Reason, c.Side, "Saxo's answer: 503"); said != c.NotSold {
			return reference.Different(c.Reason, said, c.NotSold)
		}
		return nil
	})
}

func TestASaleIsTriedAgainWhenPythonTriesIt(t *testing.T) {
	type question struct {
		Attempts int             `json:"attempts"`
		Age      reference.Float `json:"age"`
		Want     reference.Float `json:"want"`
	}
	reference.Each(t, "retry", func(c question) error {
		if got := rules.RetryAfter(c.Attempts, float64(c.Age)); !c.Want.Is(got) {
			return reference.Different(fmt.Sprintf("after %d tries in %v s", c.Attempts, c.Age), got, c.Want)
		}
		return nil
	})
}
