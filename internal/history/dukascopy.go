package history

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pytime"
)

// Folder is where WATA's prices are kept unless its configuration says another place.
const Folder = "/app/var/lib/price_history"

// daysRemembered is how many days are kept once read: the days a chart, a backtest or a rule's history goes over come
// back again and again, and one takes under a megabyte.
const daysRemembered = 31

// Dukascopy are the days fetched from Dukascopy, a file for each day of UTC and each label (us100), under the folder of
// WATA's prices. Several goroutines may read them.
type Dukascopy struct {
	prices string

	mu   sync.Mutex
	days []day // those read last, the most recent at the end
}

type day struct {
	path          string
	size, written int64 // one fetched again is another file
	bars          bars.Rows
}

// NewDukascopy are the days kept under the folder of WATA's prices.
func NewDukascopy(prices string) *Dukascopy { return &Dukascopy{prices: prices} }

// Bars are those of a label that begin in [start, end), oldest first; none of one that was never fetched. They are not to
// be changed: others read them too.
func (d *Dukascopy) Bars(label string, start, end int64) (bars.Rows, error) {
	// Without a folder, nothing was fetched.
	paths, _ := filesOf(filepath.Join(d.prices, "dukascopy", "bars", label), start, end)
	var found bars.Rows
	for _, path := range paths {
		whole, err := d.day(label, path)
		if err != nil {
			return bars.Rows{}, err
		}
		if of := whole.Between(start, end); found.Len() == 0 {
			found = of
		} else {
			found.Append(of)
		}
	}
	return found, nil
}

// Days are those of UTC that were fetched of a label, the oldest first; none of one that was never fetched.
func (d *Dukascopy) Days(label string) []pytime.Date {
	var days []pytime.Date
	listed, _ := os.ReadDir(filepath.Join(d.prices, "dukascopy", "bars", label)) // without a folder, nothing was fetched
	for _, one := range listed {
		name, is := strings.CutSuffix(one.Name(), suffix)
		if !is {
			continue
		}
		if day, err := pytime.ParseDate(name); err == nil {
			days = append(days, day)
		}
	}
	slices.SortFunc(days, pytime.Date.Compare)
	return days
}

// day reads a file, or finds it among the last ones read.
func (d *Dukascopy) day(label, path string) (bars.Rows, error) {
	named, err := pytime.ParseDate(strings.TrimSuffix(filepath.Base(path), suffix))
	if err != nil {
		return bars.Rows{}, err
	}
	about, err := os.Stat(path)
	if err != nil {
		return bars.Rows{}, err
	}
	one := day{path: path, size: about.Size(), written: about.ModTime().UnixNano()}
	if known, is := d.remembered(one); is {
		return known, nil
	}
	start := named.At(0, 0, 0, time.UTC).Unix()
	if one.bars, err = (Index{Location: path, Name: label}).Bars(start, start+24*60*60); err != nil {
		return bars.Rows{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.days = append(d.days, one)
	d.days = slices.Delete(d.days, 0, max(0, len(d.days)-daysRemembered))
	return one.bars, nil
}

func (d *Dukascopy) remembered(wanted day) (bars.Rows, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	place := slices.IndexFunc(d.days, func(one day) bool {
		return one.path == wanted.path && one.size == wanted.size && one.written == wanted.written
	})
	if place < 0 {
		return bars.Rows{}, false
	}
	found := d.days[place]
	d.days = append(slices.Delete(d.days, place, place+1), found)
	return found.bars, true
}
