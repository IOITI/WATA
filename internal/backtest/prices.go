package backtest

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/modelled"
	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Prices says where the turbos are read, and the assets beside them.
type Prices struct {
	// Data is "database", the configuration's, "files:<folder>", or "model:<calibration.json>" for turbos made up from an
	// index.
	Data string
	// Files is the folder of recorded days a model's index is read from, rather than from the database.
	Files string
	// Folder is that of WATA's price history: the configuration's when empty.
	Folder string
	// Config reads WATA's configuration, and gives nil where there is none.
	Config func() (*config.Config, error)
}

// turbos gives the days of an index's turbos: those the recorder kept, in the database or in files, or made-up ones.
type turbos interface {
	Day(ctx context.Context, indice string, date pytime.Date, start, end int64) (*recorded.Day, error)
}

type prices struct {
	turbos turbos
	model  *modelled.Calibration // of made-up turbos, nil on the recorded ones
	assets *history.Assets
	close  func()
}

// rows are the ten-second bars of an asset.
func (p *prices) rows(ctx context.Context, provider, key string, start, end int64) (bars.Rows, error) {
	found, err := p.assets.Bars(ctx, provider, key, start, end)
	return found.Rows, err
}

// open finds them. zone is that of the days of made-up turbos.
func (p Prices) open(ctx context.Context, zone *time.Location, log *slog.Logger) (*prices, error) {
	configured, err := p.Config()
	if err != nil {
		return nil, err
	}
	folder := p.Folder
	if folder == "" {
		folder = history.Folder
		if configured != nil {
			folder = configured.Text("admin.persistant.price_history_path", folder)
		}
	}
	dukascopy, opened, data := history.NewDukascopy(folder), &prices{close: func() {}}, p.Data
	fromFiles := func(root string) *history.Assets { return history.NewAssets(dukascopy, nil, history.NewFiles(root)) }
	if path, is := strings.CutPrefix(data, "model:"); is {
		if opened.model, err = modelled.Read(path); err != nil {
			return nil, &NotARun{err.Error()}
		}
		opened.turbos, data = modelled.NewData(opened.model, opened.rows, zone), "database"
		if p.Files != "" {
			opened.assets = fromFiles(p.Files)
			return opened, nil
		}
	}
	if root, is := strings.CutPrefix(data, "files:"); is {
		opened.turbos, opened.assets = recorded.NewFiles(root), fromFiles(root)
		return opened, nil
	}
	if data != "database" {
		return nil, &NotARun{"--data is database, files:<folder> or model:<calibration.json>"}
	}
	if configured == nil || !pyjson.Truthy(configured.Value("postgresql.dsn")) {
		return nil, &NotARun{"No database to read the recorded turbos from (WATA_CONFIG_PATH)"}
	}
	// One connection, which cannot write: a backtest reads what the recorder kept and nothing else.
	db, err := postgres.ForLooking(configured, 1, log)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if opened.turbos == nil {
		opened.turbos = recorded.NewDatabase(db)
	}
	opened.assets, opened.close = history.NewAssets(dukascopy, db, nil), db.Close
	return opened, nil
}

// Measure says how the recorded turbos follow an index, which turbos are made up from it by.
func Measure(ctx context.Context, asked modelled.Asked, from Prices, log *slog.Logger) (*modelled.Calibration, error) {
	opened, err := from.open(ctx, asked.Zone, log)
	if err != nil {
		return nil, err
	}
	defer opened.close()
	return modelled.Calibrate(ctx, opened.turbos, opened.rows, asked)
}
