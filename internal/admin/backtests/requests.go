package backtests

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/calibration"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// MeasuredDays is how many of the last days WATA's own orders are measured over, unless others are named.
	MeasuredDays = 92
	mostExecuted = 366 // days, of the orders measured at once
)

// Recorded is what WATA's database holds for the runs, a *book.Book.
type Recorded interface {
	Balance(ctx context.Context) (float64, bool, error)
	Received(ctx context.Context, days book.Days) ([]*pyjson.Object, error)
	ClosedPositions(ctx context.Context, days book.Days) ([]*pyjson.Object, error)
	RaisedBy(ctx context.Context, rule string, days book.Days, most int) ([]*pyjson.Object, error)
	TurboDays(ctx context.Context, indice string, first, last pytime.Date) ([]book.TurboDay, error)
	Listened(ctx context.Context, first, last pytime.Date) (map[pytime.Date]int64, error)
	RecorderBars(ctx context.Context, instrument int64, first, last pytime.Date) (map[pytime.Date]int64, error)
	FeedBars(ctx context.Context, epic string, first, last pytime.Date) (map[pytime.Date]int64, error)
}

// Requests asks for runs with what the database holds for them, and says what there is to ask for. The service itself
// never reads the database.
type Requests struct {
	Runs   *Runs
	Book   Recorded
	Orders calibration.Database // that of WATA's own orders
	Prices *providers.History
	Zone   *time.Location // the trading timezone
}

// ruleID is how a signal rule is named.
var ruleID = regexp.MustCompile(`^[0-9a-f]{12}\n?$`)

var errNoRule = refuse.Invalidf("The signals a rule raised are named by the rule")

// Balance is the account's value at the last daily report, nil when the database cannot say it.
func (q *Requests) Balance(ctx context.Context) (*float64, error) {
	value, is, err := q.Book.Balance(ctx)
	switch {
	case postgres.Failed(err):
		return nil, nil
	case err != nil || !is:
		return nil, err
	}
	return &value, nil
}

// Ask asks for a run, or for a sweep, with what it needs read first: for the signals WATA received, those of its days and
// of a day on either side, and WATA's positions of the same days; for those a rule raised, the rule's; and for fills drawn
// from WATA's own orders, these.
func (q *Requests) Ask(ctx context.Context, body *pyjson.Object, by By) (*pyjson.Object, error) {
	given := Given{By: by}
	var err error
	switch source := body.In("source"); source.Get("kind") {
	case raisedSource:
		given.Signals, err = q.raised(ctx, source.In("rule").Get("id"), body)
	case journalSource:
		var first, last pytime.Date
		if first, last, err = askedDays(body); err == nil {
			given.Signals, given.Positions, err = q.received(ctx, first, last)
		}
	}
	if err != nil {
		return nil, err
	}
	if asksMeasured(body) {
		if given.Orders, err = q.MeasuredOrders(ctx); err != nil {
			return nil, err
		}
	}
	return q.Runs.Create(body, given)
}

func askedDays(body *pyjson.Object) (first, last pytime.Date, err error) {
	from, _ := body.Get("from").(string)
	to, _ := body.Get("to").(string)
	first, errFirst := pytime.ParseDate(from)
	last, errLast := pytime.ParseDate(to)
	if errFirst != nil || errLast != nil {
		return first, last, refuse.Invalidf("The period is two days, YYYY-MM-DD")
	}
	return first, last, nil
}

func (q *Requests) raised(ctx context.Context, rule any, body *pyjson.Object) ([]*pyjson.Object, error) {
	id, _ := rule.(string)
	if !ruleID.MatchString(id) {
		return nil, errNoRule
	}
	first, last, err := askedDays(body)
	if err != nil {
		return nil, err
	}
	rows, err := q.Book.RaisedBy(ctx, id, book.Days{From: &first, To: &last}, MostRaised)
	if err == nil && len(rows) >= MostRaised {
		return nil, refuse.NotPossiblef("The rule raised more than %s signals in that period: ask for a shorter one", pynum.GroupedInt(MostRaised))
	}
	return rows, err
}

// received are the signals WATA received around some days, and its positions of the same days: what it really did with those
// signals, for the run to be set beside it. Without the positions, the run goes on.
func (q *Requests) received(ctx context.Context, first, last pytime.Date) (signals, positions []*pyjson.Object, err error) {
	around := book.Days{From: new(first.Add(-1)), To: new(last.Add(1))}
	if signals, err = q.Book.Received(ctx, around); err != nil {
		return nil, nil, err
	}
	if positions, err = q.Book.ClosedPositions(ctx, around); postgres.Failed(err) {
		return signals, nil, nil
	}
	return signals, positions, err
}

