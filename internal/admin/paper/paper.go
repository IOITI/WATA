// Package paper trades each finished day on paper: the signals that every rule in shadow or live raised that day, and those
// WATA received, each by a run of one day, as WATA would have traded them.
//
// They say whether a rule does live what its backtest said it would: Edge Watch judges them, trade by trade, against the run
// that the operator chose as the rule's reference. A live rule's day starts from the account's value of that morning, for
// the same refusals for funds as WATA's; its days are caught up from the one it went live on, and kept while it is live,
// since its real days are set beside them. A rule that is off keeps its days as they were made.
//
// Each also has its report: one run of all its days since it began, the account carried from one to the next, made again
// after each finished day.
//
// Runs are asked for only while the market is closed, and those made again only while no other waits.
package paper

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/downloads"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	every = 15 * time.Minute
	// caughtUp is how many days back a day not traded on paper yet is asked for.
	caughtUp = 5
	// keptDays is how long the days are kept, a live rule's as long as it is live.
	keptDays = 60
	// madeAgain is how many days made with older code are made again at a time.
	madeAgain = caughtUp
)

// Book is what WATA's database says of its account, of its trades and of the signals the rules raised: a *book.Book.
type Book interface {
	Balance(ctx context.Context) (float64, bool, error)
	BalanceBefore(ctx context.Context, day pytime.Date) (float64, bool, error)
	Performance(ctx context.Context, days book.Days) (*book.Performance, error)
	RaisedBy(ctx context.Context, rule string, days book.Days, most int) ([]*pyjson.Object, error)
}

// Trading asks for the days on paper and for their reports.
type Trading struct {
	Runs     *backtests.Runs
	Requests *backtests.Requests
	Book     Book
	Rules    *pine.Rules
	// Config is config.json as it is now: the trading hours may have been edited.
	Config func() (*pyjson.Object, error)
	Log    *slog.Logger

	mu sync.Mutex
	// asking are the owners whose report is being asked for, its signals read meanwhile: never twice at once.
	asking map[string]bool
}

