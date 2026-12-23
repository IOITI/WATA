package history

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pytext"
)

// pricesRead is how many of the first bars say what decimals an instrument's prices have.
const pricesRead = 2000

// Recording is what was recorded of an asset over a time. Its bars are not to be changed: others may read them too.
type Recording struct {
	bars.Rows
	// Said are the decimals its feed says its prices have. Nil where it says none: Saxo's, and Dukascopy's files.
	Said *int
}

// Decimals are those of its prices: its feed's, or else what the first of them carry, two at least.
func (r Recording) Decimals() int {
	if r.Said != nil {
		return *r.Said
	}
	return bars.Decimals(bars.LeastDecimals, r.Bid.Close[:min(r.Len(), pricesRead)])
}

// Database is where the Capital.com feed and the price recorder write what they record.
type Database interface {
	// CapitalInstrument finds the number and the decimals of an epic the feed has recorded.
	CapitalInstrument(ctx context.Context, epic string) (number int64, decimals int, found bool, err error)
	// CapitalBars are an instrument's that begin in [start, end), oldest first.
	CapitalBars(ctx context.Context, number, start, end int64) (bars.Rows, error)
	// SaxoBars are those of an instrument of the price recorder.
	SaxoBars(ctx context.Context, number, start, end int64) (bars.Rows, error)
}

// Assets reads the ten-second bars of WATA's assets, wherever they are kept:
//
//   - capital/<EPIC>: the Capital.com feed's tables, or its day files;
//   - saxo/<number>: the price recorder's table, or files of its bars;
//   - dukascopy/<label>: the days fetched, always in files.
type Assets struct {
	dukascopy *Dukascopy
	db        Database
	files     *Files

	mu      sync.Mutex
	numbers map[string]capital
}

type capital struct {
	number   int64
	decimals int
}

// NewAssets reads the recorded bars from the database and, where it is nil, from files. Without either, only Dukascopy's
// days can be read.
func NewAssets(dukascopy *Dukascopy, db Database, files *Files) *Assets {
	return &Assets{dukascopy: dukascopy, db: db, files: files, numbers: map[string]capital{}}
}

// Bars is what was recorded of an asset from start to end.
func (a *Assets) Bars(ctx context.Context, provider, key string, start, end int64) (Recording, error) {
	switch provider {
	case "dukascopy":
		rows, err := a.dukascopy.Bars(key, start, end)
		return Recording{Rows: rows}, err
	case "capital":
		switch {
		case a.db != nil:
			return a.capital(ctx, key, start, end)
		case a.files != nil:
			return a.files.Capital(key, start, end)
		}
		return Recording{}, errors.New("No database to read Capital.com's bars from (WATA_CONFIG_PATH)")
	case "saxo":
		number, err := strconv.ParseInt(key, 10, 64)
		if err != nil || key[0] == '-' || key[0] == '+' {
			return Recording{}, fmt.Errorf("No Saxo instrument %s", pytext.Repr(key))
		}
		switch {
		case a.db != nil:
			rows, err := a.db.SaxoBars(ctx, number, start, end)
			return Recording{Rows: rows}, err
		case a.files != nil:
			return a.files.Saxo(number, start, end)
		}
		return Recording{}, errors.New("No database to read Saxo's bars from (WATA_CONFIG_PATH)")
	}
	return Recording{}, fmt.Errorf("Replays have no bars of %s/%s", provider, key)
}

func (a *Assets) capital(ctx context.Context, epic string, start, end int64) (Recording, error) {
	a.mu.Lock()
	one, known := a.numbers[epic]
	a.mu.Unlock()
	if !known {
		number, decimals, found, err := a.db.CapitalInstrument(ctx, epic)
		if err != nil {
			return Recording{}, err
		}
		if !found {
			return Recording{}, fmt.Errorf("The Capital.com feed has not recorded %s", epic)
		}
		one = capital{number, decimals}
		a.mu.Lock()
		a.numbers[epic] = one
		a.mu.Unlock()
	}
	rows, err := a.db.CapitalBars(ctx, one.number, start, end)
	return Recording{Rows: rows, Said: &one.decimals}, err
}
