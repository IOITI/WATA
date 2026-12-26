// Package program is what WATA's programs have in common: how one starts, on the configuration and the log of its
// container, how it reads its credentials, how it says that it is alive, and how it stops when Docker asks.
package program

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/vault"
)

// inHand is how long a service has to write down what it has in hand once its server leads no more. Another one waits for longer
// than that, counted from the end of the lead, before it trades (internal/cluster).
const inHand = 2 * time.Second

// Service is what a program runs. Docker's stop ends ctx: the service then finishes what it has in hand, within the time
// its container is given (stop_grace_period in the compose file, 10 s when it says none), and returns nil. An error is
// what it could not start without, or go on.
type Service func(ctx context.Context, c *config.Config, log *logging.Log) error

// Run runs a service, whose log has the application's name, and gives the exit code of its program: 0 once it has stopped
// as it was asked. What a service ends for is said on stderr, which Docker keeps, and by the service in its log.
//
// Where WATA has several servers, the service begins once this one leads, and ends with its lead (internal/lease): Docker
// starts it again, to wait. It is told as Docker's stop is, by the end of ctx, with a moment to finish in.
func Run(application string, service Service) int { return RunMeanwhile(application, nil, service) }

// RunMeanwhile is Run for a program that has something to do while its server does not lead, too: it has ended before the service
// begins. What goes wrong with it is said, and it is begun again.
func RunMeanwhile(application string, meanwhile, service Service) int {
	// Docker's stop is listened to from the first moment: the process is the container's first one, and one that listens
	// to nothing is killed after its time, in the middle of what it does.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return run(ctx, os.Getenv("WATA_CONFIG_PATH"), application, meanwhile, service, os.Stderr)
}

func run(ctx context.Context, path, application string, meanwhile, service Service, wrong io.Writer) int {
	if path == "" {
		fmt.Fprintln(wrong, "FATAL: WATA_CONFIG_PATH not set")
		return 10
	}
	secrets := &logging.Secrets{} // of the shapes of secrets, until the log knows those of the configuration
	fail := func(err error) int {
		fmt.Fprintf(wrong, "%s ended: %s\n", application, secrets.Redact(err.Error()))
		return 1
	}
	over := waits(ctx, path, application, meanwhile, wrong)
	lead, err := lease.Wait(ctx, path, func(text string) { fmt.Fprintln(wrong, application+": "+text) })
	over()
	if ctx.Err() != nil && err != nil {
		return 0 // stopped while it waited: nothing was begun
	}
	if err != nil {
		return fail(err)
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
	if lead != nil {
		log.Info(fmt.Sprintf("This server leads (term %d): %s begins.", lead.Term(), application))
	}
	var once sync.Once
	says := func(lost error) {
		once.Do(func() { log.Error(fmt.Sprintf("%s ends, and waits for the lead: %s", application, lost)) })
	}
	led, ended := whileItLeads(ctx, lead, func(lost error) {
		go says(lost) // a disk that does not answer holds nothing up
		time.Sleep(inHand)
		os.Exit(fail(lost)) // whatever the service still does: another server may trade from now on
	})
	defer ended()
	err = service(led, c, log)
	if lost := context.Cause(led); errors.Is(lost, lease.ErrLost) {
		says(lost) // before the log is closed
		return fail(lost)
	}
	if err != nil {
		return fail(err)
	}
	return 0
}

// begunAfter is how long a program waits for the lead before it does what it has to do meanwhile: the one of the server that
// leads has it at once.
const begunAfter = time.Second

// waits does what a program has to do while it waits. over ends it, and comes back once it has ended.
func waits(ctx context.Context, path, application string, meanwhile Service, wrong io.Writer) (over func()) {
	if meanwhile == nil {
		return func() {}
	}
	ctx, end := context.WithCancel(ctx)
	ended := make(chan struct{})
	once := func() error {
		c, err := config.Load(path)
		if err != nil {
			return err
		}
		log, err := logging.Open(c, application)
		if err != nil {
			return err
		}
		defer log.Close()
		return fault.Try(func() error { return meanwhile(ctx, c, log) })
	}
	go func() {
		defer close(ended)
		secrets := &logging.Secrets{}
		for long := begunAfter; pause.For(ctx, long) == nil; long = again {
			if err := once(); err != nil && ctx.Err() == nil {
				fmt.Fprintf(wrong, "%s cannot do what it does while it waits for the lead: %s\n", application, secrets.Redact(err.Error()))
			}
		}
	}()
	return func() {
		end()
		<-ended
	}
}

const again = 5 * time.Second

// whileItLeads is the context of a service: it carries the lead of its server, and ends with it. ended is told why, beside the
// service, which finishes meanwhile.
func whileItLeads(ctx context.Context, lead *lease.Lead, ended func(lost error)) (led context.Context, over func()) {
	led, end := context.WithCancelCause(lease.With(ctx, lead))
	if lead == nil {
		return led, func() { end(nil) }
	}
	// Docker's stop does not end the watch: a service may take a minute to finish what it has in hand.
	watched, stop := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		if lost := lead.Watch(watched); lost != nil {
			end(lost)
			ended(lost)
		}
	}()
	return led, func() {
		stop()
		end(nil)
	}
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
