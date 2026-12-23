package admin

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/datapages"
	"github.com/IOITI/wata/internal/admin/downloads"
	"github.com/IOITI/wata/internal/admin/liveprices"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
)

// data puts together the Data pages: the providers of the prices WATA keeps, their assets, what is downloaded and the live
// prices of the charts that follow them.
func (c *console) data() {
	history := providers.NewHistory(c.Prices)
	downloader, err := program.Beside("wata-dukascopy")
	if err != nil {
		c.as("downloads").Error("The downloader is not found: " + err.Error())
		downloader = "wata-dukascopy"
	}
	fetching := &downloads.Downloads{
		History: history,
		Launch:  downloads.Program("", downloader),
		Publish: c.hub.Publish,
		Log:     c.as("downloads"),
		Config:  func() (*pyjson.Object, error) { return jsonfile.Object(c.ConfigPath) },
	}
	// The switch and the days settled, kept there by the former backtester.
	fetching.Adopt(filepath.Join(c.Backtests, "_fetch"))
	c.atEnd(fetching.Close)

	broker := rabbit.FromConfig(c.config, slog.New(slog.DiscardHandler))
	live := liveprices.New(func(ctx context.Context, take func([]byte), reading func(), failed func(error)) {
		broker.Follow(ctx, liveprices.Binding, liveprices.BrokerQueue, liveprices.Retry, take, reading, failed)
	}, c.as("live_prices"))

	c.add(&datapages.Pages{
		Zone: c.Zone, Config: c.config, Prices: c.Prices, History: history, Downloads: fetching,
		BacktestsOn: c.BacktestsOn, EditingOn: c.EditingOn, Editor: c.editor, Desk: c.desk,
		DB: c.reader, Book: &book.Book{DB: c.reader, Zone: c.Zone}, Live: live,
		Restart: c.operator.restartRequired,
	})
	c.behind(live.Run)
	if c.BacktestsOn {
		c.behind(fetching.Keep)
	}
}