// Again reads what a finished run needs to be asked again over other days: the signals WATA received and its positions, for
// a replay of them, or those the rule raised, whose days may then begin later; nothing for a script's, which is run again.
// zone is the trading one as config.json says it now.
func (q *Requests) Again(ctx context.Context, template string, first, last pytime.Date, zone *time.Location) (*Again, error) {
	request, err := q.Runs.RequestOf(template)
	if err != nil {
		return nil, err
	}
	again := &Again{First: first, Last: last}
	switch source := request.In("source"); source.Get("kind") {
	case journalSource:
		again.Signals, again.Positions, err = q.received(ctx, first, last)
	case raisedSource:
		rule := source.In("rule")
		id := rule.Text("id")
		name, _ := orElse(rule.Get("name"), id).(string)
		again.First, again.Signals, err = q.NewestRaised(ctx, id, name, first, last, zone)
	}
	return again, err
}

// asksMeasured says whether a request may fill orders by drawing from WATA's own.
func asksMeasured(body *pyjson.Object) bool {
	return body.In("changes").Get("execution") == settings.Measured || triesMeasured(body)
}

// NewestRaised are the signals that a rule raised over some days, for a run that is kept up to date. There may be more of
// them than a run takes: its days then begin at the first whole one of the newest. It gives the first of its days.
func (q *Requests) NewestRaised(ctx context.Context, rule, name string, first, last pytime.Date, zone *time.Location) (pytime.Date, []*pyjson.Object, error) {
	rows, err := q.Book.RaisedBy(ctx, rule, book.Days{From: &first, To: &last}, MostRaised)
	if err != nil || len(rows) < MostRaised {
		return first, rows, err
	}
	cut, _ := dayOf(zone, rows[0], "raised_at")
	if first = cut.Add(1); first.After(last) {
		return first, nil, refuse.Invalidf("%s raised more than %s signals in a day", pytext.Repr(name), pynum.GroupedInt(MostRaised))
	}
	return first, slices.DeleteFunc(rows, func(row *pyjson.Object) bool {
		day, _ := dayOf(zone, row, "raised_at")
		return day.Before(first)
	}), nil
}

// dayOf is the day, in a zone, of the first of these columns that holds a moment.
func dayOf(zone *time.Location, row *pyjson.Object, columns ...string) (day pytime.Date, is bool) {
	for _, column := range columns {
		if at, is := row.Get(column).(time.Time); is {
			return pytime.DateOf(at.In(zone)), true
		}
	}
	return day, false
}

// MeasuredOrders are WATA's own orders of the last days, which a run on measured fills draws its own from: none of them
// while the database is down.
func (q *Requests) MeasuredOrders(ctx context.Context) (*Orders, error) {
	live, err := q.Runs.Live(nil)
	if err != nil {
		return nil, err
	}
	zone, err := pytime.Zone(live.Timezone)
	if err != nil {
		return nil, err
	}
	last := pytime.DateOf(q.Runs.Now().In(zone))
	first := last.Add(1 - MeasuredDays)
	rows, err := q.executed(ctx, first, last, zone)
	if postgres.Failed(err) {
		rows, err = &calibration.Rows{}, nil
	}
	if err != nil {
		return nil, err
	}
	return &Orders{From: first, To: last, Samples: rows.Samples()}, nil
}

func (q *Requests) executed(ctx context.Context, first, last pytime.Date, zone *time.Location) (*calibration.Rows, error) {
	return calibration.Read(ctx, q.Orders, first.Localize(0, 0, 0, zone), last.Add(1).Localize(0, 0, 0, zone))
}

// Execution is what WATA's own orders took and cost over some days, the last MeasuredDays unless they are named, and the
// values that a run would take from them.
func (q *Requests) Execution(ctx context.Context, from, to *pytime.Date) (*pyjson.Object, error) {
	last := pytime.DateOf(q.Runs.Now().In(q.Zone))
	if to != nil {
		last = *to
	}
	first := last.Add(1 - MeasuredDays)
	if from != nil {
		first = *from
	}
	if last.Before(first) || last.Sub(first) >= mostExecuted {
		return nil, refuse.Invalidf("A period of a year at most")
	}
	rows, err := q.executed(ctx, first, last, q.Zone)
	if err != nil {
		return nil, err
	}
	return merged(pyjson.Obj("from", first.String(), "to", last.String()), rows.Measure(q.Zone)), nil
}

// Period is some days that a run may be asked for over, and what it would be made of.
type Period struct {
	First, Last pytime.Date
	Indice      string // whose turbos it trades
	Asset       string // the one its script runs on, as capital/US100; "" for none
	Source      string // where its signals come from: "journal" for those WATA received, "ta_signals" for those Rule raised
	Rule        string
}

// covered is what was recorded on a day.
type covered struct {
	day         pytime.Date
	long, short int64
	first, last time.Time // of the turbos' bars
	listened    int64     // ten seconds
	bars        *int64    // of the asset
	signals     *int64    // of an entry
}