// Keep catches up every quarter of an hour, until ctx is done.
func (t *Trading) Keep(ctx context.Context) {
	t.Runs.Recover()
	for ctx.Err() == nil {
		if _, err := t.CatchUp(ctx); err != nil && ctx.Err() == nil {
			t.Log.Warn("Paper trading of the signal rules could not catch up: " + err.Error())
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

// CatchUp asks for what is due while the market is closed: the days, then the reports, then the days made with older code
// again. It says how many runs were asked for.
func (t *Trading) CatchUp(ctx context.Context) (asked int, err error) {
	config, err := t.Config()
	if err != nil || downloads.MarketOpen(config, t.Runs.Now()) {
		return 0, err
	}
	today, zone, err := t.today()
	if err != nil {
		return 0, err
	}
	for _, step := range [...]func(context.Context, pytime.Date, *time.Location) (int, error){t.received, t.raised, t.reports} {
		more, err := step(ctx, today, zone)
		asked += more
		if err != nil {
			return asked, err
		}
	}
	// What was just asked for waits, or did a moment ago: the days made with older code are left to the next time.
	if _, waiting := t.Runs.Line(); asked > 0 || len(waiting) > 0 {
		return asked, nil
	}
	return t.makeAgain(ctx, zone)
}

// today is the day it is in the trading zone, and that zone.
func (t *Trading) today() (pytime.Date, *time.Location, error) {
	config, err := t.Config()
	if err != nil {
		return pytime.Date{}, nil, err
	}
	zone, err := downloads.TradingZone(config)
	if err != nil {
		return pytime.Date{}, nil, err
	}
	return pytime.DateOf(t.Runs.Now().In(zone)), zone, nil
}

// waits says in the log that what was asked for is left to the next time, when that is why it was refused.
func (t *Trading) waits(what string, err error) bool {
	if !refuse.Is(err, refuse.NotPossible) {
		return false
	}
	t.Log.Info(what + ": " + err.Error())
	return true
}

// ── the days of the signals WATA received ──

func (t *Trading) received(ctx context.Context, today pytime.Date, _ *time.Location) (asked int, err error) {
	done := t.Runs.PaperIndex().In(backtests.LivePaper)
	for back := caughtUp; back > 0; back-- {
		day := today.Add(-back)
		if day.Weekend() || done.Has(day.String()) {
			continue
		}
		made, err := t.receivedOn(ctx, day)
		if t.waits("Paper trading of the signals received waits", err) {
			break
		}
		if err != nil {
			return asked, err
		}
		if made {
			asked++
		}
	}
	return asked, nil
}

// receivedOn has a day of the signals WATA received traded on paper: false for a day without an entry signal, kept as such.
func (t *Trading) receivedOn(ctx context.Context, day pytime.Date) (bool, error) {
	body, err := t.replay(ctx, day, day, false)
	if err != nil || body == nil {
		return false, err
	}
	_, err = t.Requests.Ask(ctx, body, backtests.By{})
	if refuse.Is(err, refuse.NotPossible) && err.Error() == backtests.NoEntrySignal {
		return false, t.Runs.MarkNoEntry(day)
	}
	return err == nil, err
}

// replay is a run of the signals WATA received under the live settings, a day of them or their report: nil when WATA takes
// no index.
func (t *Trading) replay(ctx context.Context, first, last pytime.Date, report bool) (*pyjson.Object, error) {
	live, err := t.Runs.Live(nil)
	if err != nil || len(live.Indices) == 0 {
		return nil, err
	}
	indice := live.Indices[0]
	orders, err := t.Requests.MeasuredOrders(ctx)
	if err != nil {
		return nil, err
	}
	config, err := t.Config()
	if err != nil {
		return nil, err
	}
	changes := &pyjson.Object{}
	_, atFill := orders.Samples[simulated.BuyNext]
	if len(orders.Samples.Missing(atFill)) == 0 {
		changes.Set("execution", settings.Measured) // WATA's own fills, once enough orders were measured
	}
	return pyjson.Obj(
		"from", first.String(), "to", last.String(), "indice", indice, "name", "Paper: the signals received, "+since(first, report), "tags", []any{"paper"},
		"source", pyjson.Obj("kind", "journal"),
		"chart", pyjson.Obj("asset", IndexAsset(config, indice), "side", "bid", "bars", pyjson.Obj("type", "time", "timeframe", "1")),
		"changes", changes, "baseline", noBaseline(), "paper", paperOf(backtests.LivePaper, first, report),
	), nil
}

// ── the days of the rules ──

func (t *Trading) raised(ctx context.Context, today pytime.Date, zone *time.Location) (asked int, err error) {
	due, err := t.due(today, zone)
	if err != nil {
		return 0, err
	}
	for _, one := range due {
		err := t.raisedOn(ctx, one.rule, one.day, zone)
		if t.waits("Paper trading waits", err) {
			break
		}
		if refuse.Is(err, refuse.Invalid) {
			// One the backtests cannot trade, of an index the trader does not take: the others go on.
			t.Log.Warn(pytext.Repr(one.rule.Name) + " cannot be traded on paper: " + err.Error())
			continue
		}
		if err != nil {
			return asked, err
		}
		asked++
	}
	return asked, nil
}

// raisedOn has a day of a rule's signals traded on paper.
func (t *Trading) raisedOn(ctx context.Context, rule *pine.Rule, day pytime.Date, zone *time.Location) error {
	rows, err := t.Book.RaisedBy(ctx, rule.ID, book.Days{From: &day, To: &day}, backtests.MostRaised)
	if err != nil {
		return err
	}
	capital, err := t.capital(ctx, rule, day, zone)
	if err != nil {
		return err
	}
	_, err = t.Runs.Create(bodyOf(rule, day, day, false, capital), backtests.Given{Signals: rows, Capital: capital})
	return err
}

// ruleDay is a day of a rule to trade on paper.
type ruleDay struct {
	rule *pine.Rule
	day  pytime.Date
}

// due are the finished days of the rules not traded on paper yet: the last few of each since it was made, and those since
// it went live, as far as days are kept.
func (t *Trading) due(today pytime.Date, zone *time.Location) ([]ruleDay, error) {
	rules, err := t.traded()
	if err != nil {
		return nil, err
	}
	index := t.Runs.PaperIndex()
	var found []ruleDay
	for _, rule := range rules {
		made, err := dayOf(rule.CreatedAt, zone)
		if err != nil {
			return nil, err
		}
		since, err := liveSince(rule, zone)
		if err != nil {
			return nil, err
		}
		back := caughtUp
		if since != nil {
			back = max(back, min(keptDays, today.Sub(*since)))
		}
		done := index.In(rule.ID)
		for ; back > 0; back-- {
			day := today.Add(-back)
			if !day.Weekend() && (made == nil || !day.Before(*made)) && !done.Has(day.String()) {
				found = append(found, ruleDay{rule, day})
			}
		}
	}
	return found, nil
}

// traded are the rules whose days are traded on paper: those in shadow and live.
func (t *Trading) traded() ([]*pine.Rule, error) {
	loaded, err := t.Rules.Load()
	if err != nil {
		return nil, err
	}
	var found []*pine.Rule
	for i := range loaded.Rules {
		if rule := &loaded.Rules[i]; onPaper(rule) {
			found = append(found, rule)
		}
	}
	return found, nil
}

func onPaper(rule *pine.Rule) bool { return rule.Mode == pine.Shadow || rule.Mode == pine.Live }

// dayOf is the day that a moment of a rule falls on in a zone, nil when it says none.
func dayOf(moment string, zone *time.Location) (*pytime.Date, error) {
	if moment == "" {
		return nil, nil
	}
	at, _, err := pytime.Parse(moment)
	if err != nil {
		return nil, err
	}
	return new(pytime.DateOf(at.In(zone))), nil
}

// liveSince is the day a live rule went live, nil for one that is not.
func liveSince(rule *pine.Rule, zone *time.Location) (*pytime.Date, error) {
	switch {
	case rule.Mode != pine.Live:
		return nil, nil
	case rule.ModeChangedAt != "":
		return dayOf(rule.ModeChangedAt, zone)
	}
	return dayOf(rule.CreatedAt, zone)
}

// capital is the account that a day of a rule on paper starts from: WATA's own that morning, for a day it was live on, by
// the daily report before it or else the last one; nil, the backtests' own, for a day in shadow.
func (t *Trading) capital(ctx context.Context, rule *pine.Rule, day pytime.Date, zone *time.Location) (*float64, error) {
	since, err := liveSince(rule, zone)
	if err != nil || since == nil || day.Before(*since) {
		return nil, err
	}
	value, is, err := t.Book.BalanceBefore(ctx, day)
	if err == nil && !is {
		value, is, err = t.Book.Balance(ctx)
	}
	switch {
	case postgres.Failed(err):
		return nil, nil
	case err != nil || !is || value <= 0:
		return nil, err
	}
	return new(pynum.Round(value, 2)), nil
}

// ── what a run is asked with ──

// bodyOf asks for a run of the signals a rule raised, a day of them or its report. capital is the account it starts from,
// said in its name; nil for the backtests' own.
func bodyOf(rule *pine.Rule, first, last pytime.Date, report bool, capital *float64) *pyjson.Object {
	name := fmt.Sprintf("Paper: %s, %s", rule.Name, since(first, report))
	if capital != nil {
		name += fmt.Sprintf(", from the account's %s €", pynum.Grouped(*capital, 2))
	}
	side := any("bid")
	if rule.Kept.Has("side") {
		side = rule.Kept.Get("side")
	}
	return pyjson.Obj(
		"from", first.String(), "to", last.String(), "indice", rule.Indice, "name", pytext.Head(name, backtests.LongestName), "tags", []any{"paper"},
		"source", pyjson.Obj("kind", "ta_signals", "rule", pyjson.Obj("id", rule.ID, "name", rule.Name)),
		"chart", pyjson.Obj("asset", rule.Kept.Get("asset"), "side", side, "bars", rule.Kept.Get("bars")),
		"baseline", noBaseline(), "paper", paperOf(rule.ID, first, report),
	)
}

func since(first pytime.Date, report bool) string {
	if report {
		return "since " + first.String()
	}
	return first.String()
}

// noBaseline leaves the entries at random out: these runs are made every night.
func noBaseline() *pyjson.Object { return pyjson.Obj("repetitions", 0, "seed", 1) }

func paperOf(owner string, first pytime.Date, report bool) *pyjson.Object {
	if report {
		return pyjson.Obj("rule", owner, "report", true)
	}
	return pyjson.Obj("rule", owner, "day", first.String())
}

// ── the days made with older code ──

// makeAgain has the days made with other backtest code than the server's made again, the newest first and a few at a time.
// Only the code: a day keeps the settings of its night, which the real day of the signals WATA received was traded under.
func (t *Trading) makeAgain(ctx context.Context, zone *time.Location) (asked int, err error) {
	rules, err := t.traded()
	if err != nil {
		return 0, err
	}
	byID := map[string]*pine.Rule{}
	for _, rule := range rules {
		byID[rule.ID] = rule
	}
	for _, stale := range t.Runs.StalePaperDays() {
		rule := byID[stale.Owner]
		if rule == nil && stale.Owner != backtests.LivePaper {
			continue // off: its days stay as they were made
		}
		if asked >= madeAgain {
			break
		}
		day, err := pytime.ParseDate(stale.Day)
		if err != nil {
			return asked, err
		}
		made, named := true, "the signals received"
		if rule == nil {
			made, err = t.receivedOn(ctx, day)
		} else {
			named = pytext.Repr(rule.Name)
			err = t.raisedOn(ctx, rule, day, zone)
		}
		if t.waits("Paper days made with older code wait", err) {
			break
		}
		if refuse.Is(err, refuse.Invalid) {
			t.Log.Warn(fmt.Sprintf("The day on paper of %s of %s cannot be made again: %s", day, named, err))
			continue
		}
		if err != nil {
			return asked, err
		}
		if made {
			asked++
		}
		// Another run stands for the day, or no entry signal does any more: the one before goes.
		if t.Runs.PaperIndex().In(stale.Owner).Get(stale.Day) == stale.Run {
			continue
		}
		if err := t.Runs.Delete(stale.Run); err != nil && !refuse.Is(err, refuse.NotFound) && !refuse.Is(err, refuse.NotPossible) {
			return asked, err
		}
	}
	return asked, nil
}
