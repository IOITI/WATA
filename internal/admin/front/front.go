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
	// leaving is how long the Python has to stop: it gives its own requests 5 s, and Docker the container 10.
	leaving = 8 * time.Second
	// memory is what the Go runtime tries to stay under: the Python beside it shares the container's.
	memory = 512 << 20
)

// Run runs the front until Docker's stop, or the Python's end, and gives the program's exit code. listen is where it
// listens when not where the configuration says: a test's.
func Run(listen string) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, listen); err != nil {
		fmt.Fprintf(os.Stderr, "wata-admin ended: %s\n", (&logging.Secrets{}).Redact(err.Error()))
		return 1
	}
	return 0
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
	debug.SetMemoryLimit(memory)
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
	defer compared.close()

	child, err := startChild(behind)
	if err != nil {
		return err
	}
	defer child.stop()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(behind))
	if err := child.answers(ctx, address); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	server := &http.Server{
		Handler:                      compared.front(address),
		IdleTimeout:                  idle,
		ErrorLog:                     slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		DisableGeneralOptionsHandler: true,
	}
	listener, err := net.Listen("tcp", compared.address)
	if err != nil {
		return err
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	working, end := context.WithCancel(ctx)
	defer end()
	done := compared.work(working, address)

	select {
	case <-ctx.Done():
	case <-child.ended:
		// The Python's end is the program's: what is under way is cut, as it would have been.
		_ = server.Close()
		return fmt.Errorf("the Python console ended: %w", cmpError(child.err))
	case err := <-served:
		return err
	}
	// The stop is handed to the Python, whose streams end with it; no new request is taken meanwhile.
	finishing, cut := context.WithTimeout(context.WithoutCancel(ctx), leaving)
	defer cut()
	child.terminate()
	if err := server.Shutdown(finishing); err != nil {
		_ = server.Close()
	}
	select {
	case <-child.ended:
	case <-finishing.Done():
	}
	select {
	case <-done:
	case <-time.After(time.Second):
	}
	return nil
}

func cmpError(err error) error {
	if err == nil {
		return errors.New("exit status 0")
	}
	return err
}

func freePort() (int, error) {
	found, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = found.Close() }()
	return found.Addr().(*net.TCPAddr).Port, nil
}

// folderOf is where the comparison writes: a folder of its own beside the admin's.
func folderOf(settings *admin.Settings) string { return filepath.Join(settings.Folder(), "compared") }
