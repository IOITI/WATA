package main

import (
	"cmp"
	"context"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/shadow"
	"github.com/IOITI/wata/internal/watchlist"
)

// runWatchlist keeps turbos ready as the live watchlist manager does, and asks both which one they would buy.
func runWatchlist(ctx context.Context, b *shadow.Beside) error {
	listen := cmp.Or(os.Getenv(listenVariable), "127.0.0.1:8090")
	if err := shadow.Loopback(listen); err != nil {
		return err
	}
	zone, err := pytime.Zone(b.Config.Text("trade.config.general.timezone", "Europe/Paris"))
	if err != nil {
		return err
	}
	hours, err := rules.HoursFrom(b.Config.Rule("market_hours"), b.Config.Rule("market_closed_dates"), zone)
	if err != nil {
		return err
	}
	e, account, environment, _, _, err := exchange(ctx, b)
	if err != nil {
		return err
	}
	defer e.Close()
	compared := &shadow.Best{
		Live:   strings.TrimRight(b.Config.Text("trade.config.watchlist_manager.service_url", "http://watchlist_manager1:8081"), "/"),
		Shadow: listen, Indices: slices.Collect(b.Config.Rule("allowed_indices").In("indice_ids").Keys()),
		Open: hours.Open, Log: b.Log.Logger, Compared: b.Compared,
	}
	within, stop := context.WithCancel(ctx)
	var asking sync.WaitGroup
	asking.Go(func() {
		if err := compared.Run(within); err != nil {
			b.Log.Error("The comparison ended: " + err.Error())
		}
	})
	defer asking.Wait()
	defer stop()
	return watchlist.Serve(ctx, b.Config, listen, watchlist.Given{
		Turbos: finder.New(b.Config, e, account, b.Log.Logger),
		Stream: stream.Configured(b.Config, e, environment, account, b.Log.Logger),
	}, b.Log)
}
