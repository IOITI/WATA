package prices

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// rowsOf reads rows as the questions write them: each figure as Python writes it, "-" for None.
func rowsOf(t *testing.T, table string) bars.Rows {
	var rows bars.Rows
	if table == "" {
		return rows
	}
	for _, line := range strings.Split(table, ";") {
		words := strings.Fields(line)
		price := func(i int) float64 {
			if words[i] == "-" {
				return bars.Missing()
			}
			value, err := strconv.ParseFloat(words[i], 64)
			if err != nil || math.IsNaN(value) {
				t.Fatal(words[i])
			}
			return value
		}
		at, _ := strconv.ParseInt(words[0], 10, 64)
		updates, _ := strconv.ParseInt(words[9], 10, 64)
		rows.Add(at, bars.OHLC{Open: price(1), High: price(2), Low: price(3), Close: price(4)},
			bars.OHLC{Open: price(5), High: price(6), Low: price(7), Close: price(8)}, updates)
	}
	return rows
}

func said(t *testing.T, value any) string {
	text, err := pyjson.Marshal(value, pyjson.Style{})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestWhatEachDaySaysAndWhenTheSpreadIsWide(t *testing.T) {
	reference.Each(t, "statistics", func(c struct {
		Zone     string `json:"zone"`
		Start    int    `json:"start"`
		End      int    `json:"end"`
		Weekends bool   `json:"weekends"`
		Spread   bool   `json:"spread"`
		Rows     string `json:"rows"`
		Cut      int    `json:"cut"`
		Daily    string `json:"daily"`
		Slots    string `json:"slots"`
	}) error {
		zone, err := pytime.Zone(c.Zone)
		if err != nil {
			return err
		}
		trading := func(moment time.Time) bool {
			here := moment.In(zone)
			weekend := here.Weekday() == time.Saturday || here.Weekday() == time.Sunday
			return (c.Weekends || !weekend) && c.Start <= here.Hour() && here.Hour() < c.End
		}
		rows := rowsOf(t, c.Rows)
		daily, slots := NewDaily(zone, trading, c.Spread), NewBySlot(zone)
		for _, page := range []bars.Rows{rows.Slice(0, c.Cut), rows.Slice(c.Cut, rows.Len())} {
			daily.Add(page)
			slots.Add(page)
		}
		if got := said(t, daily.Result()); got != c.Daily {
			return reference.Different(c.Zone+" days of "+c.Rows, got, c.Daily)
		}
		if got := said(t, slots.Result()); got != c.Slots {
			return reference.Different(c.Zone+" slots of "+c.Rows, got, c.Slots)
		}
		return nil
	})
}
