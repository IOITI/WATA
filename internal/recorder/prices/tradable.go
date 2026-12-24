package prices

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
)

const (
	tradableUsage = `usage: wataprices tradable [-h] [--uic UIC] [--minutes MINUTES]
                           [--refresh-ms REFRESH_MS] [--amount AMOUNT]
                           [--out OUT]
`
	tradableHelp = `
Ask Saxo which orders it takes on the turbos, and how its tradable price moves
beside the InfoPrice WATA reads. Nothing is ordered.

options:
  -h, --help            show this help message and exit
  --uic UIC             a turbo's UIC, repeated for several (default: the two
                        the trader would buy first, each way)
  --minutes MINUTES     how long to listen to both prices (default 10, at most
                        30; 0 for the orders alone)
  --refresh-ms REFRESH_MS
                        refresh rate asked for the tradable price (default
                        100)
  --amount AMOUNT       the order size the tradable price is asked for
                        (default: Saxo's)
  --out OUT             the file of every message (default:
                        var/lib/price_export/tradable-<moment>.jsonl.gz)
`
)

const (
	mostMinutes = 30
	// roundTrips is how many small requests say how far Saxo's gateway is.
	roundTrips = 10
)

// comparison is what Tradable is asked for.
type comparison struct {
	uics    []int   // the turbos, those the trader would buy first when none is named
	minutes float64 // 0 for the orders alone
	refresh int     // asked for the tradable price, in milliseconds
	amount  *float64
	path    string
}

func (c *comparison) form() form {
	return form{
		program: "wataprices tradable", usage: tradableUsage, help: tradableHelp,
		options: []option{
			aWhole("--uic", func(uic int) { c.uics = append(c.uics, uic) }), aNumber("--minutes", func(minutes float64) { c.minutes = minutes }),
			aWhole("--refresh-ms", func(refresh int) { c.refresh = refresh }), aNumber("--amount", func(amount float64) { c.amount = &amount }),
			aText("--out", &c.path),
		},
	}
}

func (c *comparison) check() error {
	switch {
	case !(0 <= c.minutes && c.minutes <= mostMinutes):
		return fmt.Errorf("--minutes must be between 0 and %d", mostMinutes)
	case c.refresh < 0:
		return errors.New("--refresh-ms cannot be negative")
	}
	return nil
}

