package history

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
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

// Database is what is read of WATA's own, a *postgres.DB: the tables of the Capital.com feed and of the price recorder.
type Database interface {
	CapitalAsset(ctx context.Context, epic string) (asset postgres.CapitalAsset, there bool, err error)
	CapitalBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error)
	RecorderBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error)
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
	close     func()

	mu    sync.Mutex
	epics map[string]postgres.CapitalAsset // those the feed was found to record
}

// NewAssets reads the recorded bars from the database and, where it is nil, from files. Without either, only Dukascopy's
// days can be read.
func NewAssets(dukascopy *Dukascopy, db Database, files *Files) *Assets {
	return &Assets{dukascopy: dukascopy, db: db, files: files, close: func() {}, epics: map[string]postgres.CapitalAsset{}}
}

// Open reads the assets of a provider for a program that runs beside the services: from the recorded days of a folder when
// one is named, or else, but for Dukascopy's, from the database of the configuration, through one connection that cannot
// write. prices is the folder of WATA's prices. c is nil for a program that runs without a configuration.
func Open(c *config.Config, provider, prices, files string, log *slog.Logger) (*Assets, error) {
	dukascopy := NewDukascopy(prices)
	switch {
	case files != "":
		return NewAssets(dukascopy, nil, NewFiles(files)), nil
	case provider != "capital" && provider != "saxo":
		return NewAssets(dukascopy, nil, nil), nil
	case c == nil || !pyjson.Truthy(c.Value("postgresql.dsn")):
		return nil, errors.New("No database to read Capital.com's or Saxo's bars from (WATA_CONFIG_PATH)")
	}
	db, err := postgres.ForLooking(c, 1, log)
	if err != nil {
		return nil, err
	}
	assets := NewAssets(dukascopy, db, nil)
	assets.close = db.Close
	return assets, nil
}

// Close gives back the connection that Open made.
func (a *Assets) Close() { a.close() }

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
			rows, err := a.db.RecorderBars(ctx, number, time.Unix(start, 0), time.Unix(end, 0))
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
	asset, known := a.epics[epic]
	a.mu.Unlock()
	if !known {
		var err error
		if asset, known, err = a.db.CapitalAsset(ctx, epic); err != nil {
			return Recording{}, err
		} else if !known {
			return Recording{}, fmt.Errorf("The Capital.com feed has not recorded %s", epic)
		}
		a.mu.Lock()
		a.epics[epic] = asset
		a.mu.Unlock()
	}
	rows, err := a.db.CapitalBars(ctx, asset.ID, time.Unix(start, 0), time.Unix(end, 0))
	return Recording{Rows: rows, Said: asset.Decimals}, err
}
