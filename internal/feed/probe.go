package feed

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/program/argparse"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/vault"
)

const (
	// settles is how long after a minute Capital.com's own candle of it is there.
	settles = 5 * time.Second
	// interrupted is the exit code of a command that Ctrl-C ended.
	interrupted = 130
)

// Probe is a command run by hand before the feed is switched on: it says what Capital.com gives a login, and what its
// documentation leaves open. With --search, it lists the markets a term finds. With --history, it says how far back the
// candles of a minute of some instruments go. With --epic, it says:
//
//   - the instrument as Capital.com describes it, with its opening hours;
//   - where the stream of the session is, and that it sends quotes;
//   - how many arrive and how late, from Capital.com's time of each to its receipt;
//   - minute by minute, the quotes received and the changes of price counted, beside the volume that Capital.com gives the
//     same minute, which its documentation does not define: whichever of the two it counts, if either, is the volume that
//     TradingView's chart of Capital.com shows.
//
// The login is read from the environment, or from the database where the feed's key is, and nothing of it is written. The
// account is the one asked for, or else that of the feed's settings. The end of ctx, Ctrl-C, ends the listening sooner, and
// the command at any other moment. It gives the program's exit code.
func Probe(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	asked, err := askedOf(arguments, wrong)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return 0
	case err != nil:
		return 2
	}
	log := &logging.Log{Logger: slog.New(onlyWarnings{wrong}), Secrets: &logging.Secrets{}}
	c, err := config.Load(os.Getenv("WATA_CONFIG_PATH"))
	if err != nil {
		c = nil // outside the feed's container
	}
	if asked.environment == "" {
		asked.environment = environmentOf(c)
	}
	login, missing := capital.LoginOfEnvironment()
	if login == nil && c != nil {
		login = sealedLogin(ctx, c, log)
	}
	if login == nil {
		fmt.Fprintf(wrong, "No login: set the Capital.com login in the admin's Credentials (read in the feed's container), or %s in the environment.\n",
			strings.Join(missing, ", "))
		return 2
	}
	client := capital.NewClient(capital.Address(asked.environment), login, log.Logger)
	defer func() {
		leaving, left := context.WithTimeout(context.WithoutCancel(ctx), goodbye)
		defer left()
		_ = client.Close(leaving) // said in the log
	}()
	err = asked.answer(ctx, client, out)
	switch {
	case errors.Is(err, context.Canceled):
		return interrupted
	case errors.Is(err, capital.ErrLoginRefused):
		fmt.Fprintf(wrong, "%s. Check the three variables and the account (%s).\n", err, asked.environment)
		return 1
	case err != nil:
		fmt.Fprintln(wrong, login.Scrub(orKind(err)))
		return 1
	}
	return 0
}

// question is what the command is asked: a search, an instrument, or the past of some.
type question struct {
	search, epic string
	history      []string
	environment  string // "" for that of the feed's settings
	minutes      float64
}

// askedOf reads the arguments. What is wrong with them is written, and how they are used.
func askedOf(arguments []string, wrong io.Writer) (question, error) {
	var q question
	flags := flag.NewFlagSet("wata-capital-feed probe", flag.ContinueOnError)
	flags.SetOutput(wrong)
	flags.StringVar(&q.search, "search", "", `a search, e.g. "US Tech 100"`)
	flags.StringVar(&q.epic, "epic", "", "an instrument, e.g. US100: its details, its quotes and its volume")
	flags.Func("history", "up to 5 instruments, e.g. US100,DE40: how far back their 1-minute candles go", func(given string) error {
		q.history = strings.Split(given, ",")
		for _, epic := range q.history {
			if !capital.IsEpic(epic) {
				return fmt.Errorf("%s is not a name of Capital.com's, such as US100", pytext.Repr(epic))
			}
		}
		if len(q.history) > mostEpics {
			return fmt.Errorf("%d instruments at most", mostEpics)
		}
		return nil
	})
	flags.StringVar(&q.environment, "environment", "", "which account the key logs into, "+strings.Join(capital.Environments, " or ")+" (that of the feed's settings, or else "+capital.Demo+")")
	flags.Float64Var(&q.minutes, "minutes", 3, "how long to listen to the stream")
	flags.Usage = func() {
		fmt.Fprintf(wrong, "Check what Capital.com gives this login (%s in the environment): either --search, --epic or --history.\n", strings.Join(capital.Variables, ", "))
		flags.PrintDefaults()
	}
	if err := flags.Parse(arguments); err != nil {
		return q, err
	}
	asked := 0
	for _, one := range []bool{q.search != "", q.epic != "", len(q.history) > 0} {
		if one {
			asked++
		}
	}
	var err error
	switch {
	case flags.NArg() > 0:
		err = fmt.Errorf("unrecognized arguments: %s", strings.Join(flags.Args(), " "))
	case asked != 1:
		err = errors.New("one of the arguments --search --epic --history is required, and one only")
	case q.environment != "" && !slices.Contains(capital.Environments, q.environment):
		err = errors.New(argparse.WrongChoice("--environment", q.environment, capital.Environments...))
	}
	if err != nil {
		fmt.Fprintln(wrong, err)
		flags.Usage()
	}
	return q, err
}

