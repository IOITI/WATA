// Package recordedtest reads the made-up days of a market that the questions asked of Python trade on
// (conformance/markets.py).
package recordedtest

import (
	"encoding/json"
	"math"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/turbo"
)

// Rows are rows of numbers, which a question holds as one text; NaN for a null.
type Rows [][]float64

func (r *Rows) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	var rows [][]*float64
	if err := json.Unmarshal([]byte(text), &rows); err != nil {
		return err
	}
	for _, row := range rows {
		values := make([]float64, len(row))
		for i, x := range row {
			values[i] = math.NaN()
			if x != nil {
				values[i] = *x
			}
		}
		*r = append(*r, values)
	}
	return nil
}

// Moments are a row of moments, held in the same way.
type Moments []int64

func (m *Moments) UnmarshalJSON(data []byte) error {
	var text *string
	if err := json.Unmarshal(data, &text); err != nil || text == nil {
		return err
	}
	*m = Moments{}
	return json.Unmarshal([]byte(*text), (*[]int64)(m))
}

// Day is a day of the market: the index's bars, and those of its turbos.
type Day struct {
	Day       string  `json:"day"`
	Start     int64   `json:"start"`
	End       int64   `json:"end"`
	Index     Rows    `json:"index"`
	WithIndex bool    `json:"with_index"`
	WithAsset bool    `json:"with_asset"`
	Listened  Moments `json:"listened"`
	Turbos    []struct {
		ID        int64           `json:"id"`
		Direction turbo.Direction `json:"direction"`
		Level     reference.Float `json:"level"`
		Symbol    *string         `json:"symbol"`
		Issuer    *string         `json:"issuer"`
		Bars      Rows            `json:"bars"`
	} `json:"turbos"`
}

// Recorded is the day as a run reads it.
func (d *Day) Recorded() (*recorded.Day, error) {
	date, err := pytime.ParseDate(d.Day)
	if err != nil {
		return nil, err
	}
	var turbos []*recorded.Series
	for _, one := range d.Turbos {
		uic, currency := 1000+one.ID, "EUR"
		series := &recorded.Series{Turbo: recorded.Turbo{
			ID: one.ID, UIC: &uic, AssetType: "MiniFuture", Symbol: one.Symbol, Issuer: one.Issuer, Level: float64(one.Level),
			Direction: one.Direction, Currency: &currency,
		}}
		for _, bar := range one.Bars {
			series.Bars = append(series.Bars, recorded.Bar{
				At: int64(bar[0]), Open: bar[1], High: bar[2], Low: bar[3], Close: bar[4], AskOpen: bar[5], AskClose: bar[6], DelayMinutes: int32(bar[7]),
			})
		}
		turbos = append(turbos, series)
	}
	day := recorded.NewDay(date, d.Start, d.End, "us100", turbos, d.Listened)
	if d.WithAsset {
		day.Asset = &recorded.Asset{}
		for _, row := range d.Index {
			day.Asset.Add(int64(row[0]), row[4])
		}
	}
	if d.WithIndex {
		day.Index = &recorded.Index{}
		for _, row := range d.Index {
			if row[9] == 0 {
				continue
			}
			middle := func(i int) float64 {
				if math.IsNaN(row[i+4]) {
					return row[i]
				}
				return (row[i] + row[i+4]) / 2
			}
			day.Index.Add(int64(row[0]), recorded.IndexBar{Open: middle(1), High: middle(2), Low: middle(3), Close: middle(4)})
		}
	}
	return day, nil
}
