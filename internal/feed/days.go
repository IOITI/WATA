package feed

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Each finished day of an instrument is a file of its ten-second bars, which a backtest that runs on files reads. Days are
// those of UTC, and the columns those of the prices recorded from Saxo and fetched from Dukascopy, which one piece of code
// reads. Neither a time nor a name is in the header: the same bars give the same bytes.
//
// A day the feed was away for a part of is written all the same, with its holes: a backtest says what it lacks.
const barColumns = "ts,uic,asset_type,symbol,description,role,indice,direction,barrier,issuer," +
	"bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,updates,delayed_minutes\r\n"

// recorded is an instrument whose bars are in the database.
type recorded struct {
	capital.Instrument
	id   int64
	name *string // Capital.com's
}

// dayFiles writes them from the bars in the database.
type dayFiles struct {
	prices string // the folder of the history of prices
	store  store
	log    *slog.Logger
	// The days found without a bar, a weekend's: not looked for again while the feed runs.
	empty map[string]bool

	mu      sync.Mutex
	written int
	last    pytime.Date // the last one written, once one was
}

func newDayFiles(prices string, from store, log *slog.Logger) *dayFiles {
	return &dayFiles{prices: prices, store: from, log: logging.Named(log, "src.capital_feed.day_files"), empty: map[string]bool{}}
}

// figures are how many were written, and the last one, "" before the first.
func (d *dayFiles) figures() (written int, last string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.written > 0 {
		last = d.last.String()
	}
	return d.written, last
}

// write writes the days that are over and have no file yet. Every bar before until is in the database, and no day before
// oldest is wanted: its file was removed.
func (d *dayFiles) write(ctx context.Context, instruments []recorded, until time.Time, oldest pytime.Date) error {
	for _, one := range instruments {
		first, any, err := d.store.FirstCapitalBar(ctx, one.id)
		if err != nil {
			return err
		}
		if !any {
			continue
		}
		folder := capital.BarsFolder(d.prices, one.Label)
		there := capital.DaysIn(folder)
		day := pytime.DateOf(first.UTC())
		if day.Before(oldest) {
			day = oldest
		}
		for ; ; day = day.Add(1) {
			begins, ends := day.At(0, 0, 0, time.UTC), day.Add(1).At(0, 0, 0, time.UTC)
			if ends.After(until) {
				break
			}
			file := filepath.Join(folder, capital.DayFile(day))
			if _, is := slices.BinarySearchFunc(there, day, pytime.Date.Compare); is || d.empty[file] {
				continue
			}
			rows, err := d.store.CapitalBars(ctx, one.id, begins, ends)
			if err != nil {
				return err
			}
			if rows.Len() == 0 {
				d.empty[file] = true
				continue
			}
			if err := writeDay(file, one, rows); err != nil {
				return err
			}
			d.log.Info(fmt.Sprintf("Day file written: %s (%d bars).", file, rows.Len()))
			d.mu.Lock()
			d.written++
			d.last = day
			d.mu.Unlock()
		}
	}
	return nil
}

// writeDay writes a day's bars in one move: whoever reads the folder never finds half a file.
func writeDay(path string, of recorded, rows bars.Rows) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // read by the services beside
		return err
	}
	file, err := os.Create(path + capital.Unfinished)
	if err != nil {
		return err
	}
	defer func() {
		if err = errors.Join(err, file.Close()); err == nil {
			err = os.Rename(file.Name(), path)
		}
	}()
	content, err := gzip.NewWriterLevel(file, gzip.BestCompression)
	if err != nil {
		return err
	}
	name := of.Label
	if of.name != nil && *of.name != "" {
		name = *of.name
	}
	described := ",,Capital.com," + cell(of.Epic) + "," + cell(name+" (Capital.com)") + ",underlying," + cell(of.Label) + ",,,"
	if _, err := content.Write([]byte(barColumns)); err != nil {
		return err
	}
	line := make([]byte, 0, 256)
	for i, start := range rows.Start {
		line = time.Unix(start, 0).UTC().AppendFormat(line[:0], pytime.Zulu)
		line = append(line, described...)
		for _, side := range []bars.OHLC{rows.Bid.At(i), rows.Ask.At(i)} {
			for _, price := range []float64{side.Open, side.High, side.Low, side.Close} {
				if line = append(line, ','); !bars.IsMissing(price) {
					line = pynum.AppendRepr(line, price)
				}
			}
		}
		line = strconv.AppendInt(append(line, ','), rows.Updates[i], 10)
		if _, err := content.Write(append(line, ",0\r\n"...)); err != nil {
			return err
		}
	}
	return content.Close()
}

// cell is a text as Python's csv writes it: between quotes when it would be read otherwise without them.
func cell(text string) string {
	if !strings.ContainsAny(text, ",\"\r\n") {
		return text
	}
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
}

// removeDays removes the files of bars of every instrument before a day.
func removeDays(prices string, oldest pytime.Date) (removed int, err error) {
	labels, err := os.ReadDir(capital.BarsFolder(prices, ""))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	for _, label := range labels {
		folder := capital.BarsFolder(prices, label.Name())
		for _, day := range capital.DaysIn(folder) {
			if !day.Before(oldest) {
				break
			}
			switch err := os.Remove(filepath.Join(folder, capital.DayFile(day))); {
			case err == nil:
				removed++
			case !errors.Is(err, fs.ErrNotExist):
				return removed, err
			}
		}
	}
	return removed, nil
}
