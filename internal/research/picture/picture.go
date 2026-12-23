package picture

import (
	"time"

	"github.com/IOITI/wata/internal/bars"
)

const (
	Width, Height = 1280, 720
	MostPlots     = 4
)

type Chart struct {
	Bars       []bars.Candle
	Plots      []Plot
	Begin, End int64
	Zone       *time.Location
	Title      string
	Alerts     []Alert
	Trades     []Trade
	Decimals   *int
}

type Plot struct {
	Name   string
	Values []any
}

type Alert struct {
	Title  any
	Action string
	At     int64
}

type Trade struct {
	ID, Direction, Result, AssetIn, AssetOut any
	In, Out                                  *float64
}

func Draw(Chart) ([]byte, error) { return nil, nil }
