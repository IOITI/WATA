// Package recorder is the service that records Saxo: the quotes of the turbos the trader could buy, and of the indices they
// follow, made into ten-second bars in the database, for the backtests to come.
//
// It is switched on by the operator, and stands on its own: it has its own stream and its own connections to the database,
// and no trading service calls it or waits for it. The commands run by hand beside it are in the package prices.
package recorder

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/saxo/access"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/telegram"
)

const role = "price_recorder"

// Run is the service, a program.Service.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	own := logging.Named(log.Logger, "__main__")
	own.Info(fmt.Sprintf("--- Starting WATA Price Recorder v%s ---", program.Version()))
	settings, err := history.RecorderFrom(c)
	switch {
	case err != nil:
		beIdle(ctx, own, fmt.Sprintf("Invalid price recorder configuration: %s.", err))
		return nil
	case !settings.On:
		beIdle(ctx, own, fmt.Sprintf("The price recorder is switched off (%s.enabled).", section))
		return nil
	}
	sender := telegram.NewSender(c, log.Logger)
	defer sender.Close()
	ending := sync.OnceFunc(func() { own.Info("--- Shutting down WATA Price Recorder ---") })
	defer ending()
	err = record(ctx, c, settings, log, own, sender.Send, ending)
	if ctx.Err() != nil {
		return nil //nolint:nilerr // asked to stop, whatever that cut short
	}
	if err != nil {
		own.Log(ctx, logging.LevelCritical, "Unhandled startup error: "+err.Error())
		telling, done := context.WithTimeout(ctx, telegramWithin)
		defer done()
		_ = sender.Send(telling, "Price Recorder CRITICAL FAILURE: "+err.Error()) // it is in the log
	}
	return err
}

// beIdle stays up until ctx ends, doing nothing: a recorder that ended would only be started again, over and over.
func beIdle(ctx context.Context, log *slog.Logger, why string) {
	log.Warn(why + " The service stays idle.")
	<-ctx.Done()
}

func record(
	ctx context.Context, c *config.Config, settings *history.Recorder, log *logging.Log, own *slog.Logger,
	tell func(ctx context.Context, text string) error, ending func(),
) error {
	// Its own small pool: one that writes the bars, and room for the upkeep beside it.
	db, err := postgres.Open(postgres.Address(c), postgres.Options{Min: 1, Max: 2}, log.Logger)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return err
	}
	if err := db.CreatePriceTables(ctx); err != nil {
		return err
	}
	reader := program.Credentials(role, db, c, log)
	credentials, err := reader.Read(ctx)
	if err != nil {
		return err
	}
	// The login's rows through a connection of its own: a renewal waits for no bar, nor a bar for it.
	logins, err := postgres.Occasional(c, log.Logger)
	if err != nil {
		return err
	}
	defer logins.Close()
	exchange, err := access.Open(ctx, access.Options{Reader: reader, Credentials: credentials, Rows: logins, Log: log})
	if err != nil {
		return err
	}
	defer exchange.Close()

	return serve(ctx, c, settings, Given{
		Saxo: exchange, Account: exchange.Account, Turbos: finder.New(c, exchange, exchange.Account, log.Logger), Rows: db, Say: tell,
		Stream: exchange.Streamed(c, log.Logger),
	}, log, own, ending)
}

// serve records what it is given to record until ctx ends.
func serve(ctx context.Context, c *config.Config, settings *history.Recorder, g Given, log *logging.Log, own *slog.Logger, ending func()) error {
	indices := c.Rule("allowed_indices").In("indice_ids")
	underlyings, err := underlyingsOf(ctx, g.Saxo, g.Account, indices, settings.Extras, logging.Named(log.Logger, "src.price_recorder.instruments"))
	if err != nil {
		return err
	}
	r := newRecorder(settings, underlyings, log.Logger)
	place := c.Text("trade.config.turbo_preference.exchange_id", "")
	r.tables, r.tell = g.Rows, g.Say
	r.find = func(ctx context.Context) ([]instrument, error) {
		return turbosNow(ctx, g.Turbos, place, indices, r.ofThem)
	}
	following := g.Stream
	following.RefreshEvery, following.Prices = time.Duration(settings.RefreshRate)*time.Millisecond, r.take
	quotes := stream.New(following)
	r.prices = quotes

	own.Info(fmt.Sprintf("Price Recorder startup complete. Indices: %s. Underlyings recorded: %d.",
		cmp.Or(strings.Join(slices.Collect(indices.Keys()), ", "), "none"), r.recorded.len()))
	streaming, end := context.WithCancel(context.WithoutCancel(ctx)) // until the last bars are written
	defer end()
	var running sync.WaitGroup
	running.Go(func() { quotes.Run(streaming) })
	r.run(ctx)

	ending()
	quotes.Stop(streaming)
	end()
	running.Wait()
	return nil
}
