package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The command is wata-dukascopy, and says of itself what Python's did: the console keeps what it says, and shows the end
// of it when a download fails.
const program = "python -m src.price_history.dukascopy"

const usage = `usage: python -m src.price_history.dukascopy [-h] --from FIRST_DAY
                                             [--to LAST_DAY] [--root ROOT]
                                             [--symbol SYMBOL] [--label LABEL]
                                             [--workers WORKERS]
                                             [--attempts ATTEMPTS]
                                             [--low-priority]
                                             [--report REPORT]
`

const help = usage + `
Fetch the US Tech 100 index from Dukascopy as ten-second bars.

options:
  -h, --help           show this help message and exit
  --from FIRST_DAY     first day (UTC), YYYY-MM-DD
  --to LAST_DAY        last day included (default: the first day)
  --root ROOT          where the history is kept (default:
                       var/lib/price_history)
  --symbol SYMBOL      Dukascopy's name of the instrument (default:
                       USATECHIDXUSD)
  --label LABEL        the indice it stands for (default: us100)
  --workers WORKERS    hours fetched at the same time
  --attempts ATTEMPTS  tries per hour before giving up for this run
  --low-priority       give way to everything else on the machine
  --report REPORT      file to write what became of each day to, as JSON
`

var options = []string{"--help", "--from", "--to", "--root", "--symbol", "--label", "--workers", "--attempts", "--low-priority", "--report"}

type arguments struct {
	first, last       pytime.Date
	source            Source
	workers, attempts int
	low               bool
	report            *string
}

var errHelp = errors.New("help asked")

// parse reads the command line as argparse reads it.
func parse(line []string) (arguments, error) {
	a := arguments{source: Source{Root: DefaultRoot, Symbol: Symbol, Label: DefaultLabel}, workers: DefaultWorkers, attempts: DefaultAttempts}
	var unknown []string
	var first, last bool
	for i := 0; i < len(line); i++ {
		word := line[i]
		name, value, given := strings.Cut(word, "=")
		if word == "-h" {
			return a, errHelp
		}
		if !strings.HasPrefix(name, "--") || name == "--" {
			unknown = append(unknown, word)
			continue
		}
		if !slices.Contains(options, name) {
			var alike []string
			for _, option := range options {
				if strings.HasPrefix(option, name) {
					alike = append(alike, option)
				}
			}
			switch len(alike) {
			case 0:
				unknown = append(unknown, word)
				continue
			case 1:
				name = alike[0]
			default:
				return a, fmt.Errorf("ambiguous option: %s could match %s", word, strings.Join(alike, ", "))
			}
		}
		if name == "--help" || name == "--low-priority" {
			if given {
				return a, fmt.Errorf("argument %s: ignored explicit argument %s", name, pytext.Repr(value))
			}
			if name == "--help" {
				return a, errHelp
			}
			a.low = true
			continue
		}
		if !given {
			if i+1 >= len(line) || isOption(line[i+1]) {
				return a, fmt.Errorf("argument %s: expected one argument", name)
			}
			i++
			value = line[i]
		}
		var err error
		switch name {
		case "--from":
			a.first, err = pytime.ParseDate(value)
			first = true
		case "--to":
			a.last, err = pytime.ParseDate(value)
			last = true
		case "--root":
			a.source.Root = value
		case "--symbol":
			a.source.Symbol = value
		case "--label":
			a.source.Label = value
		case "--workers":
			a.workers, err = strconv.Atoi(pytext.Strip(value))
		case "--attempts":
			a.attempts, err = strconv.Atoi(pytext.Strip(value))
		case "--report":
			a.report = &value
		}
		if err != nil {
			kind := "int"
			if name == "--from" || name == "--to" {
				kind = "fromisoformat"
			}
			return a, fmt.Errorf("argument %s: invalid %s value: %s", name, kind, pytext.Repr(value))
		}
	}
	if !first {
		return a, errors.New("the following arguments are required: --from")
	}
	if len(unknown) > 0 {
		return a, fmt.Errorf("unrecognized arguments: %s", strings.Join(unknown, " "))
	}
	if !last {
		a.last = a.first
	}
	if a.last.Before(a.first) {
		return a, errors.New("--to is before --from")
	}
	return a, nil
}

// isOption says whether argparse takes a word for an option rather than for a value: a negative number is a value.
func isOption(word string) bool {
	if len(word) < 2 || word[0] != '-' || strings.Contains(word, " ") {
		return false
	}
	_, err := strconv.ParseFloat(word, 64)
	return err != nil
}

// Command runs wata-dukascopy and gives its exit code: 1 when days are left incomplete.
func Command(ctx context.Context, line []string, stdout, stderr io.Writer, asking Asking) int {
	a, err := parse(line)
	if errors.Is(err, errHelp) {
		_, _ = io.WriteString(stdout, help)
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s%s: error: %v\n", usage, program, err)
		return 2
	}
	if a.low {
		process.Yield(process.LowestPriority)
	}
	asking.Workers, asking.Attempts = a.workers, a.attempts
	if asking.Pause == 0 {
		asking.Pause = RetryPause
	}
	asking.Progress = func(message string) { _, _ = fmt.Fprintln(stdout, message) }
	days, err := asking.Sync(ctx, a.source, a.first, a.last)
	if err == nil && a.report != nil {
		err = writeReport(*a.report, days)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	var incomplete []string
	ready := 0
	for _, day := range days {
		switch day.Status {
		case Incomplete, NotTried:
			incomplete = append(incomplete, day.Day.String())
		case Written, Kept, Partial:
			ready++
		case Empty:
		}
	}
	_, _ = fmt.Fprintf(stdout, "%d day(s) ready in %s, %d incomplete.\n", ready, a.source.BarsFolder(), len(incomplete))
	if len(incomplete) > 0 {
		_, _ = fmt.Fprintf(stdout, "Run the same command again to fetch what is missing: %s\n", strings.Join(incomplete, ", "))
		return 1
	}
	return 0
}

// writeReport writes what became of each day, for whoever ran the command without reading what it printed.
func writeReport(path string, days []Day) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	listed := make([]any, len(days))
	for i, day := range days {
		listed[i] = pyjson.Obj("day", day.Day.String(), "status", string(day.Status), "bars", day.Bars,
			"unpublished_hours", day.Unpublished, "unanswered_hours", day.Unanswered)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { //nolint:gosec // as Python makes them
		return err
	}
	return jsonfile.Write(path, pyjson.Obj("days", listed), pyjson.Style{Indent: 2})
}
