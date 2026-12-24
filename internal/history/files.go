// Package history reads back the ten-second bars WATA has recorded: those of its files, gzipped CSV in the columns of
// the price recorder's command (wataprices), which hold the days fetched from Dukascopy, the Capital.com feed's and what
// the recorder exports, and those of its database.
package history

import (
	"compress/gzip"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pytime"
)

// suffix ends the name of every file of bars.
const suffix = ".csv.gz"

// Index is an index's bars, in one file or in every file of a folder, where one named after a day holds that day of UTC
// alone. The turbos and the other indices the files hold are passed over.
type Index struct {
	Location string
	Name     string // us100
	// AssetType says which instrument is meant, where the files hold several for that index.
	AssetType string
}

// Bars are those that begin in [start, end), oldest first. One quoted at a single price has it for its ask too.
func (x Index) Bars(start, end int64) (bars.Rows, error) {
	paths, err := x.files(start, end)
	if err != nil {
		return bars.Rows{}, err
	}
	var found bars.Rows
	uic, assetType := "", ""
	for _, path := range paths {
		err := eachRow(path, append([]string{"role", "indice", "asset_type", "uic", "ts"}, figures...), func(row []string) error {
			if row[0] != "underlying" || row[1] != x.Name || x.AssetType != "" && row[2] != x.AssetType {
				return nil
			}
			at, err := moment(row[4])
			if err != nil || at < start || at >= end {
				return err
			}
			if found.Len() == 0 {
				uic, assetType = row[3], row[2]
			} else if row[3] != uic || row[2] != assetType {
				return fmt.Errorf("%s holds several instruments for %s (%s and %s): choose one with its asset type",
					x.Location, x.Name, assetType, row[2])
			}
			if n := found.Len(); n > 0 && at <= found.Start[n-1] {
				return fmt.Errorf("%s: bars are not in time order at %s", path, row[4])
			}
			prices := row[5:13]
			bid, err := ohlc(prices[:4])
			if err != nil {
				return err
			}
			for i := range 4 {
				if prices[4+i] == "" {
					prices[4+i] = prices[i]
				}
			}
			ask, err := ohlc(prices[4:])
			if err != nil {
				return err
			}
			var updates int64
			if row[13] != "" {
				updates, err = strconv.ParseInt(row[13], 10, 64)
			}
			found.Add(at, bid, ask, updates)
			return err
		})
		if err != nil {
			return bars.Rows{}, err
		}
	}
	return found, nil
}

// files are those to read for the bars that begin in [start, end).
func (x Index) files(start, end int64) ([]string, error) {
	if about, err := os.Stat(x.Location); err != nil || !about.IsDir() {
		return []string{x.Location}, nil //nolint:nilerr // a file, or what reading it will say is not there
	}
	return filesOf(x.Location, start, end)
}

// filesOf are the files of a folder that can hold a bar beginning in [start, end), in the order of their names. One named
// after a day holds that day alone, and the others need not be opened.
func filesOf(folder string, start, end int64) ([]string, error) {
	listed, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	first, last := dayOf(start), dayOf(end-1)
	var paths []string
	for _, one := range listed { // in the order of their names
		name, is := strings.CutSuffix(one.Name(), suffix)
		if !is {
			continue
		}
		if day, err := pytime.ParseDate(name); err == nil && (day.Before(first) || day.After(last)) {
			continue
		}
		paths = append(paths, filepath.Join(folder, one.Name()))
	}
	return paths, nil
}

func dayOf(moment int64) pytime.Date { return pytime.DateOf(time.Unix(moment, 0).UTC()) }

// figures are the columns of a bar's prices, and of the changes of its quote.
var figures = []string{
	"bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close", "updates",
}

// eachRow hands take the rows of a file one by one, each as the cells of the columns named: "" for a column the file does
// not have. The cells are take's until it returns.
func eachRow(path string, columns []string, take func(cells []string) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	content, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	rows := csv.NewReader(content)
	rows.ReuseRecord = true
	rows.FieldsPerRecord = -1
	header, err := rows.Read()
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	places := make([]int, len(columns))
	for i, name := range columns {
		places[i] = slices.Index(header, name)
	}
	cells := make([]string, len(columns))
	for {
		row, err := rows.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for i, place := range places {
			cells[i] = ""
			if place >= 0 && place < len(row) {
				cells[i] = row[place]
			}
		}
		if err := take(cells); err != nil {
			return err
		}
	}
}

// moment reads "2026-10-12T08:00:00Z", always UTC, by the places of its figures: much quicker than by a layout.
func moment(text string) (int64, error) {
	figure := func(from, to int) int {
		n := 0
		for _, c := range []byte(text[from:to]) {
			if c < '0' || c > '9' {
				return -1
			}
			n = 10*n + int(c-'0')
		}
		return n
	}
	if len(text) == len(pytime.Zulu) && text[4] == '-' && text[10] == 'T' && text[19] == 'Z' {
		year, month, day := figure(0, 4), figure(5, 7), figure(8, 10)
		hour, minute, second := figure(11, 13), figure(14, 16), figure(17, 19)
		if min(year, month, day, hour, minute, second) >= 0 && month >= 1 && month <= 12 {
			return time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC).Unix(), nil
		}
	}
	return 0, fmt.Errorf("%q is no moment of a file of bars", text)
}

// ohlc reads the four prices of a side.
func ohlc(cells []string) (bars.OHLC, error) {
	var prices [4]float64
	for i, cell := range cells {
		x, err := strconv.ParseFloat(cell, 64)
		if err != nil {
			return bars.OHLC{}, fmt.Errorf("%q is no price", cell)
		}
		prices[i] = x
	}
	return bars.OHLC{Open: prices[0], High: prices[1], Low: prices[2], Close: prices[3]}, nil
}