// Tradable says what Saxo answers about the turbos WATA buys: which orders it takes on them, and how its price for trading
// moves beside the InfoPrice that WATA reads. Nothing is ordered.
//
//	                                  the turbos the trader would buy first, each way
//	--uic 61025835 --minutes 10
//
// WATA sizes its entries and judges its exits on InfoPrices, which Saxo calls "not tradable" and which change about every
// half minute for these turbos. Whether the tradable price changes sooner, and how long an order may stand at Saxo
// (ImmediateOrCancel, FillOrKill...), decide what can be done about what a fast market costs. It asks Saxo, once, for the
// level of the session, which it never changes; for ten small requests, to say how far its gateway is; for the details of
// each turbo; and, for so many minutes, for the two prices of each, over a stream of its own: how often each changes, how far
// apart they stand, and which moves first. It shares the services' session at Saxo.
func Tradable(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	asked := comparison{minutes: 10, refresh: 100}
	if code, ends := asked.form().read(arguments, asked.check, out, wrong); ends {
		return code
	}
	return run(ctx, logging.OnTerminal(wrong, "%(levelname)s %(name)s: %(message)s"), wrong, func(ctx context.Context, c *config.Config, log *logging.Log) error {
		db, err := postgres.Occasional(c, log.Logger)
		if err != nil {
			return err
		}
		defer db.Close()
		reader := program.Credentials(role, db, c, log)
		credentials, err := reader.Read(ctx) // the application it logs in as, which a renewal of the login needs
		if err != nil {
			return fmt.Errorf("PostgreSQL could not be read for the recorder's credentials (%s): try again.", postgres.Kind(err)) //nolint:staticcheck // a sentence
		}
		now := pytime.Now()
		if asked.minutes != 0 && outsideHours(now) {
			fmt.Fprintln(wrong, "Saxo quotes the turbos from 08:00 to 22:00 in Paris on weekdays: outside them, both prices stand still.")
		}
		client, err := enter(ctx, reader, credentials, db, log)
		if err != nil {
			return err
		}
		defer client.Close()
		p := &probe{
			environment: client.Environment().Name,
			saxo:        client, search: finder.New(c, client, client.Account, log.Logger), account: client.Account.Key,
			exchange:    c.Text("trade.config.turbo_preference.exchange_id", ""),
			indices:     c.Rule("allowed_indices").In("indice_ids"),
			infoRefresh: c.Whole("trade.config.general.streaming.refresh_rate_ms", 1000),
			connect: func(ctx context.Context, token, contextID string) (connection, error) {
				return stream.Dial(ctx, client.Environment(), token, contextID, nil)
			},
		}
		told, err := p.ask(ctx, &asked)
		if err != nil {
			return err
		}
		for i, note := range told.notes { // a refusal may say what was asked, and the account's key with it
			told.notes[i] = log.Secrets.Redact(note)
		}
		if len(told.quotes) > 0 {
			path := cmp.Or(asked.path, filepath.Join(folder, "tradable-"+now.Format("20060102T150405Z")+".jsonl.gz"))
			if err := compressed(path, told.write); err != nil {
				return err
			}
			told.writtenTo = path
		}
		fmt.Fprintln(out, log.Secrets.Redact(told.report()))
		return nil
	})
}

// outsideHours says whether Saxo quotes no turbo at a moment: it does from 08:00 to 22:00 in Paris, on weekdays.
func outsideHours(now time.Time) bool {
	paris := now.In(pytime.MustZone("Europe/Paris"))
	return paris.Weekday() == time.Saturday || paris.Weekday() == time.Sunday || paris.Hour() < 8 || paris.Hour() >= 22
}

// gateway is what Tradable asks of Saxo. A *saxo.Client is one.
type gateway interface {
	Session(ctx context.Context) (saxo.Session, error)
	Trips(ctx context.Context, n int) ([]saxo.Trip, error)
	InstrumentsDetails(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error)
	Subscribe(ctx context.Context, feed saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error)
	Unsubscribe(ctx context.Context, feed saxo.Feed, contextID, reference string) error
	Token(ctx context.Context) (token string, renewed bool, err error)
	Authorise(ctx context.Context, contextID, token string) error
}

// searcher is the trader's search for the turbos to buy. A *finder.Finder is one.
type searcher interface {
	Candidates(ctx context.Context, s finder.Search) (*finder.Candidates, error)
	InBand(bid float64) bool
}

// probe asks Saxo what Tradable wants to know.
type probe struct {
	environment string
	saxo        gateway
	search      searcher
	connect     func(ctx context.Context, token, contextID string) (connection, error)
	account     string
	exchange    string
	indices     *pyjson.Object // those the trader takes, by their names, each with Saxo's number
	infoRefresh int            // how often the services ask for the InfoPrices, in milliseconds

	notes []string
}

// note keeps something the report ends with.
func (p *probe) note(form string, values ...any) {
	p.notes = append(p.notes, fmt.Sprintf(form, values...))
}

