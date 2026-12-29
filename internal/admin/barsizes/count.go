// Package barsizes compares one strategy on bars of several sizes: what each size would cost before it is run, and what
// each made of the same days once they were.
package barsizes

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	countedDays = 10 // the last sessions of a run that the bars of a size are counted on
	quotedDays  = 3  // those whose quotes, some hundreds of thousands a day, are read for how long a bar's end waits
	// resolved is the share (%) of bars that share their ten seconds with another past which a size is under the data's
	// resolution.
	resolved   = 50
	rowMillis  = bars.Seconds * 1000
	daySeconds = 86_400
)

// multiples are the sizes offered beside a run's own.
var multiples = []float64{0.5, 0.75, 1.5, 2}

// Offered are the sizes to try beside one: half, three quarters, once and a half and twice, in whole ticks for a range, in
// steps of ten seconds for bars of time.
func Offered(own pine.Bars) []pine.Bars {
	found := []pine.Bars{}
	for _, by := range multiples {
		size := own
		if own.Kind == pine.RangeBars {
			size.Ticks = max(1, int(math.Round(float64(own.Ticks)*by)))
		} else {
			seconds, _ := pine.TimeframeSeconds(own.Timeframe)
			steps := max(1, int64(math.Round(float64(seconds)*by/bars.Seconds)))
			size.Timeframe = pine.TimeframeName(min(steps*bars.Seconds, daySeconds))
		}
		if size != own && !slices.Contains(found, size) {
			found = append(found, size)
		}
	}
	return found
}

// asked is what the bars of a run are made from: its asset, its side, and the days of the engine they are counted on, each
// with what its script is loaded with before it.
type asked struct {
	asset   pine.Asset
	side    bars.Side
	days    []replay.Span
	history int64 // seconds
}

// Count is what a size makes of the last sessions of a run.
type Count struct {
	Sessions int
	ADay     float64 // the bars of one of them
	// Loaded are the most bars that one was run with, its history before it.
	Loaded int
	// Shared is the share (%) of its bars that end in the same ten seconds as another, nil without a bar.
	Shared *float64
	// Wait is how long, in seconds, a range bar waited for the end of its ten seconds once its price was reached: half of
	// them less. Nil for bars of time, and where no quote was kept.
	Wait *float64
	// Refused says why no run can be made on it, "" when one can.
	Refused string
}

// Object is the count as a page has it.
func (c *Count) Object() *pyjson.Object {
	var refused any
	if c.Refused != "" {
		refused = c.Refused
	}
	return pyjson.Obj("sessions", c.Sessions, "bars_a_day", c.ADay, "loaded", c.Loaded, "shared_rows_percent", pyjson.OrNull(c.Shared),
		"under_data", c.Shared != nil && *c.Shared > resolved, "wait_seconds", pyjson.OrNull(c.Wait), "refused", refused)
}

// sessions reads the last sessions of a run that something was recorded on, the oldest first, with the history before them.
func (a asked) sessions(ctx context.Context, prices replay.Prices) (recorded history.Recording, days []replay.Span, err error) {
	var read []history.Recording // the newest first
	from := int64(0)
	for _, day := range slices.Backward(a.days) {
		if len(days) == countedDays {
			break
		}
		found, err := prices.Bars(ctx, a.asset.Provider, a.asset.Key, day.Start, day.End)
		if err != nil {
			return recorded, nil, err
		}
		if read, from = append(read, found), day.Start; found.Len() > 0 {
			days = append(days, day)
		}
	}
	if len(days) == 0 {
		return recorded, nil, nil
	}
	before, err := prices.Bars(ctx, a.asset.Provider, a.asset.Key, from-a.history, from)
	if err != nil {
		return recorded, nil, err
	}
	// Into rows of its own: those read may be read by others.
	recorded.Said = read[0].Said
	for _, one := range slices.Backward(append(read, before)) {
		recorded.Append(one.Rows)
	}
	slices.Reverse(days)
	return recorded, days, nil
}

