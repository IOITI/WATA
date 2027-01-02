// Command watactl is what is asked of WATA's Go by hand or by a deploy.
//
//	watactl check-config [/app/etc/config.json]    would the services start on it? What the configuration's checks say
//	watactl check-image                            would this release run here? Its programs, the system's certificates, config.json
//	watactl manifest [--root <folder>]             what each container runs of this release, for a deploy to compare two
//	watactl answers <address>                      the status a server of this machine answers with, whatever it is
//	watactl prices export --from 2026-10-12        what the price recorder kept, as a file
//	watactl prices probe --keywords "US Tech 100"  does Saxo give this account a price for an instrument?
//	watactl prices tradable [--minutes 10]         which orders Saxo takes on the turbos, and its tradable price beside the
//	                                               InfoPrice WATA reads: nothing is ordered
//	watactl prices history --days 2026-11-24       which past prices Saxo still gives of turbos, beside what WATA recorded
//	watactl ta-runner                              does the Pine runner run here, confined? One run on made-up bars
//	watactl ta-replay --rule <id> --from <day>     what a signal rule, or a script, would have raised on recorded days
//	watactl ta-bench --rule <id> --day <day>       what its runs cost in the Pine runner on a recorded day
//
//	watactl web-token [--new]                      the TradingView webhook's token, shown or made new (watawebtoken)
//	watactl saxo-login                             a login to Saxo, its code handed over to the services (watasaxoauth)
//	watactl admin [--set-password | --enable-totp | --disable-totp | --mcp-token ...]
//	                                               the console's password, second factor and MCP tokens
//	watactl vault keygen|migrate|export-saxo       the services' keys, and the credentials moved into PostgreSQL (watavault)
//
// The ta- commands send, journal and write nothing. They answer in JSON; -h says what else they take.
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

	"github.com/IOITI/wata/internal/admin/console"
	"github.com/IOITI/wata/internal/admin/saxologin"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/recorder/prices"
	"github.com/IOITI/wata/internal/vault/migrate"
	"github.com/IOITI/wata/internal/vault/webtoken"
)

const configPath = "/app/etc/config.json"

const usage = `usage: watactl check-config [config.json]
       watactl check-image
       watactl manifest [--root <folder>]
       watactl answers <address>
       watactl prices export|probe|tradable|history [arguments]
       watactl ta-runner
       watactl ta-replay (--rule <id> | --script <id> --asset <asset>) --from <day> [--to <day>] ...
       watactl ta-bench (--rule <id> | --script <id> --asset <asset>) --day <day> ...
       watactl web-token [--new]
       watactl saxo-login
       watactl admin [--set-password | --enable-totp | --disable-totp | --mcp-token ACTION [NAME] [--days N]]
       watactl vault keygen [--root <folder>] | migrate [--dry-run | --purge-old] | export-saxo
`

func main() {
	// Whatever is under way ends with the command: the Pine runner, the subscriptions made at Saxo.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	context.AfterFunc(ctx, stop) // a second Ctrl-C ends it at once
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run does what is asked, and gives the exit code: 0 for an answer, 2 when it is not asked as above, another when there is
// none.
func run(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	if len(arguments) > 0 {
		switch command, given := arguments[0], arguments[1:]; {
		case (command == "--help" || command == "-h") && len(given) == 0:
			fmt.Fprint(out, usage)
			return 0
		case command == "check-config" && len(given) < 2:
			return checkConfig(given, out)
		case command == "check-image" && len(given) == 0:
			return checkImage(ctx, out, wrong)
		case command == "manifest" && (len(given) == 0 || len(given) == 2 && given[0] == "--root"):
			return sayManifest(ctx, given, out, wrong)
		case command == "answers" && len(given) == 1:
			return sayAnswer(ctx, given[0], out, wrong)
		case command == "prices" && len(given) > 0:
			switch rest := given[1:]; given[0] {
			case "export":
				return prices.Export(ctx, rest, out, wrong)
			case "probe":
				return prices.Probe(ctx, rest, out, wrong)
			case "tradable":
				return prices.Tradable(ctx, rest, out, wrong)
			case "history":
				return prices.History(ctx, rest, out, wrong)
			}
		case command == "ta-runner" && len(given) == 0:
			return tryRunner(ctx, out, wrong)
		case command == "ta-replay":
			return replayDays(ctx, given, out, wrong)
		case command == "ta-bench":
			return measureRuns(ctx, given, out, wrong)
		case command == "web-token":
			return webtoken.Command(ctx, given, out, wrong)
		case command == "saxo-login":
			return saxologin.Command(ctx, out, wrong)
		case command == "admin":
			return console.Command(ctx, given, out, wrong)
		case command == "vault":
			return migrate.Command(ctx, given, out, wrong)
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
		// On one line, and cleaned as a log line is: watadeploy reads it, and says it to whoever deploys.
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
