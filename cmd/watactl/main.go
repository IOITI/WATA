// Command watactl is what is asked of WATA's Go by hand or by a deploy.
//
//	watactl check-config [/app/etc/config.json]    would the services start on it? What the configuration's checks say
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pytext"
)

const configPath = "/app/etc/config.json"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(arguments []string) int {
	if len(arguments) == 0 || len(arguments) > 2 || arguments[0] != "check-config" {
		fmt.Fprintln(os.Stderr, "usage: watactl check-config [config.json]")
		return 2
	}
	path := configPath
	if len(arguments) == 2 {
		path = arguments[1]
	}
	if _, err := config.Load(path); err != nil {
		// On one line, and cleaned as a log line is: src/release/host.py reads it, and says it to whoever deploys.
		var secrets logging.Secrets
		fmt.Println("REFUSED", pytext.Head(strings.ReplaceAll(secrets.Redact(err.Error()), "\n", " "), 300))
		return 1
	}
	fmt.Println("ACCEPTED")
	return 0
}
