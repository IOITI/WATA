// Command watactl is what is asked of WATA's Go by hand or by a deploy.
//
//	watactl check-config [/app/etc/config.json]    would the services start on it? What the configuration's checks say
//	watactl prices export --from 2026-10-12        what the price recorder kept, as a file
//	watactl prices probe --keywords "US Tech 100"  does Saxo give this account a price for an instrument?
//	watactl prices tradable [--minutes 10]         which orders Saxo takes on the turbos, and its tradable price beside the
//	                                               InfoPrice WATA reads: nothing is ordered
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/recorder/prices"
)

const configPath = "/app/etc/config.json"

const usage = `usage: watactl check-config [config.json]
       watactl prices export|probe|tradable [arguments]`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	context.AfterFunc(ctx, stop) // a second Ctrl-C ends it at once
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	switch {
	case len(arguments) == 1 && arguments[0] == "check-config":
		return checkConfig(configPath, out)
	case len(arguments) == 2 && arguments[0] == "check-config":
		return checkConfig(arguments[1], out)
	case len(arguments) >= 2 && arguments[0] == "prices":
		switch rest := arguments[2:]; arguments[1] {
		case "export":
			return prices.Export(ctx, rest, out, wrong)
		case "probe":
			return prices.Probe(ctx, rest, out, wrong)
		case "tradable":
			return prices.Tradable(ctx, rest, out, wrong)
		}
	}
	fmt.Fprintln(wrong, usage)
	return 2
}

func checkConfig(path string, out io.Writer) int {
	if err := check(path); err != nil {
		// On one line, and cleaned as a log line is: src/release/host.py reads it, and says it to whoever deploys.
		var secrets logging.Secrets
		fmt.Fprintln(out, "REFUSED", pytext.Head(strings.ReplaceAll(secrets.Redact(err.Error()), "\n", " "), 300))
		return 1
	}
	fmt.Fprintln(out, "ACCEPTED")
	return 0
}

// check says why a service in Go would not start on a configuration: it does not pass its checks, or it holds something
// that the Python takes and the Go does not.
func check(path string) error {
	c, err := config.Load(path)
	if err != nil {
		return err
	}
	return errors.Join(logging.Check(c), postgres.Check(c))
}
