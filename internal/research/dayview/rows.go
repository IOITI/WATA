// Package dayview is a day of an asset with a script applied, as Claude reads it (chart_view): the script's bars of a
// window gathered into rows, each with its prices, the script's plots, the alerts it raised and the trades a run made in
// it; the day's figures and its swings; and what price did after each alert. Everything is pure: the study hands it the
// bars and the series the replay ran, the asset's ten-second closes and a run's trades.
package dayview

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Steps are what a row may gather, the shortest that keeps the window within the rows asked: seconds.
var Steps = []int{10, 20, 30, 60, 120, 180, 300, 600, 900, 1800, 3600, 7200}

// Digits are what a plot's values are written with in the table, in significant figures.
const Digits = 6

// Finite is a plot's value when it is a finite number; not for na, a colour or a boolean.
func Finite(value any) (float64, bool) {
	x, is := pyjson.Number(value)
	return x, is && !math.IsNaN(x) && !math.IsInf(x, 0)
}

// rounded is a figure as it is written, null when there is none.
func rounded(x float64, digits int) any {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return pynum.Round(x, digits)
}

// Price is a price at the asset's decimals, as it is when they are not known.
func Price(x float64, decimals *int) float64 {
	if decimals == nil {
		return x
	}
	return pynum.Round(x, *decimals)
}

// Clock is a moment (in milliseconds) as the table writes it: HH:MM, HH:MM:SS for rows under a minute.
func Clock(millis float64, zone *time.Location, seconds bool) string {
	layout := "15:04"
	if seconds {
		layout = "15:04:05"
	}
	return pytime.FromTimestamp(millis/1000, zone).Format(layout)
}

func priceText(x float64, decimals *int) string {
	if decimals == nil {
		return pynum.General(x, Digits)
	}
	return pynum.Fixed(x, *decimals)
}

// Panes are the plots that are prices (their median among the window's prices, half its range around them) and those
// that are not, drawn in a pane of their own. plots are the values of each, one a bar, by name.
func Panes(plots *pyjson.Object, low, high float64) (over, under []string) {
	margin := float64((high - low) * 0.5)
	for name := range plots.Keys() {
		var numbers []float64
		for _, value := range plots.List(name) {
			if x, is := Finite(value); is {
				numbers = append(numbers, x)
			}
		}
		if len(numbers) == 0 {
			continue
		}
		slices.Sort(numbers)
		if middle := numbers[len(numbers)/2]; low-margin <= middle && middle <= high+margin {
			over = append(over, name)
		} else {
			under = append(under, name)
		}
	}
	return over, under
}

// StepFor is the seconds one row gathers so that the bars opening at these moments (in milliseconds) fill so many rows
// at most (a bucket from 1970, empty ones taking none); 0 for a row a bar. barSeconds is 0 for range bars.
func StepFor(opens []int64, rows, barSeconds int) int {
	if len(opens) <= rows {
		return 0
	}
	for _, step := range Steps {
		if barSeconds != 0 && step <= barSeconds {
			continue
		}
		buckets := map[int64]bool{}
		for _, opening := range opens {
			buckets[pynum.FloorDivInt(opening, int64(step)*1000)] = true
		}
		if len(buckets) <= rows {
			return step
		}
	}
	return Steps[len(Steps)-1]
}

// StepSaid is what one row of the table holds: a bar, or the seconds, minutes or hours it gathers.
func StepSaid(step int) string {
	switch {
	case step == 0:
		return "a bar"
	case step < 60:
		return strconv.Itoa(step) + " s"
	case step < 3600:
		return strconv.Itoa(step/60) + " min"
	}
	return strconv.Itoa(step/3600) + " h"
}

// Row is a row of the table: the bars it gathers, and each plot at the last of them where it had a value.
type Row struct {
	At, End                int64 // when it begins and its last bar closed, in milliseconds
	Open, High, Low, Close float64
	Bars, First, Last      int // how many, and the first and last places among those gathered
	Plots                  map[string]float64
}

// Gather puts bars in rows of step seconds, a row a bar for 0. plots are the values of each plot, one a bar.
func Gather(made []bars.Candle, plots *pyjson.Object, step int) []Row {
	rows := []Row{}
	names := slices.Collect(plots.Keys())
	values := make([][]any, len(names))
	for i, name := range names {
		values[i] = plots.List(name)
	}
	for index, bar := range made {
		key := bar.OpenTime
		if step != 0 {
			key = pynum.FloorDivInt(bar.OpenTime, int64(step)*1000) * int64(step) * 1000
		}
		if step == 0 || len(rows) == 0 || rows[len(rows)-1].At != key {
			rows = append(rows, Row{At: key, Open: bar.Open, High: bar.High, Low: bar.Low, First: index, Plots: map[string]float64{}})
		}
		row := &rows[len(rows)-1]
		row.High, row.Low = max(row.High, bar.High), min(row.Low, bar.Low)
		row.Close, row.Bars, row.Last, row.End = bar.Close, row.Bars+1, index, bar.CloseTime
		for i, name := range names {
			if index < len(values[i]) {
				if x, is := Finite(values[i][index]); is {
					row.Plots[name] = x
				}
			}
		}
	}
	return rows
}

// rowOf is the row a moment falls in: the last that began by then; none before the first, or after the last ended.
func rowOf(rows []Row, millis float64) (int, bool) {
	place := sort.Search(len(rows), func(i int) bool { return float64(rows[i].At) > millis }) - 1
	if place < 0 || millis > float64(rows[place].End) && place == len(rows)-1 {
		return 0, false
	}
	return place, true
}

// Table writes the rows as CSV: their time, prices, bars, plots, the alerts raised and the trades made in each.
func Table(rows []Row, plots []string, alerts, trades map[int][]string, zone *time.Location, decimals *int, seconds bool) (columns []string, text string) {
	columns = append(append([]string{"time", "open", "high", "low", "close", "bars"}, plots...), "alerts", "trades")
	var out strings.Builder
	write := func(fields []string) {
		for i, field := range fields {
			if i > 0 {
				out.WriteByte(',')
			}
			if strings.ContainsAny(field, ",\"\r\n") {
				field = `"` + strings.ReplaceAll(field, `"`, `""`) + `"`
			}
			out.WriteString(field)
		}
		out.WriteByte('\n')
	}
	write(columns)
	for place, row := range rows {
		fields := []string{Clock(float64(row.At), zone, seconds)}
		for _, price := range []float64{row.Open, row.High, row.Low, row.Close} {
			fields = append(fields, priceText(price, decimals))
		}
		fields = append(fields, strconv.Itoa(row.Bars))
		for _, name := range plots {
			said := ""
			if x, there := row.Plots[name]; there {
				said = pynum.General(x, Digits)
			}
			fields = append(fields, said)
		}
		write(append(fields, strings.Join(counted(alerts[place]), " "), strings.Join(trades[place], " ")))
	}
	return columns, out.String()
}

// counted are titles in their order, one raised more than once written once with its count: Long×2.
func counted(titles []string) []string {
	var order []string
	counts := map[string]int{}
	for _, title := range titles {
		if counts[title] == 0 {
			order = append(order, title)
		}
		counts[title]++
	}
	for i, title := range order {
		if counts[title] > 1 {
			order[i] = title + "×" + strconv.Itoa(counts[title])
		}
	}
	return order
}
