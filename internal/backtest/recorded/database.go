package recorded

import (
	"context"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

// seenMargin is how long before a day a turbo may have been named last and still be recorded on it: the recorder keeps it
// until its day ends.
const seenMargin = 24 * time.Hour

// Database are the days in the recorder's tables.
type Database struct{ db *postgres.DB }

// NewDatabase reads them through a pool, which needs to write nothing.
func NewDatabase(db *postgres.DB) *Database { return &Database{db} }

// Day is a day of an index's turbos.
func (d *Database) Day(ctx context.Context, indice string, date pytime.Date, start, end int64) (*Day, error) {
	from, until := time.Unix(start, 0).UTC(), time.Unix(end, 0).UTC()
	named, err := d.db.RecordedTurbos(ctx, indice, from.Add(-seenMargin), until)
	if err != nil {
		return nil, err
	}
	of := make(map[int64]*Series, len(named))
	all := make([]*Series, 0, len(named))
	for _, one := range named {
		direction := turbo.Direction(strings.ToLower(one.Direction))
		if !direction.Known() {
			continue
		}
		series := &Series{Turbo: Turbo{
			ID: one.ID, UIC: &one.UIC, AssetType: one.AssetType, Symbol: one.Symbol, Description: one.Description, Issuer: one.Issuer,
			Level: one.Level, Direction: direction, Currency: one.Currency,
		}}
		of[one.ID] = series
		all = append(all, series)
	}
	if len(all) > 0 {
		err = d.db.EachPriceBar(ctx, from, until, func(bar *postgres.PriceBar) {
			if series := of[bar.Instrument]; series != nil {
				series.Bars = append(series.Bars, Bar{
					At: bar.At, Open: bar.BidOpen, High: bar.BidHigh, Low: bar.BidLow, Close: bar.BidClose,
					AskOpen: bar.AskOpen, AskClose: bar.AskClose, DelayMinutes: bar.DelayMinutes,
				})
			}
		})
		if err != nil {
			return nil, err
		}
	}
	turbos := all[:0]
	for _, series := range all {
		if len(series.Bars) > 0 {
			series.sorted()
			turbos = append(turbos, series)
		}
	}
	heard, err := d.db.RecorderListened(ctx, from, until)
	if err != nil {
		return nil, err
	}
	var listened []int64
	if len(heard) > 0 {
		listened = make([]int64, 0, len(heard))
	}
	for _, one := range heard {
		if one.FeedOK {
			listened = append(listened, one.At)
		}
	}
	return NewDay(date, start, end, indice, turbos, listened), nil
}
