// Package front is the Go console standing in front of the Python one (WATA_RUNTIME_ADMIN1=both): the Python answers
// everything, as it did, and each answer it gave to a read is then asked of a Go console that can act on nothing, and
// compared. The operator must never notice it.
package front

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
)

const (
	// Behind is the variable that tells the Python console the port it listens on, on this machine alone.
	Behind = "WATA_ADMIN_BEHIND"

	// idle is how long uvicorn keeps a connection that asks nothing.
	idle = 5 * time.Second
	// leaving is how long the Python has to stop when the front itself could not start: Docker gives the container 10 s.
	leaving = 8 * time.Second
	// memory is what the Go runtime tries to stay under: the Python beside it shares the container's.
	memory = 512 << 20
)

// Run runs the front until Docker's stop, or the Python's end, and gives the program's exit code. listen is where it
// listens when not where the configuration says: a test's.
func Run(listen string) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	err := run(ctx, listen)
	if err == nil {
		return 0
	}
	fmt.Fprintf(os.Stderr, "wata-admin ended: %s\n", (&logging.Secrets{}).Redact(err.Error()))
	// The Python's end is told to Docker as it would have been told without the front.
	var ended *pythonEnded
	if errors.As(err, &ended) {
		return ended.code
	}
	return 1
}

// pythonEnded is the Python console's end while the front serves: its exit code, 128 more than the signal that killed it.
type pythonEnded struct{ code int }

func (e *pythonEnded) Error() string {
	return "the Python console ended with code " + strconv.Itoa(e.code)
}

func run(ctx context.Context, listen string) error {
	path := os.Getenv("WATA_CONFIG_PATH")
	if path == "" {
		return errors.New("WATA_CONFIG_PATH not set")
	}
	c, err := config.Load(path)
	if err != nil {
		return err
	}
	// The Python's container is the Go's: it holds itself to little, unless GOMEMLIMIT says otherwise.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(memory)
	}
	// The front writes no log file: the console's is the Python's. What it says goes to Docker.
	said, err := logging.OnStderr(c, slog.LevelInfo)
	if err != nil {
		return err
	}
	log := logging.Named(said.Logger, "go.front")

	behind, err := freePort()
	if err != nil {
		return err
	}
	// The Go console that compares is made while the Python starts: it must never keep the front from starting.
	compared := startComparing(c, listen, log)

	child, err := startChild(behind)
	if err != nil {
		return err
	}
	defer child.stop()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(behind))
	if err := child.answers(ctx, address); err != nil {
		if ctx.Err() != nil {
			return nil //nolint:nilerr // a stop while it starts is no failure
		}
		return err
	}

	server := &http.Server{
		Handler:                      compared.front(address),
		IdleTimeout:                  idle,
		ErrorLog:                     slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		DisableGeneralOptionsHandler: true,
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", compared.address)
	if err != nil {
		return err
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	working, end := context.WithCancel(ctx)
	done := compared.work(working, address)
	defer func() {
		end()
		// What was opened is closed once nothing compares any more. A comparison that does not end keeps nothing from
		// ending: the program's end closes it all.
		select {
		case <-done:
			compared.close()
		case <-time.After(time.Second):
		}
	}()

	select {
	case <-ctx.Done():
	case <-child.ended:
		// The Python's end is the program's, never half a console: what is under way is cut, as it would have been.
		_ = server.Close()
		return &pythonEnded{child.code()}
	case err := <-served:
		return err
	}
	// The stop is handed to the Python, which has for it the time it always had: Docker's, after which everything in the
	// container is killed. No new connection is taken meanwhile, and what is under way goes on.
	child.terminate()
	finishing, cut := context.WithCancel(context.WithoutCancel(ctx))
	defer cut()
	shut := make(chan struct{})
	go func() {
		defer close(shut)
		_ = server.Shutdown(finishing)
	}()
	<-child.ended
	select {
	case <-shut:
	case <-time.After(time.Second):
		cut()
		_ = server.Close()
	}
	return nil
}

func freePort() (int, error) {
	found, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = found.Close() }()
	return found.Addr().(*net.TCPAddr).Port, nil
}

// folderOf is where the comparison writes: a folder of its own beside the admin's.
func folderOf(settings *admin.Settings) string { return filepath.Join(settings.Folder(), "compared") }
