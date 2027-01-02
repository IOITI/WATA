package prices

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	turbos "github.com/IOITI/wata/internal/turbo"
)

const (
	historyUsage = `usage: wataprices history [-h] --days DAYS [--others NAMES]
                          [--every SECONDS] [--out OUT]
`
	historyHelp = `
Ask Saxo which past prices of the turbos it still gives, minute by minute, and
compare them with what WATA recorded. Nothing is ordered, and nothing is asked
while the market is open.

options:
  -h, --help       show this help message and exit
  --days DAYS      recorded days to compare, e.g. 2026-11-24,2026-12-09 (at
                   most 5)
  --others NAMES   other underlyings to look for, e.g. "DAX,NVIDIA" (at most 5)
  --every SECONDS  how long from one question to the next (default 2, at least
                   1)
  --out OUT        the file of every answer (default:
                   var/lib/price_export/history-<moment>.jsonl.gz)
`
)

const (
	// mostNamed is how many days are compared at most, and how many other underlyings are looked for.
	mostNamed = 5
	// mostSilent is after how many questions in a row without an answer Saxo is left alone.
	mostSilent = 3
)

// paris is where the turbos are quoted: a day of theirs goes from 08:00 to 22:00 there.
var paris = pytime.MustZone("Europe/Paris")

// lookback is what History is asked for.
type lookback struct {
	days   []pytime.Date // compared with what WATA recorded
	others []string      // underlyings looked for beside WATA's index
	every  float64       // seconds from one question to the next
	path   string
}

func (l *lookback) form() form {
	return form{
		program: "wataprices history", usage: historyUsage, help: historyHelp, needed: "--days",
		options: []option{
			{name: "--days", kind: "fromisoformat", take: func(value string) error {
				l.days = nil
				for _, one := range namedIn(value) {
					day, err := pytime.ParseDate(one)
					if err != nil {
						return err
					}
					l.days = append(l.days, day)
				}
				return nil
			}},
			{name: "--others", take: func(value string) error {
				l.others = namedIn(value)
				return nil
			}},
			aNumber("--every", func(every float64) { l.every = every }), aText("--out", &l.path),
		},
	}
}

func (l *lookback) check() error {
	switch {
	case len(l.days) == 0 || len(l.days) > mostNamed:
		return fmt.Errorf("--days takes 1 to %d days", mostNamed)
	case len(l.others) > mostNamed:
		return fmt.Errorf("--others takes %d names at most", mostNamed)
	case !(1 <= l.every && l.every <= 60):
		return errors.New("--every must be between 1 and 60")
	}
	return nil
}

// namedIn are the words of a list, which commas separate.
func namedIn(value string) []string {
	var all []string
	for one := range strings.SplitSeq(value, ",") {
		if one = strings.TrimSpace(one); one != "" {
			all = append(all, one)
		}
	}
	return all
}

// History says which past prices of the turbos Saxo still gives, and how near they are to those WATA recorded, before
// anything is built on them:
//
//	--days 2026-11-24,2026-12-09 --others "DAX,NVIDIA"
//
// It asks for the minutes of some thirty turbos that WATA recorded: near the money and far from it, new and old, knocked out,
// and no longer followed. Then for those of a few days of which WATA has its own bars, compared minute by minute. Last, for
// what a search says of a turbo, whether it lists them all, and which there are on other underlyings.
//
// These questions share Saxo's limits with the trader's: they are asked one at a time, some seconds apart, while the market
// is closed, and no more once Saxo refuses one for its limits. What was found until then is told all the same. Every answer
// is kept in a file, and nothing in the database.
func History(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	asked := lookback{every: 2}
	if code, ends := asked.form().read(arguments, asked.check, out, wrong); ends {
		return code
	}
	return run(ctx, logging.OnTerminal(wrong, "%(levelname)s %(name)s: %(message)s"), wrong, func(ctx context.Context, c *config.Config, log *logging.Log) error {
		closed := func(at time.Time) bool {
			open, err := deploy.MarketOpen(pyjson.Obj("trade", c.Section("trade")), pytime.Timestamp(at))
			return err == nil && !open && outsideHours(at)
		}
		began := pytime.Now()
		if !closed(began) {
			return errors.New("These questions share Saxo's limits with the trader's: ask them once the market is closed, at night or on a weekend.")
		}
		db, err := postgres.Occasional(c, log.Logger)
		if err != nil {
			return err
		}
		defer db.Close()
		h := &historian{
			wata: db, closed: closed, now: began, every: time.Duration(asked.every * float64(time.Second)),
			exchange: c.Text("trade.config.turbo_preference.exchange_id", ""),
			least:    c.Number("trade.config.turbo_preference.price_range.min", 0), most: c.Number("trade.config.turbo_preference.price_range.max", 0),
			tell: func(form string, values ...any) { fmt.Fprintf(wrong, form+"\n", values...) },
		}
		for index, underlying := range c.Rule("allowed_indices").In("indice_ids").All() {
			h.index, h.underlying = index, pytext.Str(underlying)
			break // the one WATA trades
		}
		told := &findings{index: h.index, underlying: h.underlying}
		if told.all, told.fatesKnown, err = h.recorded(ctx, turbos.IndexEpic(c.Section("trade.config.capital_feed"), h.index)); err != nil {
			return err
		}
		if len(told.all) == 0 {
			return fmt.Errorf("WATA recorded no turbo of %s yet: there is none to ask Saxo about.", h.index) //nolint:staticcheck // a sentence
		}
		client, err := logIn(ctx, db, c, log)
		if err != nil {
			return err
		}
		defer client.Close()
		h.saxo, h.account = client.Once(), client.Account.Key
		told.writtenTo = cmp.Or(asked.path, filepath.Join(folder, "history-"+began.Format("20060102T150405Z")+".jsonl.gz"))
		err = compressed(told.writtenTo, func(to *bufio.Writer) error {
			h.keep = func(line string) error {
				_, err := to.WriteString(log.Secrets.Redact(line) + "\n")
				return err
			}
			return h.look(ctx, &asked, told)
		})
		if told.questions > 0 {
			fmt.Fprintln(out, log.Secrets.Redact(told.report()))
		}
		return err
	})
}

