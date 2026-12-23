package history

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/bars"
)

// Files are recorded days kept in files, a few of them or a test's, where there is no database: the Capital.com feed's
// day files under capital/bars/<label>/, and the price recorder's bars under saxo/, with an instrument_id beside the
// columns of wataprices. Those of an instrument are read once. Several goroutines may ask.
type Files struct {
	folder string

	mu   sync.Mutex
	read map[string]bars.Rows
}

// NewFiles are the recorded days kept under a folder.
func NewFiles(folder string) *Files { return &Files{folder: folder, read: map[string]bars.Rows{}} }

// Capital is what was recorded of an instrument of Capital.com, named by its epic, from start to end.
//
// These files name no decimals: those its prices carry are its own (US100's one), as the feed's table says them. Saxo's
// two at least would make R60 0.6 points of US100 instead of the 6 the TA engine counts.
func (f *Files) Capital(epic string, start, end int64) (Recording, error) {
	all, err := f.of("capital:"+epic, visible(filepath.Join(f.folder, "capital", "bars")), "symbol",
		func(symbol string) (bool, error) { return symbol == epic, nil })
	if err != nil || all.Len() == 0 {
		return Recording{}, err
	}
	decimals := bars.Decimals(0, all.Bid.Close[:min(all.Len(), pricesRead)])
	return Recording{Rows: all.Between(start, end), Said: &decimals}, nil
}

// Saxo is what was recorded of an instrument of the price recorder, by its number, from start to end.
func (f *Files) Saxo(instrument, start, end int64) (Recording, error) {
	all, err := f.of("saxo:"+strconv.FormatInt(instrument, 10), []string{filepath.Join(f.folder, "saxo")}, "instrument_id",
		func(id string) (bool, error) {
			if id == "" {
				return false, nil
			}
			n, err := strconv.ParseInt(id, 10, 64)
			return n == instrument, err
		})
	return Recording{Rows: all.Between(start, end)}, err
}

// of reads the rows of the files of some folders whose cell in a column is an instrument's, oldest first.
func (f *Files) of(name string, folders []string, column string, is func(cell string) (bool, error)) (bars.Rows, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if known, read := f.read[name]; read {
		return known, nil
	}
	var paths []string
	for _, folder := range folders {
		for _, path := range visible(folder) {
			if strings.HasSuffix(path, suffix) {
				paths = append(paths, path)
			}
		}
	}
	slices.Sort(paths)
	var found bars.Rows
	for _, path := range paths {
		err := eachRow(path, append([]string{column, "ts"}, figures...), func(row []string) error {
			if its, err := is(row[0]); err != nil || !its {
				return err
			}
			at, err := moment(row[1])
			if err != nil {
				return err
			}
			bid, err := partial(row[2:6])
			if err != nil {
				return err
			}
			ask, err := partial(row[6:10])
			if err != nil {
				return err
			}
			updates := 0.0
			if row[10] != "" {
				updates, err = strconv.ParseFloat(row[10], 64)
			}
			found.Add(at, bid, ask, int64(updates))
			return err
		})
		if err != nil {
			return bars.Rows{}, err
		}
	}
	found = inOrder(found)
	f.read[name] = found
	return found, nil
}

// visible are the paths of what a folder holds, the hidden files left out; none of one that cannot be listed.
func visible(folder string) []string {
	listed, _ := os.ReadDir(folder)
	var paths []string
	for _, one := range listed {
		if !strings.HasPrefix(one.Name(), ".") {
			paths = append(paths, filepath.Join(folder, one.Name()))
		}
	}
	return paths
}

// partial reads the four prices of a side, any of which may not have been recorded.
func partial(cells []string) (bars.OHLC, error) {
	missing := bars.Missing()
	prices := bars.OHLC{Open: missing, High: missing, Low: missing, Close: missing}
	for i, price := range []*float64{&prices.Open, &prices.High, &prices.Low, &prices.Close} {
		if cells[i] == "" {
			continue
		}
		x, err := strconv.ParseFloat(cells[i], 64)
		if err != nil {
			return bars.OHLC{}, err
		}
		*price = x
	}
	return prices, nil
}

// inOrder are rows by their time, those of one time as they came.
func inOrder(rows bars.Rows) bars.Rows {
	if slices.IsSorted(rows.Start) {
		return rows
	}
	places := make([]int, rows.Len())
	for i := range places {
		places[i] = i
	}
	slices.SortStableFunc(places, func(a, b int) int { return cmp.Compare(rows.Start[a], rows.Start[b]) })
	var sorted bars.Rows
	sorted.Grow(rows.Len())
	for _, i := range places {
		sorted.Add(rows.Start[i], rows.Bid.At(i), rows.Ask.At(i), rows.Updates[i])
	}
	return sorted
}