// ask asks everything, one after the other.
func (p *probe) ask(ctx context.Context, asked *comparison) (*answers, error) {
	told := &answers{began: pytime.Now(), environment: p.environment}
	var err error
	if told.session, err = p.saxo.Session(ctx); err != nil {
		return nil, err
	}
	trips, err := p.saxo.Trips(ctx, roundTrips)
	switch {
	case err == nil:
		told.trips = distanceOf(trips)
	case ctx.Err() != nil:
		return nil, err
	default:
		p.note("The round trip could not be measured: %s", words(err))
	}
	if len(asked.uics) > 0 {
		told.turbos, err = p.named(ctx, asked.uics)
	} else {
		told.turbos, err = p.first(ctx)
	}
	if err != nil {
		return nil, err
	}
	if len(told.turbos) > 0 && asked.minutes > 0 {
		random := [6]byte{}
		_, _ = rand.Read(random[:]) // it never fails
		l := &listener{
			saxo: p.saxo, connect: p.connect, account: p.account, turbos: told.turbos, contextID: fmt.Sprintf("probe-%x", random),
			infoRefresh: p.infoRefresh, tradableRefresh: asked.refresh, amount: asked.amount,
		}
		if told.seconds, err = l.listen(ctx, asked.minutes*60); err != nil {
			return nil, err
		}
		told.heartbeats, told.quotes, told.figures = l.heartbeats, l.quotes, map[int]*figures{}
		p.notes = append(p.notes, l.notes...)
		for _, one := range told.turbos {
			told.figures[one.uic] = figuresOf(l.quotes, one.uic, told.seconds)
		}
	}
	told.notes = p.notes
	return told, nil
}

// distance is how long Saxo's gateway takes to answer small requests made one after the other on a connection of their own,
// in seconds: the first opens it.
type distance struct {
	first    float64
	then     *spread
	versions []string // of HTTP
	statuses []int
}

func distanceOf(trips []saxo.Trip) *distance {
	d := &distance{}
	var then []float64
	for i, trip := range trips {
		if i == 0 {
			d.first = pynum.Round(trip.Took.Seconds(), 4)
		} else {
			then = append(then, trip.Took.Seconds())
		}
		d.versions, d.statuses = append(d.versions, trip.Version), append(d.statuses, trip.Status)
	}
	d.then, d.versions, d.statuses = spreadOf(then, 4), eachOnce(d.versions), eachOnce(d.statuses)
	return d
}

// answers are what a run found out.
type answers struct {
	began       time.Time
	environment string
	session     saxo.Session
	trips       *distance // nil when it could not be measured
	turbos      []*turbo
	// What the two prices came to, when they were listened to: figures, by the turbos' numbers, is nil otherwise.
	seconds    float64
	heartbeats int
	quotes     []quote
	figures    map[int]*figures
	notes      []string
	writtenTo  string // the file of every quote
}

// write writes the run as lines of JSON: what was found first, then every quote.
func (a *answers) write(to *bufio.Writer) error {
	line := append(pyjson.MustMarshal(a.object(), pyjson.Style{}), '\n')
	if _, err := to.Write(line); err != nil {
		return err
	}
	for _, q := range a.quotes {
		line = append(pyjson.MustMarshal(q.object(), pyjson.Style{}), '\n')
		if _, err := to.Write(line); err != nil {
			return err
		}
	}
	return nil
}

func (a *answers) object() *pyjson.Object {
	o := pyjson.Obj(
		"kind", "probe", "started_at", pytime.ISOSeconds(a.began), "environment", a.environment,
		"session", pyjson.Obj("trade_level", orNull(a.session.TradeLevel), "data_level", orNull(a.session.DataLevel)),
	)
	if t := a.trips; t != nil {
		o.Set("round_trip", pyjson.Obj("first_seconds", t.first, "then", t.then.object(), "http_versions", t.versions, "statuses", t.statuses))
	}
	turbos := make([]*pyjson.Object, len(a.turbos))
	for i, one := range a.turbos {
		turbos[i] = one.object()
	}
	o.Set("turbos", turbos)
	if a.figures != nil {
		byTurbo := pyjson.Obj()
		for _, one := range a.turbos {
			byTurbo.Set(fmt.Sprint(one.uic), a.figures[one.uic].object())
		}
		o.Set("seconds", a.seconds).Set("heartbeats", a.heartbeats).Set("figures", byTurbo)
	}
	return o.Set("notes", slices.Concat([]string{}, a.notes))
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}
