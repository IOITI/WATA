package trades

import (
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestAnExitIsGroupedAsPythonGroupsIt(t *testing.T) {
	type question struct {
		Reason *string `json:"reason"`
		Want   string  `json:"want"`
	}
	reference.Each(t, "exit_group", func(c question) error {
		reason := ""
		if c.Reason != nil {
			reason = *c.Reason
		}
		if got := ExitGroup(reason); got != c.Want {
			return reference.Different(reason, got, c.Want)
		}
		return nil
	})
}

// written is an answer as Python writes it in a file.
func written(answer any) string {
	return string(pyjson.MustMarshal(answer, pyjson.Style{Compact: true}))
}

// read are the closed trades of a question, as the database gives them to the Exits page.
func read(t *testing.T, text string) []Closed {
	t.Helper()
	rows, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	number := func(value any) *float64 {
		if x, is := pyjson.Number(value); is {
			return &x
		}
		return nil
	}
	var trades []Closed
	for _, one := range rows.([]any) {
		row := one.(*pyjson.Object)
		trade := Closed{Best: number(row.Get("max_performance_percent")), Held: number(row.Get("holding_seconds"))}
		trade.Reason, _ = row.Get("close_reason").(string)
		trade.Result, _ = pyjson.Number(row.Get("performance_percent"))
		trade.Profit, _ = pyjson.Number(row.Get("profit_loss"))
		if hour, is := pyjson.Whole(row.Get("open_hour")); is {
			weekday, _ := pyjson.Whole(row.Get("open_weekday"))
			trade.Opened = &Hour{int(weekday), int(hour)}
		}
		trades = append(trades, trade)
	}
	return trades
}

func TestHowTradesEndedIsPythons(t *testing.T) {
	type question struct {
		Trades string `json:"trades"`
		Want   string `json:"want"`
		Week   string `json:"week"`
	}
	reference.Each(t, "exits", func(c question) error {
		trades := read(t, c.Trades)
		exits := ExitsOf(trades)
		if got := written(exits.Object()); got != c.Want {
			return reference.Different(c.Trades, got, c.Want)
		}
		if got := written(HourRows(ByHour(trades))); got != c.Week {
			return reference.Different(c.Trades, got, c.Week)
		}
		return nil
	})
}

func TestTheBandsArePythons(t *testing.T) {
	reference.Each(t, "bands", func(c struct {
		Value      *reference.Float
		Confidence string
		Price      *string
	}) error {
		value := (*float64)(c.Value)
		price, known := Price(value)
		if Confidence(value) != c.Confidence || known != (c.Price != nil) || known && price != *c.Price {
			return fmt.Errorf("confidence %q, price %q, wanted %+v", Confidence(value), price, c)
		}
		if !slices.Contains(Confidences(), c.Confidence) || known && !slices.Contains(Prices(), price) {
			return fmt.Errorf("%q or %q is in no list", c.Confidence, price)
		}
		return nil
	})
	if len(Confidences()) != 5 || len(Prices()) != 5 {
		t.Errorf("%q, %q", Confidences(), Prices())
	}
}

func TestTradesAreGroupedAsPythonGroupsThem(t *testing.T) {
	type question struct {
		Trades string    `json:"trades"`
		Of     []*string `json:"of"`
		Order  *[]string `json:"order"`
		Want   string    `json:"want"`
	}
	reference.Each(t, "groups", func(c question) error {
		trades := read(t, c.Trades)
		key := func(place int) (string, bool) {
			if c.Of[place] == nil {
				return "", false
			}
			return *c.Of[place], true
		}
		groups := By(trades, key)
		if c.Order != nil {
			groups = Among(trades, *c.Order, key)
		}
		if got := written(Rows("price", groups)); got != c.Want {
			return reference.Different(c.Trades, got, c.Want)
		}
		return nil
	})
}

func TestHowLongATradeWasHeldIsPythons(t *testing.T) {
	type question struct {
		Seconds *reference.Float `json:"seconds"`
		Labels  []string         `json:"labels"`
		Want    *string          `json:"want"`
	}
	reference.Each(t, "holding", func(c question) error {
		got, known := HoldingTime((*float64)(c.Seconds))
		if known != (c.Want != nil) || known && got != *c.Want {
			return reference.Different("held so long", got, c.Want)
		}
		if !slices.Equal(HoldingTimes(), c.Labels) {
			return reference.Different("the holding times", HoldingTimes(), c.Labels)
		}
		return nil
	})
}

// GivenBack stands alone beside a backtest's groups.
func TestWhatWasGivenBackIsWrittenAlone(t *testing.T) {
	given := GivenBackOf([]Closed{{Result: 2, Best: new(10.0)}, {Result: -16, Best: new(3.0)}, {Result: 1, Best: new(1.0)}, {Result: -5}})
	want := `{"average_given_back":9.0,"turned_negative_count":1,"turned_negative_percent":33.33}`
	if got := written(given.Object()); got != want {
		t.Errorf("%s, not %s", got, want)
	}
}

// 23 of 160 are 14.375 %, which is rounded from exactly halfway: 100 x 23 / 160, not 23 / 160 x 100, which falls under it.
func TestAShareHalfwayBetweenTwoFiguresIsRoundedAsPythonRoundsIt(t *testing.T) {
	trades := slices.Concat(slices.Repeat([]Closed{{Result: 1}}, 23), slices.Repeat([]Closed{{Result: -1}}, 137))
	if rate := StatsOf(trades).WinRate; *rate != 14.38 {
		t.Errorf("won %v %% of them, wanted 14.38", *rate)
	}
}
