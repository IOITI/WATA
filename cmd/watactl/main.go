// Command watactl is what is asked of WATA's Go by hand or by a deploy.
//
//	watactl check-config [/app/etc/config.json]    would the services start on it? What the configuration's checks say
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
)

const configPath = "/app/etc/config.json"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(arguments []string, out, wrong io.Writer) int {
	if len(arguments) == 0 || len(arguments) > 2 || arguments[0] != "check-config" {
		fmt.Fprintln(wrong, "usage: watactl check-config [config.json]")
		return 2
	}
	path := configPath
	if len(arguments) == 2 {
		path = arguments[1]
	}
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
