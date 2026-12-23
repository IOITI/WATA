package modelled

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/turbo"
)

var compact = pyjson.Style{Compact: true}

// step is how many units a character of a walk went (conformance/reference/modelled.py), a capital as its small letter.
func step(character byte) int64 { return int64(character|0x20) - 'm' }

// walk is an index's closes, and pricedTurbo a turbo recorded beside it.
type walk struct {
	First int64  `json:"first"` // tenths
	Unit  int64  `json:"unit"`
	Steps string `json:"steps"`
}

type pricedTurbo struct {
	Direction turbo.Direction `json:"direction"`
	Level     int64           `json:"level"`
	Nothing   int64           `json:"nothing"`
	Euros     int64           `json:"euros"` // millionths, for a tenth of a point
	Digits    int             `json:"digits"`
	Issuer    *string         `json:"issuer"`
	First     int             `json:"first"`
	Bars      int             `json:"bars"`
	Bids      string          `json:"bids"`
	Asks      string          `json:"asks"`
}

// closes are those of the walk, from a moment on.
func (w walk) closes(start int64, side bars.Side) *recorded.Asset {
	var rows bars.Rows
	none, tenths := bars.Missing(), w.First
	for i := range len(w.Steps) {
		if w.Steps[i] == '.' {
			continue
		}
		tenths += w.Unit * step(w.Steps[i])
		bid, ask := bars.OHLC{Open: none, High: none, Low: none, Close: float64(tenths) / 10}, bars.OHLC{Open: none, High: none, Low: none, Close: none}
		if w.Steps[i] >= 'a' {
			ask.Close = float64(tenths+14) / 10
		}
		rows.Add(start+int64(i)*recorded.Step, bid, ask, 5)
	}
	return recorded.NewAsset(rows, side)
}

// series are the turbo's bars beside the walk.
func (p pricedTurbo) series(start int64, index walk) *recorded.Series {
	series := &recorded.Series{Turbo: recorded.Turbo{Issuer: p.Issuer, Level: float64(p.Level) / 10, Direction: p.Direction}}
	unit, tenths := int64(math.Pow10(p.Digits)), index.First
	if first := strings.IndexFunc(index.Steps, func(one rune) bool { return one != '.' }); first >= 0 {
		tenths += index.Unit * step(index.Steps[first]) // before its first close, that one
	}
	last := index.First
	for i := range len(index.Steps) {
		if index.Steps[i] != '.' {
			last += index.Unit * step(index.Steps[i])
			tenths = last
		}
		bar := i - p.First
		if bar < 0 || bar >= p.Bars || p.Bids[bar%len(p.Bids)] == '.' {
			continue
		}
		way := tenths - p.Nothing
		if p.Direction == turbo.Short {
			way = -way
		}
		bid := max(0, pynum.FloorDivInt(p.Euros*way*unit, 1_000_000)+step(p.Bids[bar%len(p.Bids)]))
		price, ask := float64(bid)/float64(unit), math.NaN()
		switch spread := p.Asks[bar%len(p.Asks)]; spread {
		case '-':
		case '<':
			ask = float64(bid-1) / float64(unit)
		default:
			ask = float64(bid+int64(spread-'0')) / float64(unit)
		}
		series.Bars = append(series.Bars, recorded.Bar{
			At: start + int64(i)*recorded.Step, Open: price, High: price, Low: price, Close: price, AskOpen: ask, AskClose: ask,
		})
	}
	return series
}

