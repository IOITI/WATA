// Package nightly makes a backtest configuration again after each trading day, once the operator switched it on.
//
// A configuration is every run whose result is decided by the same things but its days. Once the market is closed, its
// newest finished run is asked again over its days stretched to the one just over: from the day the operator chose, a year
// of them at most, then the first moves on. Its settings, script and libraries stay as that run resolved them, whatever
// config.json and the scripts say now: that is the configuration. The signals WATA received, or those a rule raised, are
// read again for the new days.
//
// Once the new run is done, the nightly runs before it are let go, but for those something rests on: a favourite, a
// reference that Edge Watch judges against, the run that another was made from, one the AI agent gave a verdict on. A run
// made by hand is never let go. What each nightly run said stays in the configuration's history.
//
// One nightly run is asked for at a time, and only while no run of the operator waits.
package nightly

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/configurations"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	every      = 5 * time.Minute
	sayWithin  = 5 * time.Second
	saidError  = 200 // characters of what failed, on Telegram
	runsInARow = 8   // of a configuration, where they are listed
)

// Options are what the nightly runs are asked with.
type Options struct {
	Runs     *backtests.Runs
	Requests *backtests.Requests
	// Config is config.json as it is now: the trading hours may have been edited.
	Config func() (*pyjson.Object, error)
	Log    *slog.Logger
	// Say says something on Telegram; nil without it.
	Say func(ctx context.Context, text string) error
	// Judged gives the runs that the AI agent gave a verdict on, which are kept; nil without it.
	Judged func() ([]string, error)
}

// Backtests are the configurations, and those of them that are made again each evening.
type Backtests struct {
	Options

	woken chan struct{}
	// settling is held while what ended is settled, and from a run asked for until its ask is kept: the run may end
	// meanwhile.
	settling sync.Mutex
	telling  sync.WaitGroup

	mu sync.Mutex
	// asking are the configurations whose nightly run is being asked for, its signals read meanwhile: never twice at once.
	asking map[string]bool
}

// New makes them. It is called before the runs' own work begins, whose ends it follows.
func New(options Options) *Backtests {
	b := &Backtests{Options: options, woken: make(chan struct{}, 1), asking: map[string]bool{}}
	b.Runs.OnFinished(func(_ string, _ backtests.State, request *pyjson.Object) error {
		if request.In("nightly") == nil {
			return nil
		}
		if err := b.Settle(); err != nil {
			return err
		}
		b.Wake()
		return nil
	})
	return b
}

// Wake has what is due looked at again at once: a run ended, a configuration was switched on.
func (b *Backtests) Wake() {
	select {
	case b.woken <- struct{}{}:
	default:
	}
}

// Keep settles what ended and asks for what is due, every few minutes or once woken, until ctx is done.
func (b *Backtests) Keep(ctx context.Context) {
	b.Runs.Recover()
	for ctx.Err() == nil {
		if _, err := b.CatchUp(ctx); err != nil && ctx.Err() == nil {
			b.Log.Warn("The nightly backtests could not catch up: " + err.Error())
		}
		select {
		case <-ctx.Done():
		case <-b.woken:
		case <-time.After(every):
		}
	}
}

// Wait waits for what is being said on Telegram.
func (b *Backtests) Wait() { b.telling.Wait() }

// CatchUp settles what ended, then asks for one nightly run that is due while the market is closed, no run of the operator
// waits and none of these is under way. It says whether it asked for one.
func (b *Backtests) CatchUp(ctx context.Context) (asked bool, err error) {
	if err := b.Settle(); err != nil {
		return false, err
	}
	config, err := b.Config()
	if err != nil {
		return false, err
	}
	if hours.MarketOpen(config, b.Runs.Now()) || b.asksNow("") || b.Runs.OperatorWaiting() > 0 {
		return false, nil
	}
	index := b.Runs.Configurations.Index()
	for id := range index.Keys() {
		if b.underWay(index.In(id)) {
			return false, nil
		}
	}
	due, day, err := b.due()
	if err != nil {
		return false, err
	}
	for _, one := range due {
		made, err := b.ask(ctx, one, day, false)
		switch {
		case errors.Is(err, backtests.ErrLineFull):
			b.Log.Info("The nightly backtests wait: " + err.Error())
			return false, nil
		case postgres.Failed(err):
			b.Log.Info("The nightly backtests wait for the database")
			return false, nil
		case errors.Is(err, errUnderWay): // asked for by hand meanwhile
			return false, nil
		case err != nil || made:
			return made, err
		}
	}
	return false, nil
}

