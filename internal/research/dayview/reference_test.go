package dayview

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func read(text string) any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		panic(err)
	}
	return value
}

func object(text string) *pyjson.Object { return read(text).(*pyjson.Object) }

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func number(value any) float64 {
	x, is := pyjson.Number(value)
	if !is {
		panic(fmt.Sprint(value, " is no number"))
	}
	return x
}

func candles(text string) []bars.Candle {
	var made []bars.Candle
	for _, one := range read(text).([]any) {
		row := one.([]any)
		made = append(made, bars.Candle{
			OpenTime: int64(number(row[0])), OHLC: bars.OHLC{Open: number(row[1]), High: number(row[2]), Low: number(row[3]), Close: number(row[4])},
			Volume: 1, CloseTime: int64(number(row[6])),
		})
	}
	return made
}

func TestPythonTabulatesTheSame(t *testing.T) {
	reference.Each(t, "rows", func(c struct {
		Bars, Plots, Alerts, Trades, Zone, Said, Text, Lines, Panes, Low, High string
		Names, Columns                                                         []string
		Asked, Step                                                            int
		Decimals                                                               *int
		Seconds                                                                bool
		Barseconds                                                             int `json:"bar_seconds"`
	}) error {
		made, plots := candles(c.Bars), object(c.Plots)
		var opens []int64
		for _, bar := range made {
			opens = append(opens, bar.OpenTime)
		}
		if step := StepFor(opens, c.Asked, c.Barseconds); step != c.Step || StepSaid(step) != c.Said {
			return reference.Different(c.Bars, step, c.Step)
		}
		rows := Gather(made, plots, c.Step)
		var trades []*pyjson.Object
		for _, one := range read(c.Trades).([]any) {
			trades = append(trades, one.(*pyjson.Object))
		}
		byRow, lines := Trades(trades, rows)
		if got := written(lines); got != c.Lines {
			return reference.Different(c.Trades, got, c.Lines)
		}
		alerts := map[int][]string{}
		for key, titles := range object(c.Alerts).All() {
			place, _ := strconv.Atoi(key)
			for _, title := range titles.([]any) {
				alerts[place] = append(alerts[place], title.(string))
			}
		}
		columns, text := Table(rows, c.Names, alerts, byRow, pytime.MustZone(c.Zone), c.Decimals, c.Seconds)
		if text != c.Text || !slices.Equal(columns, c.Columns) {
			return reference.Different(fmt.Sprint(c.Bars, c.Plots, c.Trades), text, c.Text)
		}
		low, _ := strconv.ParseFloat(c.Low, 64)
		high, _ := strconv.ParseFloat(c.High, 64)
		over, under := Panes(plots, low, high)
		if got := written([]any{texts(over), texts(under)}); got != c.Panes {
			return reference.Different(c.Plots, got, c.Panes)
		}
		return nil
	})
}

func texts(names []string) []any {
	out := []any{}
	for _, name := range names {
		out = append(out, name)
	}
	return out
}

func assetOf(text string, side string) *recorded.Asset {
	var rows bars.Rows
	for _, one := range read(text).([]any) {
		row := one.([]any)
		price := func(i int) float64 {
			if row[i] == nil {
				return bars.Missing()
			}
			return number(row[i])
		}
		rows.Add(int64(number(row[0])), bars.OHLC{Open: price(1), High: price(2), Low: price(3), Close: price(4)},
			bars.OHLC{Open: price(5), High: price(6), Low: price(7), Close: price(8)}, 1)
	}
	return recorded.NewAsset(rows, bars.Side(side))
}

func TestPythonMeasuresTheSameMoves(t *testing.T) {
	reference.Each(t, "moves", func(c struct {
		Rows, Side, Alerts string
		ByTitle            string `json:"by_title"`
	}) error {
		series := assetOf(c.Rows, c.Side)
		var alerts []Raised
		for _, one := range read(c.Alerts).([]any) {
			alert := one.(*pyjson.Object)
			action := alert.Text("action")
			moved := MovedAt(series, number(alert.Get("at")), action)
			var got any
			if moved != nil {
				got = pyjson.Obj("after", moved.After, "best", moved.Best, "worst", moved.Worst)
			}
			if got, want := written(got), written(alert.Get("moves")); got != want {
				return reference.Different(fmt.Sprint(c.Rows, alert.Get("at"), action), got, want)
			}
			alerts = append(alerts, Raised{alert.Text("title"), action, moved})
		}
		if got := written(ByTitle(alerts)); got != c.ByTitle {
			return reference.Different(c.Alerts, got, c.ByTitle)
		}
		return nil
	})
}

func TestPythonReadsTheSameDay(t *testing.T) {
	reference.Each(t, "day", func(c struct {
		Times                        []int64
		Closes                       reference.Floats
		Begin, End                   float64
		Open                         reference.Float
		Zone, Prices, Levels, Swings string
		Decimals                     *int
	}) error {
		series := &recorded.Asset{Times: c.Times, Closes: c.Closes.Values()}
		zone := pytime.MustZone(c.Zone)
		var prices any
		if found := Prices(series, c.Begin, c.End, zone, c.Decimals); found != nil {
			prices = found
		}
		for _, one := range []struct{ got, want string }{
			{written(prices), c.Prices},
			{written(Levels(series, c.Begin, c.End, float64(c.Open), zone, c.Decimals)), c.Levels},
			{written(Swings(series, c.Begin, c.End, zone, c.Decimals)), c.Swings},
		} {
			if one.got != one.want {
				return reference.Different(fmt.Sprint(c.Times, c.Closes, c.Begin, c.End, c.Open, c.Zone), one.got, one.want)
			}
		}
		return nil
	})
}

func TestPythonReadsTheSameMoments(t *testing.T) {
	reference.Each(t, "moment", func(c struct {
		Text, Zone, Clock string
		Epoch             *reference.Float
		Millis            reference.Float
		Seconds           bool
	}) error {
		at, is := Epoch(c.Text)
		if is != (c.Epoch != nil) || is && !c.Epoch.Is(at) {
			return reference.Different(c.Text, at, c.Epoch)
		}
		if got := Clock(float64(c.Millis), pytime.MustZone(c.Zone), c.Seconds); got != c.Clock {
			return reference.Different(fmt.Sprint(c.Millis, c.Zone), got, c.Clock)
		}
		return nil
	})
}

func TestPythonCutsTheSame(t *testing.T) {
	reference.Each(t, "fit", func(c struct {
		FitsAt int `json:"fits_at"`
		Built  [][4]int
		Answer string
	}) error {
		var built [][4]int
		answer := Fit(func(cut Cut) *pyjson.Object {
			built = append(built, [4]int{cut.Listed, cut.Plots, cut.Coarser, cut.Swings})
			return pyjson.Obj("at", len(built)-1, "cut", cut.Said())
		}, 1000, func(found *pyjson.Object) int {
			if at, _ := pyjson.Whole(found.Get("at")); int(at) >= c.FitsAt {
				return 1000
			}
			return 1001
		})
		if got := written(answer); !slices.Equal(built, c.Built) || got != c.Answer {
			return reference.Different(fmt.Sprint(c.FitsAt, built), got, c.Answer)
		}
		return nil
	})
}