// past is what History asks of Saxo. A saxo.Once is one.
type past interface {
	Charts(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error)
	Instruments(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error)
	InstrumentsDetails(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error)
	InfoPrices(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error)
}

// historian asks Saxo what History wants to know, a question at a time.
type historian struct {
	saxo past
	wata kept

	account, exchange string
	index, underlying string  // the index WATA trades, by its name and by Saxo's number
	least, most       float64 // the bids the trader buys at
	now               time.Time
	every             time.Duration               // from one question to the next
	closed            func(at time.Time) bool     // says whether the market is
	keep              func(line string) error     // in the file of every answer
	tell              func(form string, _ ...any) // how far it is

	rows          int       // how many instruments a search asks for, 0 until Saxo refused to give mostRows
	asked, silent int       // the questions, and how many of the last ones had no answer
	last          time.Time // when the last one left
}

// look asks everything, one part after the other. What ends it leaves in told what was found before.
func (h *historian) look(ctx context.Context, asked *lookback, told *findings) error {
	began := time.Now()
	defer func() { told.questions, told.took = h.asked, time.Since(began) }()
	told.turbos = pick(told.all)
	h.tell("Asking for the past prices of %d turbos, a question every %s s.", len(told.turbos), shortly(h.every.Seconds()))
	if err := h.charts(ctx, told); err != nil {
		return err
	}
	if told.priced() {
		h.tell("Comparing with what WATA recorded.")
		if err := h.compare(ctx, asked.days, told); err != nil {
			return err
		}
	}
	h.tell("Looking at what a search gives.")
	return h.search(ctx, asked.others, told)
}

// stopped is why nothing more is asked of Saxo.
type stopped struct{ why string }

func (s *stopped) Error() string { return s.why + " Nothing more was asked." }

// ask asks one question at its turn, and keeps its answer. A refusal is an answer too, in Saxo's words: refused is "" without
// one. An error ends the run: a limit of Saxo's that ran out, its login, the market that opens.
func (h *historian) ask(ctx context.Context, question func(context.Context, *pyjson.Object) (*pyjson.Object, error), query *pyjson.Object) (answer *pyjson.Object, refused string, err error) {
	if err := pause.For(ctx, time.Until(h.last.Add(h.every))); err != nil {
		return nil, "", err
	}
	h.last = time.Now()
	if !h.closed(h.last) {
		return nil, "", &stopped{"The market opens."}
	}
	h.asked++
	line := pyjson.Obj("at", pytime.ISOSeconds(h.last.UTC()), "query", query) // without the account's key, which goes to Saxo alone
	answer, err = question(ctx, query.Clone().Set("AccountKey", h.account))
	refusal, failure := (*saxo.Refusal)(nil), (*saxo.Failure)(nil)
	over := error(nil)
	switch {
	case err == nil:
		h.silent = 0
		for _, row := range answer.Objects("Data") {
			row.Delete("TradableOn") // the numbers of the accounts
		}
		line.Set("answer", pyjson.ObjectOrNull(answer))
	case errors.As(err, &refusal):
		h.silent, refused = 0, fmt.Sprintf("%d %s", refusal.Status, cmp.Or(refusal.Body, refusal.Reason))
		switch refusal.Status {
		case http.StatusTooManyRequests:
			over = &stopped{"Saxo refused a question because of its limits (429)."}
		case http.StatusUnauthorized:
			over = &stopped{"Saxo refused the login (401)."}
		}
	case errors.As(err, &failure):
		h.silent, refused = h.silent+1, err.Error()
		if h.silent == mostSilent {
			over = &stopped{fmt.Sprintf("Saxo left %d questions in a row without an answer.", mostSilent)}
		}
	default: // the login's, the end of ctx, or a question that is never asked
		return nil, "", err
	}
	if refused != "" {
		line.Set("refused", refused)
		refused = pytext.Head(strings.Join(strings.Fields(refused), " "), 200) // for a line of the report
	}
	return answer, refused, errors.Join(h.keep(string(pyjson.MustMarshal(line, pyjson.Style{}))), over)
}