// asksNow says whether the nightly run of a configuration is being asked for, or of any for "".
func (b *Backtests) asksNow(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.asking[id] || id == "" && len(b.asking) > 0
}

// begin says whether the nightly run of a configuration may be asked for now, and has every other ask wait for ended.
func (b *Backtests) begin(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.asking[id] {
		return false
	}
	b.asking[id] = true
	return true
}

func (b *Backtests) ended(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.asking, id)
}

// underWay says whether the last nightly run of a configuration still waits or is made.
func (b *Backtests) underWay(entry *pyjson.Object) bool {
	run := entry.In("last").Text("run")
	return run != "" && b.Runs.IsActive(run)
}

// ── when ──

// evening is what the live rules say of now.
type evening struct {
	day   pytime.Date // the newest weekday whose trading hours are over, which a nightly run asked now goes to
	open  bool        // the market
	today pytime.Date // on the market's clocks
}

func (b *Backtests) evening() (evening, error) {
	config, err := b.Config()
	if err != nil {
		return evening{}, err
	}
	trading, err := hours.Of(config)
	if err != nil {
		return evening{}, err
	}
	now := b.Runs.Now()
	return evening{day: trading.DayOver(now), open: trading.Hold(now), today: pytime.DateOf(now.In(trading.Zone))}, nil
}

// mostDays is how many days a nightly run covers at most: a year, held to the longest period of a run.
func (b *Backtests) mostDays(turbos string) int {
	longest := b.Runs.Longest
	if turbos == "modelled" {
		longest = b.Runs.LongestModelled()
	}
	return min(configurations.NightlyMostDays, longest)
}

// anchor is the first day the operator chose for a configuration, or else its template's.
func anchor(entry *pyjson.Object, template *listed, otherwise pytime.Date) pytime.Date {
	for _, text := range [...]string{entry.In("nightly").Text("from"), template.text("from")} {
		if day, err := pytime.ParseDate(text); err == nil {
			return day
		}
	}
	return otherwise
}

func (b *Backtests) window(entry *pyjson.Object, template *listed, day pytime.Date) (first, last pytime.Date) {
	return configurations.NightlyWindow(anchor(entry, template, day), day, b.mostDays(template.text("turbos")))
}

// ── asking for one ──

// due are the configurations whose nightly run is due, the one asked the longest ago first: switched on, with no finished
// run of theirs that covers its days, and not asked for that day already. One cut by a restart of the admin, or removed,
// is asked again.
func (b *Backtests) due() (found []*group, day pytime.Date, err error) {
	now, err := b.evening()
	if err != nil {
		return nil, day, err
	}
	groups := grouped(b.all())
	for id, entry := range b.entries() {
		one := groups.find(id)
		if one == nil || !pyjson.Truthy(entry.In("nightly").Get("on")) || b.asksNow(id) {
			continue
		}
		template := one.template()
		if template == nil {
			continue
		}
		first, last := b.window(entry, template, now.day)
		if one.cover(first, last) {
			continue
		}
		asked := entry.In("last")
		if asked.Get("day") == now.day.String() {
			run := asked.Text("run")
			if run == "" { // refused for that day: the next one's, or by hand
				continue
			}
			if state := b.stateOf(run); state != "" && state != backtests.Interrupted {
				continue
			}
		}
		one.asked = asked.Text("asked_at")
		found = append(found, one)
	}
	slices.SortStableFunc(found, func(a, b *group) int { return strings.Compare(a.asked, b.asked) })
	return found, now.day, nil
}

// Due says whether a nightly run is due, which what has less to say waits for.
func (b *Backtests) Due() (bool, error) {
	found, _, err := b.due()
	return len(found) > 0, err
}

// stateOf is where a run stands, "" for one that is gone.
func (b *Backtests) stateOf(run string) backtests.State {
	stands, err := b.Runs.StateOf(run)
	if err != nil {
		return ""
	}
	return backtests.State(stands.Text("state"))
}