func TestTheRecordedTurbosAreMeasuredAsPythonDoes(t *testing.T) {
	type question struct {
		Zone string    `json:"zone"`
		Side bars.Side `json:"side"`
		Days []struct {
			Day    string        `json:"day"`
			Start  int64         `json:"start"`
			Index  walk          `json:"index"`
			Turbos []pricedTurbo `json:"turbos"`
		} `json:"days"`
		File  string `json:"file"`
		Said  string `json:"said"`
		Error string `json:"error"`
	}
	reference.Each(t, "measure", func(c question) error {
		measure := NewMeasure(pytime.MustZone(c.Zone))
		for _, day := range c.Days {
			date, err := pytime.ParseDate(day.Day)
			if err != nil {
				return err
			}
			var turbos []*recorded.Series
			for _, one := range day.Turbos {
				turbos = append(turbos, one.series(day.Start, day.Index))
			}
			start, end := recorded.Bounds(date, measure.zone)
			measure.Add(recorded.NewDay(date, start, end, "us100", turbos, nil), day.Index.closes(day.Start, c.Side))
		}
		found, err := measure.Calibration()
		if err != nil || c.Error != "" {
			if said := fmt.Sprintf("turbo model: %v\n", err); said != c.Error {
				return reference.Different("a measure", said, c.Error)
			}
			return nil
		}
		found.MadeAt, found.Indice, found.Underlying = "2026-10-20T01:00:00Z", "us100", Underlying{"dukascopy", "us100", c.Side}
		file := pyjson.MustMarshal(found.Object(), pyjson.Style{Indent: 2})
		if string(file) != c.File {
			return reference.Different("a measure", string(file), c.File)
		}
		if said := strings.Join(found.Lines(), "\n") + "\n"; said != c.Said {
			return reference.Different("what is said of a measure", said, c.Said)
		}
		return readAgain(file)
	})
}

// readAgain says how a measure's file differs from the same read and written once more.
func readAgain(file []byte) error {
	kept, err := pyjson.Unmarshal(file)
	if err != nil {
		return err
	}
	again, err := calibrationOf(kept)
	if err != nil {
		return err
	}
	if got, want := string(pyjson.MustMarshal(again.Object(), compact)), string(pyjson.MustMarshal(kept, compact)); got != want {
		return reference.Different("a file read again", got, want)
	}
	return nil
}

func TestTheLevelsOfADayArePythons(t *testing.T) {
	type question struct {
		Index     reference.Float `json:"index"`
		Direction turbo.Direction `json:"direction"`
		Spacing   reference.Float `json:"spacing"`
		Want      string          `json:"want"`
	}
	reference.Each(t, "ladder", func(c question) error {
		levels, asked := ladder(float64(c.Index), c.Direction, float64(c.Spacing)), strings.Count(c.Want, ",")+1
		if got := string(pyjson.MustMarshal(levels[:asked], compact)); got != c.Want {
			return reference.Different(fmt.Sprintf("the %s levels every %v from %v", c.Direction, float64(c.Spacing), float64(c.Index)), got, c.Want)
		}
		return nil
	})
}

// someBars are the index's bars of a day, five characters each.
type someBars struct {
	First int64  `json:"first"`
	Unit  int64  `json:"unit"`
	Bars  string `json:"bars"`
}

func (s *someBars) rows(start int64) bars.Rows {
	var rows bars.Rows
	if s == nil {
		return rows
	}
	closed, at := s.First, start
	for text := s.Bars; text != ""; at += recorded.Step {
		if text[0] == '.' {
			text = text[1:]
			continue
		}
		open := closed + s.Unit*step(text[0])
		closed = open + s.Unit*step(text[1])
		high, low := max(open, closed)+s.Unit*(int64(text[2])-'a'), min(open, closed)-s.Unit*(int64(text[3])-'a')
		missing := text[4]
		text = text[5:]
		price := func(tenths int64, name byte) float64 {
			if missing == name || missing == 'n' && name < 'a' {
				return bars.Missing()
			}
			return float64(tenths) / 10
		}
		rows.Add(
			at, bars.OHLC{Open: price(open, 'o'), High: price(high, 'h'), Low: price(low, 'l'), Close: price(closed, 'c')},
			bars.OHLC{Open: price(open+14, 'O'), High: price(high+14, 'H'), Low: price(low+14, 'L'), Close: price(closed+14, 'C')}, 5,
		)
	}
	return rows
}

