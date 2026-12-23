// Package control restarts WATA's containers when the console asks it to. It is the one program that holds Docker's
// socket: the console, which answers a browser, asks here on a network of the two alone, with a token of theirs. It
// reads neither the configuration nor the database, so that a restart can be asked when either is what is wrong.
package control

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/web"
)

const (
	address   = "0.0.0.0:8090"
	logFile   = "/app/var/log/wata-service-control/wata-service-control.log"
	tokenFile = "/run/secrets/service_control_token" // one of the compose file's
	socket    = "/var/run/docker.sock"
	// shortest is how long a token is at least, in characters.
	shortest = 32
	// grace is how long the requests in hand have at a stop.
	grace = 5 * time.Second
)

// Run is the whole program, and gives its exit code. It answers at listen when it is given one, and its environment may
// name other files than its container's: both are for the tests.
func Run(listen string) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	log, err := logging.OpenAt(cmp.Or(os.Getenv("WATA_CONTROL_LOG_FILE"), logFile))
	if err != nil {
		fmt.Fprintln(os.Stderr, "The control service ended:", err)
		return 1
	}
	defer log.Close()
	token, err := readToken(cmp.Or(os.Getenv("WATA_CONTROL_TOKEN_FILE"), tokenFile))
	if err != nil {
		log.Log(ctx, logging.LevelCritical, "No token to open the control service with: "+pytext.OSError(err))
		return 1
	}
	log.Secrets.Register("service_control.token", token)
	log.Info("--- Starting WATA service control ---")

	whole, end := context.WithCancel(context.WithoutCancel(ctx)) // until the last request is answered, past ctx
	defer end()
	faults := log.ForDocker()
	desk := newDesk(dockerAt(cmp.Or(os.Getenv("WATA_CONTROL_DOCKER_SOCKET"), socket)), token, logging.Named(log.Logger, "src.service_control.app"))
	err = web.Serve(ctx, desk.handler(whole, faults), web.Serving{
		Address: cmp.Or(listen, address), Grace: grace, Seen: os.Stdout, Clean: log.Secrets.Redact, Log: faults,
	})
	if err != nil {
		faults.Error(err.Error())
		return 1
	}
	return 0
}

// readToken reads the token that the console shows: its container is given the same file.
func readToken(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(content) {
		return "", fmt.Errorf("The token in %s is not a text in UTF-8", path)
	}
	token := pytext.Strip(string(content))
	if pytext.Len(token) < shortest {
		return "", fmt.Errorf("The token in %s is too short: at least %d characters", path, shortest)
	}
	return token, nil
}
