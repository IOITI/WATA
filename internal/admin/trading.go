package admin

import (
	"context"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/trading"
	"github.com/IOITI/wata/internal/pyjson"
)

// trading puts together what the console shows of WATA's trading, which the live events watch too.
func (c *console) trading() {
	c.book = &book.Book{DB: c.reader, Zone: c.Zone}
	sources := &c.watcher.Sources
	sources.OpenPositions = c.book.OpenPositions
	sources.Position = c.position
	sources.Decisions = func(ctx context.Context, most int) ([]*pyjson.Object, error) {
		return c.book.Journal(ctx, book.Days{}, most)
	}
	sources.Paused = func(ctx context.Context) (bool, error) {
		state, err := c.reader.RiskState(ctx)
		return !state.PausedSince.IsZero(), err
	}
	c.dashboard = &trading.Pages{
		Book: c.book, Config: c.config, Zone: c.Zone, Written: c.written, Beats: health.Database{DB: c.reader}.Beats,
		SetAt: setAt,
	}
	c.add(c.dashboard)
}

// position is one by its id, nil when there is none.
func (c *console) position(ctx context.Context, id string) (*pyjson.Object, error) {
	position, err := c.book.Position(ctx, id)
	if position == nil || err != nil {
		return nil, err
	}
	return position.Row, nil
}