func (c *covered) object() *pyjson.Object {
	return pyjson.Obj(
		"day", c.day.String(), "turbos", pyjson.Obj("long", c.long, "short", c.short),
		"first", zuluOrNull(c.first), "last", zuluOrNull(c.last), "recorded_minutes", c.listened*10/60,
		"asset_bars", pyjson.OrNull(c.bars), "signals", pyjson.OrNull(c.signals),
	)
}

func zuluOrNull(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format(pytime.Zulu)
}

// Coverage says what was recorded on each day of a period: the turbos of the indice, by direction, and the hours of their
// bars, how long the recorder listened, the bars of the asset, the signals. While the database is down, it says so, and
// what it could read.
func (q *Requests) Coverage(ctx context.Context, asked Period) (*pyjson.Object, error) {
	if asked.Last.Before(asked.First) || asked.Last.Sub(asked.First) >= q.Runs.Longest {
		return nil, refuse.Invalidf("A period of %d days at most", q.Runs.Longest)
	}
	days := make([]*covered, asked.Last.Sub(asked.First)+1)
	for i := range days {
		days[i] = &covered{day: asked.First.Add(i)}
	}
	// Each reading is made while the database answers.
	database := true
	for _, read := range []func() error{
		func() error { return q.coverTurbos(ctx, &asked, days) },
		func() error { return q.coverAsset(ctx, &asked, days, database) },
		func() error { return q.coverSignals(ctx, &asked, days, database) },
	} {
		if err := read(); postgres.Failed(err) {
			database = false
		} else if err != nil {
			return nil, err
		}
	}
	all := make([]any, len(days))
	for i, day := range days {
		all[i] = day.object()
	}
	return pyjson.Obj("days", all, "database", database, "timezone", q.Zone.String()), nil
}

func (q *Requests) coverTurbos(ctx context.Context, asked *Period, days []*covered) error {
	turbos, err := q.Book.TurboDays(ctx, asked.Indice, asked.First, asked.Last)
	if err != nil {
		return err
	}
	for _, some := range turbos {
		day := days[some.Day.Sub(asked.First)]
		if some.Direction == "long" {
			day.long = some.Turbos
		} else {
			day.short = some.Turbos
		}
		if day.first.IsZero() || some.First.Before(day.first) {
			day.first = some.First
		}
		if some.Last.After(day.last) {
			day.last = some.Last
		}
	}
	listened, err := q.Book.Listened(ctx, asked.First, asked.Last)
	for _, day := range days {
		day.listened = listened[day.day]
	}
	return err
}

func (q *Requests) coverAsset(ctx context.Context, asked *Period, days []*covered, database bool) error {
	provider, key, _ := strings.Cut(asked.Asset, "/")
	named, known := assetKeys[provider]
	switch {
	case asked.Asset == "":
		return nil
	case !known:
		return refuse.Invalidf("The asset is capital/<epic>, dukascopy/<label> or saxo/<id>")
	case provider != pine.Dukascopy && !database:
		return nil
	case !named.key.MatchString(key):
		return refuse.Invalidf(named.none, pytext.Repr(key))
	}
	var bars map[pytime.Date]int64
	var err error
	switch provider {
	case pine.Dukascopy: // a file for each day fetched
		bars = map[pytime.Date]int64{}
		for _, day := range q.Prices.Days(key) {
			bars[day] = 1
		}
	case pine.Saxo:
		instrument, _ := strconv.ParseInt(strings.TrimSpace(key), 10, 64) // ten digits at most
		bars, err = q.Book.RecorderBars(ctx, instrument, asked.First, asked.Last)
	case pine.Capital:
		bars, err = q.Book.FeedBars(ctx, key, asked.First, asked.Last)
	}
	if err != nil {
		return err
	}
	for _, day := range days {
		day.bars = new(bars[day.day])
	}
	return nil
}

// coverSignals counts the signals of an entry.
func (q *Requests) coverSignals(ctx context.Context, asked *Period, days []*covered, database bool) error {
	if !database {
		return nil
	}
	var rows []*pyjson.Object
	var err error
	over, dated := book.Days{From: &asked.First, To: &asked.Last}, []string{"raised_at"}
	switch {
	case asked.Source == journalSource:
		dated = []string{"received_timestamp", "decided_at"}
		rows, err = q.Book.Received(ctx, over)
		rows = slices.DeleteFunc(rows, func(row *pyjson.Object) bool { return row.Get("indice") != asked.Indice })
	case asked.Source == raisedSource && asked.Rule != "":
		if !ruleID.MatchString(asked.Rule) {
			return errNoRule
		}
		rows, err = q.Book.RaisedBy(ctx, asked.Rule, over, MostRaised)
	default:
		return nil
	}
	for _, day := range days {
		day.signals = new(int64)
	}
	for _, row := range rows {
		on, is := dayOf(q.Zone, row, dated...)
		if place := on.Sub(asked.First); is && entersOn(row) && place >= 0 && place < len(days) {
			*days[place].signals++
		}
	}
	return err
}
