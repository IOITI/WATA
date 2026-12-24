package monitor

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
)

// settingsWith are the settings of the tests' configuration with some rules and settings of its own.
func settingsWith(t *testing.T, own, set *pyjson.Object) *settings {
	t.Helper()
	s, err := settingsOf(brokertest.Configured(t, pyjson.Obj("rules", own, "set", set), t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// given reads one of a question's values: a float is written as Python's hex, which is a text.
func given[T any](raw json.RawMessage) T {
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		panic(fmt.Sprintf("%s: %v", raw, err))
	}
	return value
}

func TestADayIsOverAndAReleaseIsAheadWhenPythonSaysIt(t *testing.T) {
	reference.Each(t, "days", func(c struct {
		Rules string
		Asked [][5]json.RawMessage
	}) error {
		s := settingsWith(t, brokertest.Object(t, c.Rules), &pyjson.Object{})
		for _, one := range c.Asked {
			at, sale := float64(given[reference.Float](one[0])), given[reference.Float](one[1])
			why := ""
			if text := given[*string](one[3]); text != nil {
				why = *text
			}
			if got := s.saleMoment(at); !sale.Is(got) {
				return fmt.Errorf("at %v the day sells at %v, Python %v", at, got, float64(sale))
			}
			if got, want := s.closed(at), given[bool](one[2]); got != want {
				return fmt.Errorf("at %v the day is over: %v, Python %v", at, got, want)
			}
			if got := s.flat(at); got != why {
				return fmt.Errorf("at %v nothing is held for %q, Python %q", at, got, why)
			}
			if got, want := s.hours.Open(pytime.FromTimestamp(at, time.UTC)), given[bool](one[4]); got != want {
				return fmt.Errorf("at %v the market is open: %v, Python %v", at, got, want)
			}
		}
		return nil
	})
}

func TestAResultDecidesTheExitPythonDecides(t *testing.T) {
	reference.Each(t, "exits", func(c struct {
		Play  string
		Asked [][4]json.RawMessage
	}) error {
		play := brokertest.Object(t, c.Play)
		s := settingsWith(t, play.In("rules"), play.In("set"))
		number := func(raw json.RawMessage) *float64 { return (*float64)(given[*reference.Float](raw)) }
		for _, one := range c.Asked {
			exit, is := s.exits.Decide(*number(one[0]), number(one[1]), number(one[2]))
			want := given[[]any](one[3])
			if is != (want != nil) || is && (exit.Reason != want[0] || (exit.Kind == rules.StopLoss) != want[1].(bool)) {
				return fmt.Errorf("%s gives %v %+v", one, is, exit)
			}
		}
		return nil
	})
}

func TestTheSalesToMakeAreTriedAgainAndSaidWhenPythonDoesIt(t *testing.T) {
	reference.Each(t, "intents", func(c struct{ Does [][6]json.RawMessage }) error {
		var all intents
		for i, one := range c.Does {
			now, id, what := float64(given[reference.Float](one[0])), given[string](one[1]), given[string](one[2])
			among := given[[]string](one[4])
			listed := func(id string) bool { return slices.Contains(among, id) }
			ids := func(some []*intent) []string {
				names := []string{}
				for _, each := range some {
					names = append(names, each.id)
				}
				return names
			}
			var got any
			switch what {
			case "want":
				wanted := given[[]any](one[3])
				direction, _ := wanted[1].(string)
				all.want(intent{id: id, direction: direction, reason: wanted[0].(string), urgent: wanted[2].(bool)}, now)
			case "due":
				got = ids(all.due(now, listed))
			case "failed":
				got = all.failed(id, "no", now)
			case "accepted":
				all.accepted(id, now)
			case "quoted":
				if decided := all.of(id); decided != nil {
					decided.quoted(float64(given[reference.Float](one[3])), now)
				}
			case "gone":
				got = ids(all.gone(listed))
			}
			if got != nil {
				if text, _ := json.Marshal(got); string(text) != string(one[3]) && string(text) != compact(one[3]) {
					return fmt.Errorf("step %d, %s of %s: %s, Python %s", i, what, id, text, one[3])
				}
			}
			kept := []string{}
			for _, each := range given[[][8]json.RawMessage](one[5]) {
				direction := ""
				if text := given[*string](each[2]); text != nil {
					direction = *text
				}
				kept = append(kept, fmt.Sprint(given[string](each[0]), given[string](each[1]), direction, given[bool](each[3]),
					float64(given[reference.Float](each[4])), float64(given[reference.Float](each[5])), given[int](each[6]), given[int](each[7])))
			}
			mine := []string{}
			for _, each := range all {
				mine = append(mine, fmt.Sprint(each.id, each.reason, each.direction, each.urgent, each.since, each.nextAt, each.attempts, each.alerts))
			}
			if !slices.Equal(mine, kept) {
				return fmt.Errorf("step %d, %s of %s: %v, Python %v", i, what, id, mine, kept)
			}
		}
		return nil
	})
}

func compact(raw json.RawMessage) string {
	text, _ := json.Marshal(given[any](raw))
	return string(text)
}

func TestTheIndexIsTheNewestQuoteOfTheFeed(t *testing.T) {
	reference.Each(t, "index", func(c struct{ Sent [][5]json.RawMessage }) error {
		now := 0.0
		x := &index{epic: "US100", now: func() float64 { return now }}
		for i, one := range c.Sent {
			now = float64(given[reference.Float](one[0]))
			x.take([]byte(given[string](one[1])))
			price, at, known := x.latest()
			wanted, when := given[*reference.Float](one[2]), given[*reference.Float](one[3])
			if known != (wanted != nil) || known && (!wanted.Is(price) || !when.Is(at)) || x.count() != given[int](one[4]) {
				return fmt.Errorf("after message %d (%s): %v at %v, %d kept; Python %s", i, one[1], price, at, x.count(), one[2:])
			}
		}
		return nil
	})
}

func TestTheLevelOfATurboIsReadInItsName(t *testing.T) {
	reference.Each(t, "levels", func(c struct {
		Name  *string
		Level *reference.Float
	}) error {
		described := &pyjson.Object{}
		if c.Name != nil {
			described.Set("Description", *c.Name)
		}
		got, want := levelOf(&saxo.Position{Raw: pyjson.Obj("DisplayAndFormat", described)}), 0.0
		if c.Level != nil {
			want = float64(*c.Level)
		}
		if got != want {
			return fmt.Errorf("%v, Python %v", got, want)
		}
		return nil
	})
}

func TestAPositionThatWasLostGetsTheRowOfItsPurchase(t *testing.T) {
	reference.Each(t, "adopted", func(c struct {
		Held, Row, Raises string
		Action            *string
	}) error {
		held, direction := saxo.PositionOf(brokertest.Object(t, c.Held)), ""
		if c.Action != nil {
			direction = *c.Action
		}
		row, err := rowOf(&held, direction)
		if err != nil || c.Raises != "" {
			if err == nil || err.Error() != c.Raises {
				return fmt.Errorf("%v, Python says %q", err, c.Raises)
			}
			return nil
		}
		if got, want := brokertest.Written(written(row)), brokertest.Written(brokertest.Object(t, c.Row)); got != want {
			return fmt.Errorf("%s\nPython %s", got, want)
		}
		return nil
	})
}

func TestAMonitorNeedsItsRules(t *testing.T) {
	for _, missing := range []string{"day_trading", "market_hours"} {
		day := pyjson.Obj("percent_profit_wanted_per_days", 1.7, "max_day_loss_percent", -25.0,
			"dont_enter_trade_if_day_profit_is_more_than", 1.25, "close_position_time", "21:55")
		c := brokertest.Configured(t, pyjson.Obj("rules", pyjson.Obj("day_trading", day)), t.TempDir())
		all := c.Section("trade").List("rules")
		c.Lay("trade.rules", slices.DeleteFunc(all, func(one any) bool { return one.(*pyjson.Object).Get("rule_type") == missing }))
		if _, err := settingsOf(c); err == nil || err.Error() != "Rule with type '"+missing+"' not found in the configuration." {
			t.Errorf("without %s: %v", missing, err)
		}
	}
}