// answer asks Capital.com, and writes what it said.
func (q question) answer(ctx context.Context, client *capital.Client, out io.Writer) error {
	session, err := client.Session(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Logged in to the %s account.\n", q.environment)
	if q.search != "" {
		found, err := client.Search(ctx, q.search)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, foundFor(q.search, found))
		return nil
	}
	if len(q.history) > 0 {
		fmt.Fprintln(out, "How far back Capital.com's 1-minute candles go: a question a second, and under a minute for each instrument.")
		l := &looking{in: client, now: time.Now(), every: betweenAsks}
		for _, epic := range q.history {
			found, err := l.reachOf(ctx, epic)
			if err == nil || found.market.Epic != "" {
				fmt.Fprintln(out, "\n"+found.said())
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	described, err := client.Market(ctx, q.epic)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Listening to %s for %s min (Ctrl-C ends it sooner)...\n", q.epic, pynum.General(q.minutes, 6))
	quotes, took := listen(ctx, client, q.epic, time.Duration(q.minutes*float64(time.Minute)))
	if ctx.Err() != nil {
		ctx = context.WithoutCancel(ctx) // what was heard until then is told
	}
	var candles []capital.Candle
	if len(quotes) > 0 {
		if pause.For(ctx, settles) != nil {
			return ctx.Err()
		}
		first := slices.MinFunc(quotes, inTime)
		// Until now: a moment to come is refused. What was heard is told, whatever becomes of its minutes.
		candles, err = client.Minutes(ctx, q.epic, first.minute(), time.Now().Add(-time.Second), 1000)
	}
	fmt.Fprintln(out, report(described, session.Stream, quotes, took.Seconds(), candles))
	return err
}

// listen gives the quotes of an instrument that the stream sends for so long, and how long that was.
func listen(ctx context.Context, client *capital.Client, epic string, long time.Duration) (quotes []heard, took time.Duration) {
	listening, over := context.WithTimeout(ctx, long)
	defer over()
	began := time.Now()
	take := func(q capital.Quote) {
		if q.Epic == epic {
			quotes = append(quotes, heardAt(time.Now(), q))
		}
	}
	// Nothing is expected of it: a market that is closed is silent, and that is an answer too.
	capital.NewStream(client, []string{epic}, take, func() bool { return false }).Run(listening)
	return quotes, time.Since(began)
}

// environmentOf is the account of the feed's settings, or Demo when they say none.
func environmentOf(c *config.Config) string {
	if c == nil {
		return capital.Demo
	}
	settings, _ := capital.ReadSettings(c) // whatever else is wrong with them
	if !slices.Contains(capital.Environments, settings.Environment) {
		return capital.Demo
	}
	return settings.Environment
}

// sealedLogin is the login that the database holds for the feed, nil where its key is not.
func sealedLogin(ctx context.Context, c *config.Config, log *logging.Log) *capital.Login {
	db, err := postgres.Open(postgres.Address(c), postgres.Options{Max: 1}, log.Logger)
	if err != nil {
		return nil
	}
	defer db.Close()
	found, err := program.Credentials(role, db, c, log).Read(ctx, vault.CapitalLogin)
	if err != nil {
		return nil
	}
	return capital.LoginOf(found.Value(vault.CapitalLogin))
}

// onlyWarnings writes the lines of a log that say something is wrong, their words alone.
type onlyWarnings struct{ to io.Writer }

func (o onlyWarnings) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn
}
func (o onlyWarnings) WithAttrs([]slog.Attr) slog.Handler { return o }
func (o onlyWarnings) WithGroup(string) slog.Handler      { return o }
func (o onlyWarnings) Handle(_ context.Context, line slog.Record) error {
	_, err := fmt.Fprintln(o.to, line.Message)
	return err
}