// BringUpToDate has the nightly run of a configuration made now, whether it is made each evening or not and at any hour: a
// run the operator asked for, in line with the others.
func (b *Backtests) BringUpToDate(ctx context.Context, id string) (*pyjson.Object, error) {
	one, err := b.find(id)
	if err != nil {
		return nil, err
	}
	template := one.template()
	if template == nil {
		return nil, refuse.NotPossiblef("%s", one.whyNoNightly())
	}
	entry, err := b.Runs.Configurations.Entry(id)
	if err != nil {
		return nil, err
	}
	if b.asksNow(id) || b.underWay(entry) {
		return nil, errUnderWay
	}
	now, err := b.evening()
	if err != nil {
		return nil, err
	}
	if first, last := b.window(entry, template, now.day); one.cover(first, last) {
		return nil, refuse.NotPossiblef("A run of it covers %s to %s already", first, last)
	}
	if _, err := b.ask(ctx, one, now.day, true); err != nil {
		return nil, err
	}
	return b.Page(id)
}

var errUnderWay = refuse.NotPossiblef("Its nightly run is being made already")

// ask asks for the nightly run of a configuration, and keeps that it did. By itself, one that is refused (no entry signal,
// a period too long) is kept as such, and not asked for again for that day; by hand, the refusal is given. Nothing is kept
// when the line is full or the database down: it is asked for again.
func (b *Backtests) ask(ctx context.Context, one *group, day pytime.Date, byHand bool) (bool, error) {
	if !b.begin(one.id) {
		return false, errUnderWay
	}
	defer b.ended(one.id)
	store := b.Runs.Configurations
	entry, err := store.Entry(one.id)
	if err != nil {
		return false, err
	}
	template := one.template()
	first, last := b.window(entry, template, day)
	config, err := b.Config()
	if err != nil {
		return false, err
	}
	zone, err := hours.Zone(config)
	if err != nil {
		return false, err
	}
	name := pytext.Head(one.name(entry), backtests.LongestName)
	again, err := b.Requests.Again(ctx, template.id(), first, last, zone)

	b.settling.Lock()
	defer b.settling.Unlock()
	var made *pyjson.Object
	if err == nil {
		again.Name, again.Nightly = name, pyjson.Obj("configuration", one.id)
		made, err = b.Runs.Extend(template.id(), again)
	}
	var run, why any
	switch refusal := refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible); {
	case err == nil:
		run = made.Get("id")
	case byHand || !refusal || errors.Is(err, backtests.ErrLineFull):
		return false, err
	default:
		why = err.Error()
		b.Log.Info(fmt.Sprintf("The nightly backtest of %s for %s is not made: %s", pytext.Repr(name), day, err))
	}
	_, err = store.Update(one.id, func(entry *pyjson.Object) {
		if !entry.Has("digest_version") {
			entry.Set("digest_version", configurations.DigestVersion)
		}
		entry.Set("last", pyjson.Obj("day", day.String(), "run", run, "asked_at", b.stamp(), "error", why, "settled", run == nil, "by_hand", byHand))
	})
	return run != nil, err
}

func (b *Backtests) stamp() string { return b.Runs.Now().UTC().Format(pytime.Zulu) }

// ── once one ended ──

// Settle has each nightly run that ended take its place, once: done, its line is kept and the nightly runs before it are let
// go, but for those something rests on; said on Telegram when that was asked for. A configuration whose runs are all gone
// is forgotten.
func (b *Backtests) Settle() error {
	b.settling.Lock()
	defer b.settling.Unlock()
	var all []*listed
	for id, entry := range b.entries() {
		last := entry.In("last")
		if !pyjson.Truthy(last.Get("run")) || pyjson.Truthy(last.Get("settled")) {
			continue
		}
		state := b.stateOf(last.Text("run"))
		if state == backtests.Queued || state == backtests.Running {
			continue
		}
		if all == nil {
			all = b.all()
		}
		if err := b.settle(id, entry, state, all); err != nil {
			return err
		}
	}
	if all == nil {
		all = b.all()
	}
	return b.forgetGone(all)
}

// forgetGone forgets what was kept of a configuration none of whose runs is left, its first one gone too: a run of the same
// configuration made later does not bring its nightly runs back by itself. Nothing while no run can be read at all.
func (b *Backtests) forgetGone(all []*listed) error {
	if len(all) == 0 {
		return nil
	}
	groups := grouped(all)
	var gone []string
	for id, entry := range b.entries() {
		if groups.find(id) == nil && !b.Runs.Exists(entry.Text("seed_run")) {
			gone = append(gone, id)
		}
	}
	_, err := b.Runs.Configurations.Forget(gone)
	return err
}

