package recorded

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/turbo"
)

// row is a bar as the questions write it: its start, the four of its bid, its ask as it opens and as it closes, its delay.
type row []any

func number(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case string:
		var x reference.Float
		if err := x.UnmarshalJSON(fmt.Appendf(nil, "%q", v)); err != nil {
			panic(err)
		}
		return float64(x)
	}
	return math.NaN()
}

func bars(rows []row) []Bar {
	var all []Bar
	for _, one := range rows {
		all = append(all, Bar{
			At: int64(number(one[0])), Open: number(one[1]), High: number(one[2]), Low: number(one[3]), Close: number(one[4]),
			AskOpen: number(one[5]), AskClose: number(one[6]), DelayMinutes: int32(number(one[7])),
		})
	}
	return all
}

func same(a, b float64) bool { return a == b || a != a && b != b }

// quoted says whether a quote is the one Python gave: its bid and its ask, or none.
func quoted(quote Quote, found bool, want []any) bool {
	if want == nil {
		return !found
	}
	return found && same(quote.Bid, number(want[0])) && same(quote.Ask, number(want[1])) && quote.HasAsk() == (want[1] != nil)
}

func TestATurbosBarsAreReadAsPythonReadsThem(t *testing.T) {
	type question struct {
		Bars     []row           `json:"bars"`
		Decimals int             `json:"decimals"`
		High     reference.Float `json:"high"`
		Changed  []bool          `json:"changed"`
		Inside   []bool          `json:"inside"`
		Asked    []struct {
			Boundary int64           `json:"boundary"`
			From     int             `json:"from"`
			Quote    []any           `json:"quote"`
			Next     []any           `json:"next"`
			Change   []any           `json:"change"`
			Alive    bool            `json:"alive"`
			Price    reference.Float `json:"price"`
			Below    reference.Float `json:"below"`
		} `json:"asked"`
	}
	reference.Each(t, "series", func(c question) error {
		series := &Series{Bars: bars(c.Bars)}
		if got := series.Decimals(); got != c.Decimals {
			return reference.Different(fmt.Sprint("decimals of ", c.Bars), got, c.Decimals)
		}
		if got := series.High(); !same(got, float64(c.High)) {
			return reference.Different("high", got, c.High)
		}
		for i := range series.Bars {
			if series.Changed(i) != c.Changed[i] || series.ChangedInside(i) != c.Inside[i] {
				return reference.Different(fmt.Sprintf("bar %d of %v changed", i, c.Bars), series.Changed(i), c.Changed[i])
			}
		}
		for _, one := range c.Asked {
			asked := fmt.Sprintf("at %d of %v", one.Boundary, c.Bars)
			if got := series.From(one.Boundary); got != one.From {
				return reference.Different("from "+asked, got, one.From)
			}
			if quote, found := series.QuoteAt(one.Boundary); !quoted(quote, found, one.Quote) {
				return reference.Different("quote "+asked, quote, one.Quote)
			}
			if quote, found := series.NextQuote(one.Boundary); !quoted(quote, found, one.Next) {
				return reference.Different("next quote "+asked, quote, one.Next)
			}
			at, place, found := series.LastChange(one.Boundary)
			if found != (one.Change != nil) || found && (at != number(one.Change[0]) || place != int(number(one.Change[1]))) {
				return reference.Different("last change "+asked, fmt.Sprint(at, place, found), one.Change)
			}
			if got := series.Alive(one.Boundary); got != one.Alive {
				return reference.Different("alive "+asked, got, one.Alive)
			}
			if got := series.TickBelow(float64(one.Price)); !one.Below.Is(got) {
				return reference.Different(fmt.Sprint("the tick under ", one.Price), got, one.Below)
			}
		}
		return nil
	})
}

func TestADayIsPythons(t *testing.T) {
	type question struct {
		Start  int64 `json:"start"`
		End    int64 `json:"end"`
		Turbos []struct {
			ID        int64           `json:"id"`
			Level     reference.Float `json:"level"`
			Direction turbo.Direction `json:"direction"`
			Bars      []row           `json:"bars"`
		} `json:"turbos"`
		Listened []int64 `json:"listened"`
		Long     []int64 `json:"long"`
		Short    []int64 `json:"short"`
		Minutes  int     `json:"minutes"`
		First    *int64  `json:"first"`
		Last     *int64  `json:"last"`
		Heard    []bool  `json:"heard"`
		Shares   [][]any `json:"shares"`
	}
	reference.Each(t, "day", func(c question) error {
		var turbos []*Series
		for _, one := range c.Turbos {
			turbos = append(turbos, &Series{Turbo: Turbo{ID: one.ID, Level: float64(one.Level), Direction: one.Direction}, Bars: bars(one.Bars)})
		}
		day := NewDay(pytime.NewDate(2026, 10, 14), c.Start, c.End, "us100", turbos, c.Listened)
		for direction, want := range map[turbo.Direction][]int64{turbo.Long: c.Long, turbo.Short: c.Short} {
			var got []int64
			for _, one := range day.Of(direction) {
				got = append(got, one.Turbo.ID)
			}
			if !slices.Equal(got, want) {
				return reference.Different(string(direction), got, want)
			}
		}
		if day.Empty() != (len(c.Turbos) == 0) {
			return fmt.Errorf("empty: %v with %d turbos", day.Empty(), len(c.Turbos))
		}
		if got := day.Minutes(); got != c.Minutes {
			return reference.Different("minutes", got, c.Minutes)
		}
		first, last, any := day.Span()
		if any != (c.First != nil) || any && (first != *c.First || last != *c.Last) {
			return reference.Different("span", fmt.Sprint(first, last, any), fmt.Sprint(c.First, c.Last))
		}
		for i, want := range c.Heard {
			boundary := c.Start - Step + int64(i)*Step
			if got := day.Listened(boundary); got != want {
				return reference.Different(fmt.Sprintf("listened at %d", boundary), got, want)
			}
			if got := day.ListenedBetween(boundary, boundary+Step); got != want {
				return reference.Different(fmt.Sprintf("listened from %d", boundary), got, want)
			}
		}
		for _, one := range c.Shares {
			for range 2 { // the second time as the first
				share, known := day.ListenedShare(int64(number(one[0])), int64(number(one[1])))
				if known != (one[2] != nil) || known && share != number(one[2]) {
					return reference.Different(fmt.Sprint("share of ", one[:2]), share, one[2])
				}
			}
		}
		return nil
	})
}

func TestAMomentIsPythons(t *testing.T) {
	type question struct {
		Moment   reference.Float `json:"moment"`
		Boundary int64           `json:"boundary"`
		UTC      string          `json:"utc"`
		Zone     string          `json:"zone"`
		Day      string          `json:"day"`
		Bounds   [2]int64        `json:"bounds"`
	}
	reference.Each(t, "moments", func(c question) error {
		if got := Boundary(float64(c.Moment)); got != c.Boundary {
			return reference.Different(fmt.Sprint(c.Moment), got, c.Boundary)
		}
		if got := UTC(float64(c.Moment)); got != c.UTC {
			return reference.Different(fmt.Sprint(c.Moment), got, c.UTC)
		}
		day, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		if start, end := Bounds(day, pytime.MustZone(c.Zone)); start != c.Bounds[0] || end != c.Bounds[1] {
			return reference.Different(c.Day+" in "+c.Zone, []int64{start, end}, c.Bounds)
		}
		return nil
	})
}
