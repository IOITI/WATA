package picture

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
)

func drawn(t *testing.T, chart Chart) (at func(x, y int) color.RGBA, size int) {
	t.Helper()
	made, err := Draw(chart)
	if err != nil {
		t.Fatal(err)
	}
	found, err := png.Decode(bytes.NewReader(made))
	if err != nil {
		t.Fatal(err)
	}
	if got := found.Bounds().Size(); got.X != Width || got.Y != Height {
		t.Fatalf("%v", got)
	}
	return func(x, y int) color.RGBA { return color.RGBAModel.Convert(found.At(x, y)).(color.RGBA) }, len(made)
}

func candle(minute int, open, high, low, closed float64) bars.Candle {
	return bars.Candle{OpenTime: int64(minute) * 60_000, CloseTime: int64(minute+1) * 60_000,
		OHLC: bars.OHLC{Open: open, High: high, Low: low, Close: closed}}
}

// A bar going up and one going down, each in its half of the window.
func TestCandlesStandInTheirColumns(t *testing.T) {
	at, _ := drawn(t, Chart{
		Bars:  []bars.Candle{candle(0, 100, 111, 99, 110), candle(1, 110, 112, 100, 101)},
		Begin: 0, End: 120_000, Zone: time.UTC, Title: "x",
	})
	// Two columns of 591 pixels: the bodies are around x = 307 and x = 898, at mid height.
	for x, want := range map[int]color.RGBA{307: up, 898: down, 603: background} {
		found := false
		for y := 300; y < 400; y++ {
			if at(x, y) == want {
				found = true
			}
		}
		if !found {
			t.Errorf("x=%d: no %v", x, want)
		}
	}
}

func TestEveryMarkOfAWindow(t *testing.T) {
	var made []bars.Candle
	for i := range 30 {
		made = append(made, candle(i, 100+float64(i%3), 104, 96, 101))
	}
	values := func(from, by float64) []any {
		found := make([]any, len(made))
		for i := range found {
			if i != 7 && i != 9 {
				found[i] = from + by*float64(i%5)
			}
		}
		return found
	}
	moment := func(minute int) *float64 { at := float64(minute * 60_000); return &at }
	decimals := 2
	chart := Chart{
		Bars: made, Begin: 0, End: 30 * 60_000, Zone: time.UTC, Title: "all", Decimals: &decimals,
		Plots: []Plot{{"near", values(99, 1)}, {"far", values(-2, 1)}},
		Alerts: []Alert{{"Long", "long", 3 * 60_000}, {"Short", "short", 5 * 60_000}, {"Exit", "close-position", 9 * 60_000},
			{nil, "", 12 * 60_000}, {"outside", "long", 99 * 60_000}},
		Trades: []Trade{
			{ID: 1, Direction: "long", Result: 1.0, AssetIn: 100.0, AssetOut: 102.0, In: moment(2), Out: moment(20)},
			{ID: 2, Direction: "short", Result: -1.0, AssetIn: 101.0, AssetOut: nil, In: moment(22)},
			{ID: 3, AssetIn: nil, In: moment(4)},
		},
	}
	at, size := drawn(t, chart)
	seen := map[color.RGBA]int{}
	for y := 50; y < Height; y++ {
		for x := range Width {
			seen[at(x, y)]++
		}
	}
	for _, colour := range []color.RGBA{grid, axis, ink, up, down, neutral, won, lost, plotColours[0], plotColours[1]} {
		if seen[colour] == 0 {
			t.Errorf("nothing of %v", colour)
		}
	}
	if size > 60_000 {
		t.Errorf("%d bytes", size)
	}
}

func TestAWindowWithoutABarSaysSo(t *testing.T) {
	at, _ := drawn(t, Chart{Begin: 0, End: 60_000, Zone: time.UTC, Title: "none"})
	for y := 100; y < Height; y++ {
		if at(leftMargin, y) == axis {
			t.Fatal("a frame around nothing")
		}
	}
}

func TestSteps(t *testing.T) {
	for span, want := range map[float64]float64{0: 1, -1: 1, 7: 1, 8: 2, 30: 5, 60: 10, 0.3: 0.05} {
		if got := niceStep(span, 7); got != want {
			t.Errorf("niceStep(%v) = %v, not %v", span, got, want)
		}
	}
	decimals := 1
	for _, one := range []struct {
		value, step float64
		decimals    *int
		want        string
	}{{25000, 100, &decimals, "25,000"}, {1.25, 0.05, &decimals, "1.2"}, {1.25, 0.05, nil, "1.25"}} {
		if got := priceText(one.value, one.decimals, one.step); got != one.want {
			t.Errorf("%v: %q, not %q", one.value, got, one.want)
		}
	}
}
