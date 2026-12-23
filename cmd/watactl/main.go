// Command watactl is what is asked of WATA's Go by hand or by a deploy.
//
//	watactl check-config [/app/etc/config.json]    would the services start on it? What the configuration's checks say
//	watactl ta-runner                              does the Pine runner run here, confined? One run on made-up bars
//	watactl ta-replay --rule <id> --from <day>     what a signal rule, or a script, would have raised on recorded days
//	watactl ta-bench --rule <id> --day <day>       what its runs cost in the Pine runner on a recorded day
//
// The last three send, journal and write nothing. They answer in JSON; -h says what else they take.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
)

const configPath = "/app/etc/config.json"

const usage = `usage: watactl check-config [config.json]
       watactl ta-runner
       watactl ta-replay (--rule <id> | --script <id> --asset <asset>) --from <day> [--to <day>] ...
       watactl ta-bench (--rule <id> | --script <id> --asset <asset>) --day <day> ...
`

func main() {
	// Whatever is under way ends with the command, the Pine runner too.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run does what is asked, and gives the exit code: 0 for an answer, 1 when there is none, 2 when it is not asked as above.
func run(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	if len(arguments) > 0 {
		switch command, given := arguments[0], arguments[1:]; {
		case command == "check-config" && len(given) < 2:
			return checkConfig(given, out)
		case command == "ta-runner" && len(given) == 0:
			return tryRunner(ctx, out, wrong)
		case command == "ta-replay":
			return replayDays(ctx, given, out, wrong)
		case command == "ta-bench":
			return measureRuns(ctx, given, out, wrong)
		}
	}
	fmt.Fprint(wrong, usage)
	return 2
}

func checkConfig(given []string, out io.Writer) int {
	path := configPath
	if len(given) > 0 {
		path = given[0]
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