func (b *Backtests) settle(id string, entry *pyjson.Object, state backtests.State, all []*listed) error {
	store, last := b.Runs.Configurations, entry.In("last")
	one := grouped(all).find(id)
	run := one.run(last.Text("run"))
	if state == backtests.Done && run != nil {
		if err := b.replace(one, run, last, all); err != nil {
			return err
		}
	}
	if _, err := store.Update(id, func(entry *pyjson.Object) {
		if last := entry.In("last"); last != nil {
			last.Set("settled", true)
		}
	}); err != nil {
		return err
	}
	if run != nil && pyjson.Truthy(entry.In("nightly").Get("telegram")) {
		b.say(saidOf(one.name(entry), run, state))
	}
	return nil
}

// replace has a finished nightly run stand for the ones before it.
func (b *Backtests) replace(one *group, run *listed, last *pyjson.Object, all []*listed) error {
	version, err := b.Runs.MadeWith(run.id())
	if err != nil {
		return err
	}
	headline := run.In("headline")
	if err := b.Runs.Configurations.AddHistory(one.id, pyjson.Obj(
		"run", run.id(), "name", run.Get("name"), "made_at", run.status().Get("finished_at"), "from", run.Get("from"), "to", run.Get("to"),
		"days", headline.Get("days_tested"), "trades", headline.Get("trades"), "total_percent", headline.Get("total_percent"),
		"profit_loss", headline.Get("profit_loss"), "beaten", headline.Get("beaten"), "worst_drawdown", headline.Get("worst_drawdown"),
		"win_rate", headline.Get("win_rate"), "seconds", run.seconds(), "version", pyjson.TextOrNull(version), "by_hand", pyjson.Truthy(last.Get("by_hand")),
	)); err != nil {
		return err
	}
	rests := b.rests(all)
	for _, older := range one.runs {
		if older.id() >= run.id() || !pyjson.Truthy(older.Get("nightly")) || b.Runs.IsActive(older.id()) || len(rests.on(older)) > 0 {
			continue
		}
		err := b.Runs.Delete(older.id())
		if err != nil && !refuse.Is(err, refuse.NotFound) && !refuse.Is(err, refuse.NotPossible) {
			return err
		}
	}
	return nil
}

// say says something on Telegram without waiting for it.
func (b *Backtests) say(text string) {
	if text == "" || b.Say == nil {
		return
	}
	const unsaid = "A nightly backtest's line could not be said on Telegram"
	b.telling.Go(fault.Guarded(b.Log, unsaid, func() {
		ctx, cancel := context.WithTimeout(context.Background(), sayWithin)
		defer cancel()
		if err := b.Say(ctx, text); err != nil {
			b.Log.Warn(unsaid + ": " + err.Error())
		}
	}))
}

// saidOf is what the end of a nightly run says on Telegram, "" for one that was stopped.
func saidOf(name string, run *listed, state backtests.State) string {
	to := run.text("to")
	if day, err := pytime.ParseDate(to); err == nil {
		to = day.Format("2 Jan")
	}
	said := fmt.Sprintf("Nightly backtest “%s” to %s", name, to)
	switch state {
	case backtests.Failed:
		why := "it did not finish"
		if lines := pytext.SplitLines(pytext.Strip(run.status().Text("error"))); len(lines) > 0 {
			why = lines[0]
		}
		return said + " failed: " + pytext.Head(why, saidError)
	case backtests.Done:
	default:
		return ""
	}
	headline := run.In("headline")
	total, is := pyjson.Number(headline.Get("total_percent"))
	if !is {
		return said + ": done."
	}
	trades, _ := pyjson.Whole(headline.Get("trades"))
	said += fmt.Sprintf(": %s %% in %s", pynum.Signed(total, 1), counted(trades, "trade"))
	if days, is := pyjson.Whole(headline.Get("days_tested")); is {
		said += " over " + counted(days, "day")
	}
	if beaten, is := pyjson.Number(headline.Get("beaten")); is {
		said += ", beats random " + pynum.Fixed(beaten, 0) + " %"
	}
	return said + "."
}

func counted(n int64, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