// counts counts each size on the last sessions of a run. quotes is the folder of the asset's quotes, "" for none.
func (a asked) counts(ctx context.Context, prices replay.Prices, quotes string, sizes []pine.Bars) ([]Count, error) {
	recorded, days, err := a.sessions(ctx, prices)
	if err != nil {
		return nil, err
	}
	kept, err := keptQuotes(quotes, days)
	if err != nil {
		return nil, err
	}
	found := make([]Count, len(sizes))
	for i, size := range sizes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if found[i], err = a.count(recorded, days, kept, size); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (a asked) count(recorded history.Recording, days []replay.Span, kept map[int64][]quote, size pine.Bars) (Count, error) {
	count := Count{Sessions: len(days)}
	made, shared := 0, 0
	var waits []float64
	for _, day := range days {
		of := recorded
		of.Rows = recorded.Slice(recorded.From(day.Start-a.history), recorded.From(day.End))
		// The same decimals for each, whatever the first prices of a day carry.
		of.Said = new(recorded.Decimals())
		built, err := replay.Build(a.asset, a.side, size, of, day.End)
		if large, is := errors.AsType[*replay.TooLarge](err); is {
			count.Refused = large.Why
			return count, nil
		}
		if err != nil {
			return count, err
		}
		count.Loaded = max(count.Loaded, len(built))
		from := slices.IndexFunc(built, func(bar bars.Candle) bool { return bar.CloseTime > day.Start*1000 })
		if from < 0 {
			continue
		}
		closed := built[from:]
		made += len(closed)
		for i, bar := range closed {
			if i > 0 && closed[i-1].CloseTime == bar.CloseTime || i+1 < len(closed) && closed[i+1].CloseTime == bar.CloseTime {
				shared++
			}
		}
		if size.Kind == pine.RangeBars {
			reach := bars.Points(int64(size.Ticks), recorded.Decimals())
			waits = append(waits, waited(closed, kept[day.Start], a.side, reach)...)
		}
	}
	if made > 0 {
		count.ADay = pynum.Round(float64(made)/float64(len(days)), 1)
		count.Shared = new(pynum.Round(float64(shared)*100/float64(made), 1))
	}
	if len(waits) > 0 {
		count.Wait = new(pynum.Round(pynum.Median(waits), 1))
	}
	return count, nil
}

// quote is a price received of the asset, at a moment in milliseconds.
type quote struct {
	at       int64
	bid, ask float64
}

// keptQuotes are the quotes of the last sessions that some were kept of, by the start of each.
func keptQuotes(folder string, days []replay.Span) (map[int64][]quote, error) {
	found := map[int64][]quote{}
	if folder == "" {
		return found, nil
	}
	for _, day := range slices.Backward(days) {
		var quotes []quote
		// A day of the engine runs over two of UTC, which the files are of.
		whole := true
		for _, at := range []int64{day.Start, day.End - 1} {
			read, err := quotesOf(filepath.Join(folder, capital.DayFile(pytime.DateOf(time.Unix(at, 0).UTC()))))
			if errors.Is(err, fs.ErrNotExist) {
				whole = false
				break
			}
			if err != nil {
				return nil, err
			}
			quotes = append(quotes, read...)
		}
		if whole && len(quotes) > 0 {
			if found[day.Start] = quotes; len(found) == quotedDays {
				break
			}
		}
	}
	return found, nil
}

// quotesOf reads a day's file: when each came in milliseconds, its own moment, the bid and the ask. One without a price, which
// says that the market closed, is left out.
func quotesOf(path string) ([]quote, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // only read
	text, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	var found []quote
	lines := bufio.NewScanner(text)
	for lines.Scan() {
		cells := strings.Split(lines.Text(), ",")
		if len(cells) < 4 {
			continue
		}
		at, wrong := strconv.ParseInt(cells[0], 10, 64)
		bid, noBid := strconv.ParseFloat(cells[2], 64)
		ask, noAsk := strconv.ParseFloat(cells[3], 64)
		if wrong == nil && noBid == nil && noAsk == nil {
			found = append(found, quote{at, bid, ask})
		}
	}
	return found, lines.Err()
}

// waited are the seconds that each range bar waited for the end of the ten seconds it ended in, once a quote had gone past
// its range. A bar whose price is not seen among them is left out.
func waited(made []bars.Candle, quotes []quote, side bars.Side, reach float64) (waits []float64) {
	from := 0
	for _, bar := range made {
		begins := bar.CloseTime - rowMillis
		for from < len(quotes) && quotes[from].at < begins {
			from++
		}
		up, down := bar.Close == bar.High, bar.Close == bar.Low
		if len(quotes) == 0 || up == down || pynum.Round(bar.High-bar.Low-reach, 6) != 0 {
			continue // it was cut by a pause, or never reached its range
		}
		for i := from; i < len(quotes) && quotes[i].at < bar.CloseTime; i++ {
			price := quotes[i].bid
			if side == bars.AskSide {
				price = quotes[i].ask
			}
			if up && price > bar.High || down && price < bar.Low {
				waits = append(waits, float64(bar.CloseTime-quotes[i].at)/1000)
				from = i // the next bar begins there
				break
			}
		}
	}
	return waits
}
