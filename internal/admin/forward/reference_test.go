package forward

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func TestPythonSaysTheSameOfACheck(t *testing.T) {
	reference.Each(t, "said", func(c struct{ Entry, Judgement, Ended, Said string }) error {
		entry := read(t, c.Entry).(*pyjson.Object)
		judgement, _ := read(t, c.Judgement).(*pyjson.Object)
		if got := SaidLine(entry, judgement, c.Ended); got != c.Said {
			return reference.Different(c.Entry+" "+c.Judgement+" "+c.Ended, got, c.Said)
		}
		return nil
	})
}

func TestPythonDrawsTheSamePath(t *testing.T) {
	reference.Each(t, "results", func(c struct{ Trades, Results, Path, Day, Next string }) error {
		trades := []*pyjson.Object{}
		for _, one := range read(t, c.Trades).([]any) {
			trades = append(trades, one.(*pyjson.Object))
		}
		results, path, err := Results(trades)
		if err != nil {
			return err
		}
		if results == nil {
			results = []float64{}
		}
		if path == nil {
			path = []any{}
		}
		for _, pair := range [][2]string{{written(results), written(read(t, c.Results))}, {written(path), written(read(t, c.Path))}} {
			if pair[0] != pair[1] {
				return reference.Different(c.Trades, pair[0], pair[1])
			}
		}
		day, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		if got := nextWeekday(day).String(); got != c.Next {
			return reference.Different(c.Day, got, c.Next)
		}
		return nil
	})
}
