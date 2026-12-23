// Package webserver takes WATA's signals in and hands them to the trader. TradingView's alerts come from outside with a
// token of theirs, the signals of the other services inside with another. The trader asks for what is new and waits for it:
// a signal is with it the moment it has come.
package webserver

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/vault"
	"github.com/IOITI/wata/internal/web"
)

const (
	role    = "web_server"
	address = "0.0.0.0:80" // in its container
	// idle is how long a connection is kept without a request. The TA engine rehearses a signal's way every 20 s on the one
	// its signals use: a signal then needs no new one.
	idle = 75 * time.Second
)

// Service gives the web server as a program, answering at listen when it is given one: a test's.
func Service(listen string) program.Service {
	return func(ctx context.Context, c *config.Config, log *logging.Log) error {
		log.Info("WATA Web-server API is running")
		open, err := readTokens(ctx, c, log)
		if err != nil || ctx.Err() != nil {
			return err
		}
		for _, one := range []struct{ token, whose string }{
			{vault.WebhookToken, "TradingView's webhook"}, {vault.InternalToken, "the other services"},
		} {
			if open.closed(one.token) {
				log.Error(fmt.Sprintf("No token for %s: every request of theirs is refused until one is set (admin's Credentials)", one.whose))
			}
		}
		faults := log.ForDocker()
		return web.Serve(ctx, newDesk(c, open, log.Logger, os.Stdout).handler(faults), web.Serving{
			// Without a grace: a poll in hand at the stop goes on to its end. One answered early, and with nothing, would
			// have the trader take this server for one that cannot wait, and ask it slowly until its own restart.
			Address: cmp.Or(listen, address), Idle: idle, Seen: os.Stdout, Clean: log.Secrets.Redact, Log: faults,
		})
	}
}

// readTokens reads the two tokens, which are all that this service has in the database. It waits for them while the database
// cannot be read: nothing is answered before.
func readTokens(ctx context.Context, c *config.Config, log *logging.Log) (doors, error) {
	db, err := postgres.Occasional(c, log.Logger)
	if err != nil {
		return doors{}, err
	}
	defer db.Close()
	reader := program.Credentials(role, db, c, log)
	read := reader.ReadWaiting(ctx, 0)
	return doors{read, reader.WebTokens(read)}, nil
}