func TestADayOfTurbosIsMadeUpAsPythonDoes(t *testing.T) {
	type question struct {
		Calibration string    `json:"calibration"`
		Zone        string    `json:"zone"`
		Day         string    `json:"day"`
		Start       int64     `json:"start"`
		End         int64     `json:"end"`
		First       int64     `json:"first"`
		Index       *someBars `json:"index"`
		Asked       string    `json:"asked"`
		Bars        string    `json:"bars"`
		Listened    string    `json:"listened"`
		Digest      string    `json:"digest"`
	}
	reference.Each(t, "day", func(c question) error {
		kept, err := pyjson.UnmarshalString(c.Calibration)
		if err != nil {
			return err
		}
		calibration, err := calibrationOf(kept)
		if err != nil {
			return err
		}
		date, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		said, asked := fmt.Sprintf("the turbos of %s from %+v by %s", c.Day, c.Index, c.Calibration), ""
		day, err := NewData(calibration, func(_ context.Context, provider, key string, start, end int64) (bars.Rows, error) {
			asked = string(pyjson.MustMarshal([]any{provider, key, start, end}, compact))
			return c.Index.rows(c.First), nil
		}, pytime.MustZone(c.Zone)).Day(t.Context(), "us100", date, c.Start, c.End)
		if err != nil {
			return err
		}
		if asked != c.Asked {
			return reference.Different(said+", what was asked of the index", asked, c.Asked)
		}
		counts, turbos := []string{}, []any{}
		for series := range day.Turbos {
			made := []any{}
			for i := range series.Bars {
				bar := &series.Bars[i]
				made = append(made, []any{bar.At, bar.Open, bar.High, bar.Low, bar.Close, ask(bar.AskOpen), ask(bar.AskClose), int64(bar.DelayMinutes)})
			}
			counts, turbos = append(counts, strconv.Itoa(len(made))), append(turbos, []any{series.Turbo.Object(), made})
		}
		if got := strings.Join(counts, " "); got != c.Bars {
			return reference.Different(said+", their bars", got, c.Bars)
		}
		listened, count := []any{}, 0
		for at := c.Start; at < c.End; at += recorded.Step {
			if !day.Listened(at) {
				continue
			}
			if count++; count == 1 {
				listened = append(listened, at, at)
			}
			listened[1] = at
		}
		if got := string(pyjson.MustMarshal(append(listened, count), compact)); got != c.Listened {
			return reference.Different(said+", when it was listened to", got, c.Listened)
		}
		digest := sha256.Sum256(pyjson.MustMarshal(turbos, compact))
		if got := hex.EncodeToString(digest[:]); got != c.Digest {
			return reference.Different(said, got, c.Digest)
		}
		return nil
	})
}

// ask is the price as a file has it, null for none.
func ask(price float64) any {
	if math.IsNaN(price) {
		return nil
	}
	return price
}

func TestAMeasureIsReadOrRefusedAsPythonDoes(t *testing.T) {
	type question struct {
		Text  *string `json:"text"` // nil for no file
		Error *string `json:"error"`
	}
	reference.Each(t, "file", func(c question) error {
		path := filepath.Join(t.TempDir(), "calibration.json")
		if c.Text != nil {
			if err := os.WriteFile(path, []byte(*c.Text), 0o600); err != nil {
				return err
			}
		}
		_, err := Read(path)
		if err != nil || c.Error != nil {
			want := "nothing"
			if c.Error != nil {
				want = strings.ReplaceAll(*c.Error, "PATH", path)
			}
			if err == nil || err.Error() != want {
				return reference.Different("a file", err, want)
			}
			return nil
		}
		if !strings.HasPrefix(*c.Text, `{"format":1,`) { // written otherwise: 1.0, or true
			return nil
		}
		return readAgain([]byte(*c.Text))
	})
}
