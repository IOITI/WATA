package picture

import (
	"image"
	"image/color"
	"math"
	"slices"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// canvas draws with hard edges, as the drawing of the console's picture has always been: a line is pixels of one colour,
// a place is a whole pixel (the fraction dropped), a rectangle holds both its corners.
type canvas struct{ *image.RGBA }

type point struct{ x, y float64 }

func (c canvas) set(x, y int, colour color.RGBA) {
	if image.Pt(x, y).In(c.Rect) {
		c.SetRGBA(x, y, colour)
	}
}

// span is the pixels of a row from one to another, both held.
func (c canvas) span(from, to, y int, colour color.RGBA) {
	for x := max(from, c.Rect.Min.X); x <= min(to, c.Rect.Max.X-1); x++ {
		c.set(x, y, colour)
	}
}

func (c canvas) thin(x0, y0, x1, y1 int, colour color.RGBA) {
	dx, dy := abs(x1-x0), abs(y1-y0)
	sx, sy := 1, 1
	if x1 < x0 {
		sx = -1
	}
	if y1 < y0 {
		sy = -1
	}
	err := dx - dy
	for {
		c.set(x0, y0, colour)
		if x0 == x1 && y0 == y1 {
			return
		}
		twice := 2 * err
		if twice > -dy {
			err, x0 = err-dy, x0+sx
		}
		if twice < dx {
			err, y0 = err+dx, y0+sy
		}
	}
}

func abs(x int) int { return max(x, -x) }

// line joins points, one or two pixels wide.
func (c canvas) line(colour color.RGBA, width int, points ...point) {
	for i := 1; i < len(points); i++ {
		x0, y0 := int(points[i-1].x), int(points[i-1].y)
		x1, y1 := int(points[i].x), int(points[i].y)
		c.thin(x0, y0, x1, y1, colour)
		if width < 2 {
			continue
		}
		// The second pixel stands to one side, across the line's longer way.
		if abs(x1-x0) >= abs(y1-y0) {
			side := 1
			if x1 > x0 {
				side = -1
			}
			c.thin(x0, y0+side, x1, y1+side, colour)
		} else {
			side := 1
			if y1 < y0 {
				side = -1
			}
			c.thin(x0+side, y0, x1+side, y1, colour)
		}
	}
}

func (c canvas) fill(x0, y0, x1, y1 float64, colour color.RGBA) {
	for y := max(int(y0), c.Rect.Min.Y); y <= min(int(y1), c.Rect.Max.Y-1); y++ {
		c.span(int(x0), int(x1), y, colour)
	}
}

func (c canvas) frame(x0, y0, x1, y1 float64, colour color.RGBA) {
	left, top, right, bottom := int(x0), int(y0), int(x1), int(y1)
	c.span(left, right, top, colour)
	c.span(left, right, bottom, colour)
	for y := top; y <= bottom; y++ {
		c.set(left, y, colour)
		c.set(right, y, colour)
	}
}

// polygon fills the inside of its corners, and its edges.
func (c canvas) polygon(colour color.RGBA, corners ...point) {
	whole := make([]image.Point, len(corners))
	low, high := math.MaxInt, math.MinInt
	for i, corner := range corners {
		whole[i] = image.Pt(int(corner.x), int(corner.y))
		low, high = min(low, whole[i].Y), max(high, whole[i].Y)
	}
	for y := low; y <= high; y++ {
		var crossings []float64
		for i, from := range whole {
			to := whole[(i+1)%len(whole)]
			if from.Y > to.Y {
				from, to = to, from
			}
			if from.Y <= y && y < to.Y {
				crossings = append(crossings, float64(from.X)+float64(y-from.Y)*float64(to.X-from.X)/float64(to.Y-from.Y))
			}
		}
		slices.Sort(crossings)
		for i := 0; i+1 < len(crossings); i += 2 {
			c.span(int(math.Round(crossings[i])), int(math.Round(crossings[i+1])), y, colour)
		}
	}
	for i, from := range whole {
		to := whole[(i+1)%len(whole)]
		c.thin(from.X, from.Y, to.X, to.Y, colour)
	}
}

// ellipse is the one inside a box: filled when its width is 0, its edge so many pixels wide otherwise.
func (c canvas) ellipse(x0, y0, x1, y1 float64, colour color.RGBA, width int) {
	left, top, right, bottom := int(x0), int(y0), int(x1), int(y1)
	across, down := float64(right-left)/2, float64(bottom-top)/2
	if across <= 0 || down <= 0 {
		c.fill(float64(left), float64(top), float64(right), float64(bottom), colour)
		return
	}
	centre := point{float64(left) + across, float64(top) + down}
	inside := func(x, y int, by float64) bool {
		if across-by <= 0 || down-by <= 0 {
			return false
		}
		u, v := (float64(x)-centre.x)/(across-by+0.4), (float64(y)-centre.y)/(down-by+0.4)
		return float64(u*u)+float64(v*v) <= 1
	}
	for y := top; y <= bottom; y++ {
		for x := left; x <= right; x++ {
			if inside(x, y, 0) && (width == 0 || !inside(x, y, float64(width))) {
				c.set(x, y, colour)
			}
		}
	}
}

// face is a size of the one font, and how far under the top of a line of text its baseline is.
type face struct {
	font.Face
	ascent int
}

// faces are the three sizes the picture writes in, about as large as those it was first written with.
func faces() (small, normal, large face, err error) {
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return small, normal, large, err
	}
	sized := func(size float64, ascent int) face {
		made, failed := opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if failed != nil {
			err = failed
		}
		return face{made, ascent}
	}
	small, normal, large = sized(12, 12), sized(13, 13), sized(14.5, 15)
	return small, normal, large, err
}

// text writes words whose line begins at a place.
func (c canvas) text(at point, words string, colour color.RGBA, f face) {
	drawer := font.Drawer{
		Dst: c.RGBA, Src: image.NewUniform(colour), Face: f.Face,
		Dot: fixed.P(int(at.x), int(at.y)+f.ascent),
	}
	drawer.DrawString(words)
}

// length is how far words go.
func (f face) length(words string) int { return font.MeasureString(f.Face, words).Floor() }

// label writes a few words over the chart, on a white ground so that the candles under them do not hide them.
func (c canvas) label(at point, words string, colour color.RGBA, f face) {
	bounds, _ := font.BoundString(f.Face, words)
	left, base := float64(int(at.x)), float64(int(at.y)+f.ascent)
	c.fill(left+float64(bounds.Min.X.Floor())-2, base+float64(bounds.Min.Y.Floor())-1,
		left+float64(bounds.Max.X.Ceil())+2, base+float64(bounds.Max.Y.Ceil())+1, background)
	c.text(at, words, colour, f)
}

// dashed is a line in stretches of so many pixels, each other one left out.
func (c canvas) dashed(start, end point, colour color.RGBA) {
	const dash = 6
	length := math.Hypot(end.x-start.x, end.y-start.y)
	if length < 1 {
		return
	}
	steps := int(length / dash)
	at := func(share float64) point {
		return point{start.x + float64((end.x-start.x)*share), start.y + float64((end.y-start.y)*share)}
	}
	for step := 0; step < steps; step += 2 {
		c.line(colour, 1, at(float64(step)/float64(steps)), at(min(1, float64(step+1)/float64(steps))))
	}
}
