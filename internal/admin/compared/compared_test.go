package compared

import (
	"fmt"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func rows(t *testing.T, value any, column string) (found []*pyjson.Object) {
	list, _ := value.([]any)
	for _, one := range list {
		row := one.(*pyjson.Object)
		if text, is := row.Get(column).(string); is {
			at, _, err := pytime.Parse(text)
			if err != nil {
				t.Fatal(err)
			}
			row.Set(column, at)
		}
		found = append(found, row)
	}
	return found
}

func TestComparisonsArePythons(t *testing.T) {
	reference.Each(t, "compare", func(c struct {
		In      string
		Default int
		Want    string
	}) error {
		value, err := pyjson.UnmarshalString(c.In)
		if err != nil {
			return err
		}
		in := value.(*pyjson.Object)
		bars := in.Get("bars").(*pyjson.Object)
		if got := DefaultTolerance(bars); got != c.Default {
			return fmt.Errorf("%s: a tolerance of %d, not %d", c.In, got, c.Default)
		}
		tolerance, _ := pyjson.Whole(in.Get("tolerance"))
		found := Compare(rows(t, in.Get("wata"), "bar_time"), rows(t, in.Get("tradingview"), "signal_timestamp"), int(tolerance))
		got, err := pyjson.Marshal(found.Object(), pyjson.Style{Default: func(value any) (any, error) {
			return pytime.ISO(value.(time.Time)), nil
		}})
		if err != nil {
			return err
		}
		if string(got) != c.Want {
			return fmt.Errorf("%s: got %s\nwanted %s", c.In, got, c.Want)
		}
		return nil
	})
}
