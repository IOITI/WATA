// Package program is what WATA's programs have in common: how one starts, on the configuration and the log of its
// container, how it reads its credentials, how it says that it is alive, and how it stops when Docker asks.
package program

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/vault"
)

// Service is what a program runs. Docker's stop ends ctx: the service then finishes what it has in hand, within the time
// its container is given (stop_grace_period in the compose file, 10 s when it says none), and returns nil. An error is
// what it could not start without, or go on.
type Service func(ctx context.Context, c *config.Config, log *logging.Log) error

// Run runs a service, whose log has the application's name, and gives the exit code of its program: 0 once it has stopped
// as it was asked. What a service ends for is said on stderr, which Docker keeps, and by the service in its log.
func Run(application string, service Service) int {
	// Docker's stop is listened to from the first moment: the process is the container's first one, and one that listens
	// to nothing is killed after its time, in the middle of what it does.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return run(ctx, os.Getenv("WATA_CONFIG_PATH"), application, service, os.Stderr)
}

func run(ctx context.Context, path, application string, service Service, wrong io.Writer) int {
	if path == "" {
		fmt.Fprintln(wrong, "FATAL: WATA_CONFIG_PATH not set")
		return 10
	}
	secrets := &logging.Secrets{} // of the shapes of secrets, until the log knows those of the configuration
	fail := func(err error) int {
		fmt.Fprintf(wrong, "%s ended: %s\n", application, secrets.Redact(err.Error()))
		return 1
	}
	c, err := config.Load(path)
	if err != nil {
		return fail(err)
	}
	for _, warning := range c.Warnings {
		fmt.Fprintln(wrong, warning)
	}
	log, err := logging.Open(c, application)
	if err != nil {
		return fail(err)
	}
	defer log.Close()
	secrets = log.Secrets
	if err := service(ctx, c, log); err != nil {
		return fail(err)
	}
	return 0
}

// Credentials reads what is sealed for a service in the database, with its container's key.
func Credentials(role string, db *postgres.DB, c *config.Config, log *logging.Log) *vault.Reader {
	return &vault.Reader{
		Role: role, Rows: db.SealedCredentials, Config: c, Secrets: log.Secrets, Log: log.Logger,
		// The variable is a test's.
		Keys: vault.Keys{Folder: cmp.Or(os.Getenv("WATA_KEYS_DIR"), vault.KeysFolder)},
	}
}

// Grace gives what is in hand when ctx ends some time to finish in: a context that ends that long after it.
func Grace(ctx context.Context, long time.Duration) (context.Context, context.CancelFunc) {
	finishing, end := context.WithCancel(context.WithoutCancel(ctx))
	forget := context.AfterFunc(ctx, func() {
		select {
		case <-finishing.Done():
		case <-time.After(long):
			end()
		}
	})
	return finishing, func() {
		forget()
		end()
	}
}
