// Package feed is the service that records Capital.com: the quotes of its stream made into ten-second bars in the
// database, sent live to the console's charts, and kept in files, one a day.
//
// It is switched on by the operator, and stands on its own: no trading service calls it or waits for it. The TA engine
// reads its tables and waits for each ten seconds it writes; the backtests read its files.
package feed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
)

const (
	role = "capital_feed"
	// idleSaidEvery is how often a feed with nothing to do says so again: the console takes a state some minutes old for a
	// feed that is down.
	idleSaidEvery = time.Minute
	// goodbye is how long Capital.com has to end the session, and hungUp how long the stream has to say that it leaves.
	goodbye, hungUp = 5 * time.Second, time.Second
)

// Run is the service, a program.Service.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	own := logging.Named(log.Logger, "__main__")
	version := program.Version()
	own.Info(fmt.Sprintf("--- Starting WATA Capital.com Feed v%s ---", version))
	ending := sync.OnceFunc(func() { own.Info("--- Shutting down WATA Capital.com Feed ---") })
	defer ending()
	err := run(ctx, c, log, own, version, ending)
	if ctx.Err() != nil {
		return nil //nolint:nilerr // asked to stop, whatever that cut short
	}
	if err != nil {
		own.Log(ctx, logging.LevelCritical, "Unhandled startup error: "+words(err))
	}
	return err
}

func run(ctx context.Context, c *config.Config, log *logging.Log, own *slog.Logger, version string, ending func()) error {
	// Its own small pool: one that writes the bars, and room for the upkeep beside it.
	db, err := postgres.Open(postgres.Address(c), postgres.Options{Min: 1, Max: 2, Settings: postgres.HereAlone}, log.Logger)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return err
	}
	if err := db.CreateCapitalTables(ctx); err != nil {
		return err
	}

	idle := func(environment, state, why string) error {
		beIdle(ctx, db, own, postgres.FeedState{Version: version, Environment: environment, State: state, Detail: why})
		return nil
	}
	settings, err := capital.ReadSettings(c)
	if wrong := capital.Mistake(""); errors.As(err, &wrong) {
		return idle("", "invalid_config", fmt.Sprintf("Invalid configuration of the Capital.com feed: %s.", wrong))
	} else if err != nil {
		return err
	}
	if !settings.Enabled {
		return idle(settings.Environment, "disabled", fmt.Sprintf("The Capital.com feed is switched off (%s.enabled).", capital.Section))
	}
	credentials, err := program.Credentials(role, db, c, log).Read(ctx)
	if err != nil {
		return err
	}
	login := capital.LoginOf(credentials.Value(vault.CapitalLogin))
	if login == nil {
		why := "set it from the admin's Credentials"
		if credentials.Source(vault.CapitalLogin) == vault.Unreadable {
			why = "its row in PostgreSQL cannot be opened by this service (see its log)"
		}
		return idle(settings.Environment, "no_credentials", fmt.Sprintf("No Capital.com login: %s.", why))
	}

	sender := telegram.NewSender(c, log.Logger)
	defer sender.Close()
	prices := rabbit.FromConfig(c, log.Logger).Broadcaster()
	defer prices.Close()
	client := capital.NewClient(capital.Address(settings.Environment), login, log.Logger)

	r := newRecorder(settings, log.Logger)
	r.version, r.store, r.market, r.tell, r.scrub = version, db, client, sender.Send, login.Scrub
	r.live = newPublisher(prices, log.Logger)
	if settings.DayFiles {
		r.days = newDayFiles(settings.Folder, db, log.Logger)
	}
	if settings.QuoteFiles {
		r.quotes = newQuoteFiles(settings.Folder, settings.QuoteFilesKept, log.Logger)
	}
	stream := capital.NewStream(client, settings.Epics(), r.take, r.expects)
	r.stream = stream.Status
	defer r.close() // the files are finished last

	// The bars that are closed as the feed stops are not sent to the charts, but what goes there ends after them.
	publishing, published := context.WithCancel(context.WithoutCancel(ctx))
	var sending, streaming sync.WaitGroup
	sending.Go(func() { r.live.run(publishing) })
	streaming.Go(func() { stream.Run(ctx) })
	recorded := make([]string, len(settings.Instruments))
	for i, one := range settings.Instruments {
		recorded[i] = one.Epic + " as " + one.Label
	}
	own.Info(fmt.Sprintf("Capital.com Feed startup complete: %s account, %s.", settings.Environment, strings.Join(recorded, ", ")))
	r.run(ctx)

	ending()
	published()
	sending.Wait()
	waitFor(&streaming, hungUp)
	leaving, left := context.WithTimeout(context.WithoutCancel(ctx), goodbye)
	defer left()
	if err := client.Close(leaving); err != nil {
		own.Warn("Error while ending the Capital.com session: " + words(err))
	}
	return nil
}

// waitFor waits for a group, so long at most.
func waitFor(group *sync.WaitGroup, long time.Duration) {
	over := make(chan struct{})
	go func() {
		defer close(over)
		group.Wait()
	}()
	select {
	case <-over:
	case <-time.After(long):
	}
}

// beIdle stays up until ctx ends, doing nothing but saying why: a feed that ended would only be started again, over and
// over.
func beIdle(ctx context.Context, store store, log *slog.Logger, state postgres.FeedState) {
	log.Warn(state.Detail + " The feed stays idle.")
	state.StartedAt, state.Figures = time.Now(), pyjson.Obj()
	for again := true; again; again = pause.For(ctx, idleSaidEvery) == nil {
		state.UpdatedAt = time.Now()
		if err := store.WriteFeedState(ctx, state); err != nil {
			log.Debug("The feed's state could not be written: " + words(err))
		}
	}
}
