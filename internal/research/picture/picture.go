// Package picture draws the day chart_view gives beside its table: the asset's candles over the window, the script's plots
// on them (or in a pane under them when their values are not prices), its alerts as marks, and a run's trades from their
// entry to their exit with their result; the times in the trading timezone, the prices on the right.
//
// The script's own drawings (labels, lines, boxes) are not in it: the runner gives the plots and the alerts alone. Nothing
// here reads an image: what is drawn comes from numbers.
package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/dayview"
)

// The size of the picture, and how many plots it draws at most.
const (
	Width, Height = 1280, 720
	MostPlots     = 4
)

const (
	// The plot area's margins: the title and legend above, the price axis on the right, the times below.
	leftMargin, rightMargin, topMargin, bottomMargin = 12, 86, 50, 30
	// A candle's column, in pixels at least: the window is gathered in as many columns as fit, a bar each when they are
	// fewer (a zoom), its candles then as wide as their room.
	columnPixels = 4
	// The share of the plot area the pane under the prices takes, when a plot is no price.
	paneShare = 0.27
	// How many alerts are named by their title; the rest are marks alone.
	namedAlerts = 12
)

func rgb(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

var (
	background = rgb(255, 255, 255)
	grid       = rgb(232, 234, 238)
	axis       = rgb(90, 96, 108)
	ink        = rgb(28, 32, 40)
	up         = rgb(22, 150, 136)
	down       = rgb(220, 68, 68)
	neutral    = rgb(120, 126, 138)
	won        = rgb(0, 128, 96)
	lost       = rgb(200, 50, 40)
	// Okabe and Ito's colours, which colour-blind readers tell apart: blue, orange, purple, green.
	plotColours = []color.RGBA{rgb(0, 114, 178), rgb(230, 159, 0), rgb(204, 121, 167), rgb(0, 158, 115)}
)

// Chart is what a picture is drawn of.
type Chart struct {
	Bars       []bars.Candle
	Plots      []Plot // MostPlots at most are drawn
	Begin, End int64  // the window, in milliseconds
	Zone       *time.Location
	Title      string
	Alerts     []Alert
	Trades     []Trade
	Decimals   *int // of the asset's prices, nil when nothing says
}

// Plot is a plot of the script, a value a bar.
type Plot struct {
	Name   string
	Values []any
}

// Alert is an alert, at the close of its bar in milliseconds.
type Alert struct {
	Title  any
	Action string
	At     int64
}

// Trade is a trade of a run: the asset's prices in and out, its result in percent, its moments in milliseconds.
type Trade struct {
	ID, Direction, Result, AssetIn, AssetOut any
	In, Out                                  *float64
}

type column struct {
	open, high, low, close float64
	plots                  map[string]float64
}

// columns are the bars of the window in so many columns of time, nil where a column holds none.
func columns(made []bars.Candle, plots []Plot, begin, end int64, count int) []*column {
	span := float64(max(1, end-begin))
	found := make([]*column, count)
	for index, bar := range made {
		if bar.OpenTime < begin || bar.OpenTime >= end {
			continue
		}
		place := min(count-1, int(float64((bar.OpenTime-begin)*int64(count))/span))
		at := found[place]
		if at == nil {
			at = &column{open: bar.Open, high: bar.High, low: bar.Low, plots: map[string]float64{}}
			found[place] = at
		}
		at.high, at.low, at.close = max(at.high, bar.High), min(at.low, bar.Low), bar.Close
		for _, plot := range plots {
			if index < len(plot.Values) {
				if value, is := dayview.Finite(plot.Values[index]); is {
					at.plots[plot.Name] = value
				}
			}
		}
	}
	return found
}

// niceStep is a round step (1, 2 or 5 times a power of ten) that cuts a span in about so many parts.
func niceStep(span float64, count int) float64 {
	if span <= 0 {
		return 1
	}
	raw := span / float64(max(1, count))
	power := pynum.Pow(10, math.Floor(pynum.Log10(raw)))
	for _, multiple := range []float64{1, 2, 5, 10} {
		if raw <= float64(multiple*power) {
			return multiple * power
		}
	}
	return 10 * power
}

// priceText is a price on the axis: as many decimals as the step between two needs, and no more than the asset's.
func priceText(value float64, decimals *int, step float64) string {
	most, needed := 6, 0
	if decimals != nil {
		most = *decimals
	}
	if step < 1 {
		needed = -int(math.Floor(pynum.Log10(step)))
	}
	return pynum.Grouped(value, max(0, min(most, needed)))
}

// layout is where things stand.
type layout struct {
	canvas
	begin, end                      int64
	left, right, top, bottom        float64
	priceBottom, paneTop, low, high float64
	width                           float64 // of a column
	count                           int
}

func (l *layout) x(moment float64) float64 {
	return l.left + float64((moment-float64(l.begin))/float64(max(1, l.end-l.begin))*(l.right-l.left))
}

func (l *layout) centre(place int) float64 { return l.left + float64((float64(place)+0.5)*l.width) }

func (l *layout) columnOf(moment int64) int {
	return min(l.count-1, max(0, int(float64((moment-l.begin)*int64(l.count))/float64(max(1, l.end-l.begin)))))
}

func (l *layout) y(value float64) float64 {
	return l.top + float64((l.high-value)/(l.high-l.low)*(l.priceBottom-l.top))
}

// Draw is the day as a PNG of Width × Height.
func Draw(chart Chart) ([]byte, error) {
	small, normal, large, err := faces()
	if err != nil {
		return nil, err
	}
	l := &layout{
		canvas: canvas{image.NewRGBA(image.Rect(0, 0, Width, Height))}, begin: chart.Begin, end: chart.End,
		left: leftMargin, right: Width - rightMargin, top: topMargin, bottom: Height - bottomMargin,
	}
	l.fill(0, 0, Width, Height, background)
	plots := chart.Plots[:min(len(chart.Plots), MostPlots)]
	shown := 0
	for _, bar := range chart.Bars {
		if chart.Begin <= bar.OpenTime && bar.OpenTime < chart.End {
			shown++
		}
	}
	l.count = max(1, min((Width-rightMargin-leftMargin)/columnPixels, shown))
	l.width = (l.right - l.left) / float64(l.count)
	gathered := columns(chart.Bars, plots, chart.Begin, chart.End, l.count)
	var present []*column
	for _, one := range gathered {
		if one != nil {
			present = append(present, one)
		}
	}
	l.text(point{leftMargin, 8}, chart.Title, ink, large)
	if len(present) == 0 {
		l.text(point{leftMargin, l.top + 20}, "No bar in this window", axis, normal)
		return encoded(l.RGBA)
	}

	low, high := present[0].low, present[0].high
	for _, one := range present[1:] {
		low, high = min(low, one.low), max(high, one.high)
	}
	all := &pyjson.Object{}
	for _, plot := range plots {
		all.Set(plot.Name, plot.Values)
	}
	over, under := dayview.Panes(all, low, high)
	values := func(names []string) []float64 {
		var found []float64
		for _, one := range present {
			for _, name := range names {
				if value, there := one.plots[name]; there {
					found = append(found, value)
				}
			}
		}
		return found
	}
	for _, value := range values(over) {
		low, high = min(low, value), max(high, value)
	}
	pad := float64((high - low) * 0.06)
	if pad == 0 {
		pad = max(math.Abs(high)*0.001, 1e-9)
	}
	l.low, l.high = low-pad, high+pad
	l.priceBottom = l.bottom
	if len(under) > 0 {
		l.priceBottom = math.Trunc(l.bottom - float64((l.bottom-l.top)*paneShare))
	}
	l.paneTop = l.priceBottom + 12

	// The grid and the price axis.
	step := niceStep(l.high-l.low, 7)
	for tick := float64(math.Ceil(l.low/step) * step); tick <= l.high; tick += step {
		y := l.y(tick)
		l.line(grid, 1, point{l.left, y}, point{l.right, y})
		l.text(point{l.right + 6, y - 7}, priceText(tick, chart.Decimals, step), axis, small)
		if tick+step == tick {
			break // a step the price is too large to feel
		}
	}
	l.timeAxis(chart.Zone, small)
	l.frame(l.left, l.top, l.right, l.priceBottom, axis)

	l.candles(gathered)

	colours := map[string]color.RGBA{}
	for i, plot := range plots {
		colours[plot.Name] = plotColours[i]
	}
	// The plots over the prices, then in their pane.
	for _, name := range over {
		l.plot(gathered, name, colours[name], l.y)
	}
	if len(under) > 0 {
		found := values(under)
		if len(found) > 0 {
			l.pane(gathered, under, colours, slices.Min(found), slices.Max(found), small)
		}
	}
	l.alerts(chart, small)
	l.trades(chart, small)
	l.legend(plots, colours, under, normal)
	return encoded(l.RGBA)
}

func (l *layout) candles(gathered []*column) {
	body := max(0.5, l.width*0.35)
	for place, one := range gathered {
		if one == nil {
			continue
		}
		centre, colour := l.centre(place), down
		if one.close >= one.open {
			colour = up
		}
		l.line(colour, 1, point{centre, l.y(one.high)}, point{centre, l.y(one.low)})
		top, bottom := l.y(one.open), l.y(one.close)
		if bottom < top {
			top, bottom = bottom, top
		}
		l.fill(centre-body, top, centre+body, max(bottom, top+1), colour)
	}
}

// plot is a plot through its columns, broken where it has no value: a column without a bar (a zoom's) breaks nothing.
func (l *layout) plot(gathered []*column, name string, colour color.RGBA, y func(float64) float64) {
	var points []point
	end := func() {
		if len(points) > 1 {
			l.line(colour, 2, points...)
		} else if len(points) == 1 {
			l.ellipse(points[0].x-2, points[0].y-2, points[0].x+2, points[0].y+2, colour, 0)
		}
		points = nil
	}
	for place, one := range gathered {
		if one == nil {
			continue
		}
		if value, there := one.plots[name]; there {
			points = append(points, point{l.centre(place), y(value)})
		} else {
			end()
		}
	}
	end()
}

func (l *layout) pane(gathered []*column, under []string, colours map[string]color.RGBA, low, high float64, small face) {
	if high == low {
		low, high = low-1, high+1
	}
	y := func(value float64) float64 {
		return l.paneTop + float64((high-value)/(high-low)*(l.bottom-l.paneTop))
	}
	l.frame(l.left, l.paneTop, l.right, l.bottom, axis)
	for _, value := range []float64{low, high} {
		l.text(point{l.right + 6, y(value) - 7}, pynum.General(value, 4), axis, small)
	}
	if low < 0 && 0 < high {
		l.line(grid, 1, point{l.left, y(0)}, point{l.right, y(0)})
	}
	for _, name := range under {
		l.plot(gathered, name, colours[name], y)
	}
}

// alerts marks them: an entry under or over its bar, a close at its price, anything else at the top.
func (l *layout) alerts(chart Chart, small face) {
	byClose := map[int64]bars.Candle{}
	for _, bar := range chart.Bars {
		byClose[bar.CloseTime] = bar
	}
	sorted := slices.Clone(chart.Alerts)
	slices.SortStableFunc(sorted, func(a, b Alert) int { return int(min(1, max(-1, a.At-b.At))) })
	for number, alert := range sorted {
		bar, there := byClose[alert.At]
		if !there || bar.OpenTime < l.begin || bar.OpenTime >= l.end {
			continue
		}
		x := l.centre(l.columnOf(bar.OpenTime))
		var labelY float64
		switch alert.Action {
		case "long":
			y := l.y(bar.Low) + 6
			l.polygon(up, point{x, y}, point{x - 5, y + 9}, point{x + 5, y + 9})
			labelY = y + 10
		case "short":
			y := l.y(bar.High) - 6
			l.polygon(down, point{x, y}, point{x - 5, y - 9}, point{x + 5, y - 9})
			labelY = y - 24
		case "close-position":
			y := l.y(bar.Close)
			l.line(ink, 2, point{x - 4, y - 4}, point{x + 4, y + 4})
			l.line(ink, 2, point{x - 4, y + 4}, point{x + 4, y - 4})
			labelY = y + 6
		default:
			y := l.top + 4
			l.ellipse(x-3, y, x+3, y+6, neutral, 0)
			labelY = y + 8
		}
		if number < namedAlerts && pyjson.Truthy(alert.Title) {
			l.label(point{x + 4, labelY}, pytext.Head(pytext.Str(alert.Title), 14), axis, small)
		}
	}
}

// trades are a run's: from the asset's price at entry to its price at exit, the result beside.
func (l *layout) trades(chart Chart, small face) {
	for _, trade := range chart.Trades {
		priceIn, known := dayview.Finite(trade.AssetIn)
		if trade.In == nil || !known {
			continue
		}
		result, has := dayview.Finite(trade.Result)
		colour := lost
		if result >= 0 {
			colour = won
		}
		x, y := l.x(*trade.In), l.y(priceIn)
		l.ellipse(x-4, y-4, x+4, y+4, colour, 2)
		above := y + 6
		if trade.Direction == "long" {
			above = y - 20
		}
		l.label(point{x - 8, above}, "#"+pytext.Str(trade.ID), colour, small)
		priceOut, known := dayview.Finite(trade.AssetOut)
		if trade.Out == nil || !known {
			continue
		}
		xOut, yOut := l.x(*trade.Out), l.y(priceOut)
		l.dashed(point{x, y}, point{xOut, yOut}, colour)
		l.fill(xOut-3, yOut-3, xOut+3, yOut+3, colour)
		if has {
			l.label(point{xOut + 5, yOut - 7}, pynum.Signed(result, 2)+"%", colour, small)
		}
	}
}

// timeAxis puts a tick every round stretch of time (an hour for a day, less for a zoom), written in the zone.
func (l *layout) timeAxis(zone *time.Location, small face) {
	minutes := float64(l.end-l.begin) / 60_000
	every := 240
	for _, stretch := range []int{5, 10, 15, 30, 60, 120, 180} {
		if minutes/float64(stretch) <= 14 {
			every = stretch
			break
		}
	}
	moment := time.UnixMilli(l.begin).In(zone).Truncate(time.Second)
	moment = moment.Add(-time.Duration(moment.Minute())*time.Minute - time.Duration(moment.Second())*time.Second)
	for ; moment.UnixMilli() < l.end; moment = moment.Add(5 * time.Minute) {
		at := moment.UnixMilli()
		if at < l.begin || (moment.Hour()*60+moment.Minute())%every != 0 {
			continue
		}
		x := l.x(float64(at))
		l.line(grid, 1, point{x, l.top}, point{x, l.bottom})
		l.text(point{x - 15, l.bottom + 6}, moment.Format("15:04"), axis, small)
	}
}

// legend says the plots' names in their colours, and how the marks read, under the title (drawn: no arrows in a font).
func (l *layout) legend(plots []Plot, colours map[string]color.RGBA, under []string, normal face) {
	x, y := float64(leftMargin), 30.0
	for _, plot := range plots {
		l.line(colours[plot.Name], 2, point{x, y + 8}, point{x + 16, y + 8})
		l.line(colours[plot.Name], 1, point{x, y + 9}, point{x + 16, y + 9})
		said := pytext.Head(plot.Name, 28)
		if slices.Contains(under, plot.Name) {
			said += " (pane)"
		}
		l.text(point{x + 20, y}, said, ink, normal)
		x += float64(28 + normal.length(said))
	}
	cross := func(left float64) {
		l.line(ink, 2, point{left, y + 3}, point{left + 8, y + 11})
		l.line(ink, 2, point{left, y + 11}, point{left + 8, y + 3})
	}
	marks := []struct {
		words string
		mark  func(left float64)
	}{
		{"long", func(left float64) {
			l.polygon(up, point{left + 5, y + 2}, point{left, y + 12}, point{left + 10, y + 12})
		}},
		{"short", func(left float64) {
			l.polygon(down, point{left + 5, y + 12}, point{left, y + 2}, point{left + 10, y + 2})
		}},
		{"close", cross},
		{"a trade, in to out", func(left float64) {
			l.ellipse(left, y+3, left+8, y+11, won, 2)
			l.fill(left+14, y+4, left+20, y+10, won)
		}},
	}
	shift := func(words string) int {
		if strings.HasPrefix(words, "a trade") {
			return 24
		}
		return 14
	}
	total := 0
	for _, one := range marks {
		total += shift(one.words) + normal.length(one.words) + 14
	}
	left := max(x+12, float64(Width-rightMargin-total))
	for _, one := range marks {
		one.mark(left)
		l.text(point{left + float64(shift(one.words)), y}, one.words, axis, normal)
		left += float64(shift(one.words) + normal.length(one.words) + 14)
	}
}

// most is how many colours the PNG holds: the drawing's own, then those its texts are smoothed with, the commonest first.
const most = 64

// encoded is the picture as a small PNG, of a palette.
func encoded(drawn *image.RGBA) ([]byte, error) {
	counts := map[color.RGBA]int{}
	for i := 0; i < len(drawn.Pix); i += 4 {
		counts[color.RGBA{drawn.Pix[i], drawn.Pix[i+1], drawn.Pix[i+2], 255}]++
	}
	own := append([]color.RGBA{background, grid, axis, ink, up, down, neutral, won, lost}, plotColours...)
	var others []color.RGBA
	for colour := range counts {
		if !slices.Contains(own, colour) {
			others = append(others, colour)
		}
	}
	key := func(c color.RGBA) int { return int(c.R)<<16 | int(c.G)<<8 | int(c.B) }
	slices.SortFunc(others, func(a, b color.RGBA) int {
		if counts[a] != counts[b] {
			return counts[b] - counts[a]
		}
		return key(a) - key(b)
	})
	var palette color.Palette
	for _, colour := range append(own, others...) {
		if counts[colour] > 0 && len(palette) < most {
			palette = append(palette, colour)
		}
	}
	made := image.NewPaletted(drawn.Rect, palette)
	nearest := map[color.RGBA]uint8{}
	for i := range made.Pix {
		colour := color.RGBA{drawn.Pix[4*i], drawn.Pix[4*i+1], drawn.Pix[4*i+2], 255}
		index, known := nearest[colour]
		if !known {
			index = uint8(palette.Index(colour))
			nearest[colour] = index
		}
		made.Pix[i] = index
	}
	var out bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, made)
	return out.Bytes(), err
}
