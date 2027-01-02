package book

import (
	"fmt"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// moments are the columns that the database gives as moments.
var moments = map[string]bool{"requested_at": true, "answered_at": true, "tick_at": true, "raised_at": true, "decided_at": true}

// read reads rows as the database gives them.
func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return dated(t, value)
}

func dated(t *testing.T, value any) any {
	t.Helper()
	switch v := value.(type) {
	case []any:
		for i := range v {
			v[i] = dated(t, v[i])
		}
	case *pyjson.Object:
		for key, one := range v.Clone().All() {
			if written, is := one.(string); is && moments[key] {
				at, _, err := pytime.Parse(written)
				if err != nil {
					t.Fatal(err)
				}
				v.Set(key, at)
				continue
			}
			v.Set(key, dated(t, one))
		}
	}
	return value
}

func objects(value any) []*pyjson.Object {
	list, _ := value.([]any)
	all := make([]*pyjson.Object, len(list))
	for i := range list {
		all[i] = list[i].(*pyjson.Object)
	}
	return all
}

var written = pyjson.Style{Unicode: true, Default: func(value any) (any, error) {
	switch v := value.(type) {
	case time.Time:
		return pytime.ISO(v), nil
	case pytime.Date:
		return v.String(), nil
	}
	return nil, fmt.Errorf("a %T is not written", value)
}}

// same holds an answer to Python's, both as JSON.
func same(asked string, answer any, python string) error {
	if said := reference.Spaced(string(pyjson.MustMarshal(answer, written))); said != python {
		at := 0
		for at < min(len(said), len(python)) && said[at] == python[at] {
			at++
		}
		from := max(0, at-80)
		return reference.Different(asked, said[from:min(len(said), at+120)], python[from:min(len(python), at+120)])
	}
	return nil
}

func TestWhatSaxoDidNotTake(t *testing.T) {
	reference.Each(t, "refusals", func(c struct {
		Rows, Runs string
		Orders     []string
		ByOrder    string `json:"by_order"`
	}) error {
		if err := same("runs", Refusals(objects(read(t, c.Rows))), c.Runs); err != nil {
			return err
		}
		// Python gives the requests of each order apart, only of those that have some.
		var orders []*pyjson.Object
		for _, id := range c.Orders {
			orders = append(orders, pyjson.Obj("order_id", id))
		}
		attach(orders, objects(read(t, c.Rows)))
		python := read(t, c.ByOrder).(*pyjson.Object)
		for _, order := range orders {
			expected := []any{}
			if id := order.Get("order_id").(string); python.Has(id) {
				expected = python.Get(id).([]any)
			}
			if err := same(order.Get("order_id").(string), order.Get("requests"), string(pyjson.MustMarshal(expected, written))); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestTheWayOfASignal(t *testing.T) {
	reference.Each(t, "ways", func(c struct{ Parts, Answer, Address, Of string }) error {
		if c.Parts == "" {
			signal, is := ParseSignal(c.Address)
			var of any
			switch {
			case is && signal.ID != "":
				of = []any{"uuid", signal.ID}
			case is:
				of = []any{"engine", signal.Row}
			}
			return same(c.Address, of, c.Of)
		}
		parts := read(t, c.Parts).(*pyjson.Object)
		one := func(name string) *pyjson.Object { row, _ := parts.Get(name).(*pyjson.Object); return row }
		way := &Way{Engine: one("engine"), Run: one("run"), Journal: one("journal"), Orders: objects(parts.Get("orders")), Requests: objects(parts.Get("requests")), Sold: objects(parts.Get("sold_for_it"))}
		return same(c.Parts, pyjson.ObjectOrNull(way.Object()), c.Answer)
	})
}

func number(value any) *float64 {
	if x, is := pyjson.Number(value); is {
		return &x
	}
	return nil
}

func whole(value any) *int {
	if n, is := pyjson.Whole(value); is {
		return new(int(n))
	}
	return nil
}

func words(value any) *string {
	if text, is := value.(string); is {
		return &text
	}
	return nil
}

func TestWhatTradesMade(t *testing.T) {
	reference.Each(t, "performances", func(c struct {
		Trades, Answer string
		Before         reference.Float
	}) error {
		var trades []ended
		for _, row := range objects(read(t, c.Trades)) {
			day, err := time.Parse(time.DateOnly, row.Get("day").(string))
			if err != nil {
				return err
			}
			trades = append(trades, ended{On: day, Direction: words(row.Get("direction")), Name: words(row.Get("name")), Percent: number(row.Get("percent")), Euros: number(row.Get("euros"))})
		}
		return same(c.Trades, performanceOf(trades, float64(c.Before)).Object(), c.Answer)
	})
}

func TestHowTradesEnded(t *testing.T) {
	reference.Each(t, "exits", func(c struct{ Trades, Answer string }) error {
		var trades []sold
		for _, row := range objects(read(t, c.Trades)) {
			one := sold{
				Reason: words(row.Get("close_reason")), Percent: number(row.Get("performance_percent")), Best: number(row.Get("max_performance_percent")), Euros: number(row.Get("profit_loss")), Paid: number(row.Get("open_price")),
				Hour: whole(row.Get("open_hour")), Weekday: whole(row.Get("open_weekday")), Seconds: number(row.Get("holding_seconds")), worst: number(row.Get("min_performance_percent")),
			}
			if row.Get("journaled") == true {
				one.signal = &itsSignal{Confidence: number(row.Get("confidence")), Delay: number(row.Get("signal_delay_seconds"))}
				one.rule, _ = row.Get("rule_name").(string)
			}
			trades = append(trades, one)
		}
		return same(c.Trades, exitsOf(trades), c.Answer)
	})
}
