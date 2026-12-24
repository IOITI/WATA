// Command watadeploy says what runs on WATA's server and what the newest release changes of it, and makes the containers that
// changed again, one at a time (watadeploy --help). It is run as root on the server, never in a container.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/IOITI/wata/internal/release"
)

func main() {
	// A terminal that went away is heard of when something is written to it, and ends nothing.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	os.Exit(release.Command(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}
