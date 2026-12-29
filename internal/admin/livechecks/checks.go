// Package livechecks is the live check of the signal rules (src/admin/live_check_service.py): a rule's real trades, its
// paper days, the backtest configuration linked to it and that configuration's calibrated run, side by side.
package livechecks

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/compared"
	"github.com/IOITI/wata/internal/admin/configurations"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/admin/livecheck"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	folder         = "live_check"
	linksFile      = "links.json"
	calibratedFile = "calibrated.json"
	historyFile    = "calibration.jsonl"
	historyLines   = 400
	// every is how often it looks for what is due, unless something wakes it before.
	every = 5 * time.Minute
	// summaryDays are the days of a period unless others are asked, mostDays the most.
	summaryDays  = 92
	mostDays     = 366
	shownHistory = 30
)

var indented = pyjson.Style{Indent: 2}

// Checks are the live checks. Runs, Rules, Records, Measured, ConfigPath and Log are needed. Safe for concurrent use.
type Checks struct {
	Runs    *backtests.Runs
	Rules   *pine.Rules
	Records Records
	// Measured are WATA's own orders of the last days, which a run on measured fills draws its own from.
	Measured   func(ctx context.Context) (*backtests.Orders, error)
	ConfigPath string
	// NightlyDue says whether a configuration's nightly run waits to be asked: those go first.
	NightlyDue func(now time.Time) (bool, error)
	Log        *slog.Logger
	Now        func() time.Time

	once  sync.Once
	woken chan struct{}
	// working is held while calibrated runs are asked for and settled, one at a time.
	working sync.Mutex
	// writing is held while a file is read, changed and written again.
	writing sync.Mutex
}

func (c *Checks) prepare() { c.once.Do(func() { c.woken = make(chan struct{}, 1) }) }

// Follow has the checks told of each run that ends. It is called before the backtests work.
func (c *Checks) Follow() { c.prepare(); c.Runs.OnFinished(c.finished) }

func (c *Checks) folder() string { return filepath.Join(c.Runs.Folder, folder) }

func (c *Checks) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return pytime.Now()
}

func (c *Checks) stamp() string { return c.now().UTC().Format(pytime.Zulu) }

// read is an object kept in a file of the folder, empty when there is none.
func (c *Checks) read(name string) *pyjson.Object {
	found, err := jsonfile.Object(filepath.Join(c.folder(), name))
	if err != nil || found == nil {
		return &pyjson.Object{}
	}
	return found
}

func (c *Checks) change(name string, change func(kept *pyjson.Object)) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	kept := c.read(name)
	change(kept)
	if err := os.MkdirAll(c.folder(), 0o755); err != nil {
		return err
	}
	return jsonfile.Write(filepath.Join(c.folder(), name), kept, indented)
}

// History is what the evenings measured for a rule, the newest first.
func (c *Checks) History(rule string) []any {
	found, err := jsonfile.Lines(filepath.Join(c.folder(), rule, historyFile))
	if err != nil {
		return []any{}
	}
	lines := append([]any{}, found...)
	slices.Reverse(lines)
	return lines
}

func (c *Checks) addHistory(rule string, line *pyjson.Object) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	kept := c.History(rule)
	slices.Reverse(kept)
	kept = append(kept[max(0, len(kept)-(historyLines-1)):], line)
	var written []byte
	for _, one := range kept {
		var err error
		if written, err = pyjson.Append(written, one, pyjson.Style{}); err != nil {
			return err
		}
		written = append(written, '\n')
	}
	path := filepath.Join(c.folder(), rule, historyFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", written, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (c *Checks) config() (*pyjson.Object, error) { return jsonfile.Object(c.ConfigPath) }

// rule is the rule of an id: the id is matched before any path is built.
func (c *Checks) rule(id string) (*pine.Rule, error) {
	rule, err := c.Rules.Rule(id)
	if err != nil {
		return nil, err
	}
	return &rule, nil
}

// ── the link ──

// linkOf is the configuration linked to a rule, nil without one.
func (c *Checks) linkOf(rule string) *pyjson.Object {
	found := c.read(linksFile).In(rule)
	if !pyjson.Truthy(found.Get("configuration")) {
		return nil
	}
	return found
}

// Linked is the configuration a rule is compared with, "" for none.
func (c *Checks) Linked(rule string) string { return c.linkOf(rule).Text("configuration") }

func derived(run *pyjson.Object) bool {
	for _, key := range []string{"stress_of", "noise_of", "model_check_of", "forward_of", "calibrated_of"} {
		if pyjson.Truthy(run.Get(key)) {
			return true
		}
	}
	return false
}

func done(run *pyjson.Object) bool {
	return run.In("status").Get("state") == string(backtests.Done)
}

// templateOf is the run a configuration is compared and calibrated with: its newest finished run of one combination made
// by itself; nil without one.
func templateOf(runs []*pyjson.Object) *pyjson.Object {
	for _, run := range runs {
		if run.Get("kind") == "run" && done(run) && !derived(run) && !pyjson.Truthy(run.Get("paper")) {
			return run
		}
	}
	return nil
}

// runsOf are every run of a configuration as the list describes it, the newest first.
func (c *Checks) runsOf(configuration any) ([]*pyjson.Object, error) {
	var found []*pyjson.Object
	for _, id := range c.Runs.IDs(backtests.Filter{}) {
		if c.Runs.ConfigurationOf(id) != configuration {
			continue
		}
		listed, err := c.Runs.Listed(id)
		if errors.Is(err, backtests.ErrUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found = append(found, listed)
	}
	return found, nil
}

// LinkedRun is the run that a rule's linked configuration is compared with; nil without a link or a run.
func (c *Checks) LinkedRun(rule string) (*pyjson.Object, error) {
	link := c.linkOf(rule)
	if link == nil {
		return nil, nil
	}
	runs, err := c.runsOf(link.Get("configuration"))
	return templateOf(runs), err
}

// engineHistoryDays are those of a rule that says nothing of its history.
func (c *Checks) engineHistoryDays() (any, error) {
	live, err := c.Runs.Live(nil)
	if refuse.Is(err, refuse.NotPossible) {
		return 1, nil
	}
	if err != nil {
		return nil, err
	}
	// As a run's file would give it once read.
	return pyjson.Unmarshal(pyjson.MustMarshal(live.Object().Get("history_days"), pyjson.Style{}))
}

// strategyOf says whether a configuration's run plays the rule's strategy.
func (c *Checks) strategyOf(rule *pine.Rule, template string) (livecheck.Strategy, error) {
	request, err := c.Runs.RequestOf(template)
	if err != nil {
		return livecheck.Strategy{}, err
	}
	settings, err := c.Runs.SettingsOf(template)
	if err != nil {
		return livecheck.Strategy{}, err
	}
	history, err := c.engineHistoryDays()
	if err != nil {
		return livecheck.Strategy{}, err
	}
	return livecheck.SameStrategy(rule.Kept, request, settings, history), nil
}

// Link links a configuration to a rule as its backtest: refused when it has no finished run of its own, or when its run
// plays another strategy.
func (c *Checks) Link(ruleID, configuration string) (*pyjson.Object, error) {
	c.prepare()
	rule, err := c.rule(ruleID)
	if err != nil {
		return nil, err
	}
	if err := configurations.CheckID(configuration); err != nil {
		return nil, err
	}
	runs, err := c.runsOf(configuration)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, refuse.NotFoundf("No such configuration")
	}
	template := templateOf(runs)
	if template == nil {
		return nil, refuse.NotPossiblef("This configuration has no finished run of its own to set beside the rule")
	}
	if err := c.Runs.Untradable(template.Text("id"), "backtest to set beside its live trades"); err != nil {
		return nil, err
	}
	strategy, err := c.strategyOf(rule, template.Text("id"))
	if err != nil {
		return nil, err
	}
	if !strategy.Same {
		var failed []string
		for _, check := range strategy.Checks {
			if check.State == "fail" {
				failed = append(failed, check.Detail)
			}
		}
		return nil, refuse.NotPossiblef("%s", "Its runs do not play "+pytext.ReprOf(rule.Kept.Get("name"))+": "+
			strings.Join(failed, "; "))
	}
	if err := c.change(linksFile, func(kept *pyjson.Object) {
		kept.Set(ruleID, pyjson.Obj("configuration", configuration, "set_at", c.stamp()))
	}); err != nil {
		return nil, err
	}
	c.Wake()
	return pyjson.Obj("configuration", configuration, "strategy", strategy.Object()), nil
}

// Unlink takes a rule's link away.
func (c *Checks) Unlink(ruleID string) error {
	if _, err := c.rule(ruleID); err != nil {
		return err
	}
	return c.change(linksFile, func(kept *pyjson.Object) { kept.Delete(ruleID) })
}

// Candidates are the configurations whose newest run plays the rule's strategy: what may be linked to it.
func (c *Checks) Candidates(ruleID string) ([]*pyjson.Object, error) {
	rule, err := c.rule(ruleID)
	if err != nil {
		return nil, err
	}
	var order []string
	groups := map[string][]*pyjson.Object{}
	for _, id := range c.Runs.IDs(backtests.Filter{}) {
		configuration := c.Runs.ConfigurationOf(id)
		if configuration == "" {
			continue
		}
		listed, err := c.Runs.Listed(id)
		if errors.Is(err, backtests.ErrUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if _, known := groups[configuration]; !known {
			order = append(order, configuration)
		}
		groups[configuration] = append(groups[configuration], listed)
	}
	found := []*pyjson.Object{}
	for _, configuration := range order {
		template := templateOf(groups[configuration])
		if template == nil || template.In("source").Get("kind") != "pine" || template.Has("own_rules") {
			continue
		}
		strategy, err := c.strategyOf(rule, template.Text("id"))
		if errors.Is(err, backtests.ErrUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if strategy.Same {
			found = append(found, pyjson.Obj("configuration", configuration, "run", template.Get("id"),
				"name", template.Get("name"), "from", template.Get("from"), "to", template.Get("to"),
				"headline", template.Get("headline"), "strategy", strategy.Object()))
		}
	}
	slices.SortStableFunc(found, func(a, b *pyjson.Object) int { return cmp.Compare(b.Text("run"), a.Text("run")) })
	return found, nil
}

// ── the tracks ──

// lastDay is the newest day whose hours are over, with the trading timezone and the configuration.
func (c *Checks) lastDay() (pytime.Date, *time.Location, error) {
	config, err := c.config()
	if err != nil {
		return pytime.Date{}, nil, err
	}
	trading, err := hours.Of(config)
	if err != nil {
		return pytime.Date{}, nil, err
	}
	zone, err := hours.Zone(config)
	if err != nil {
		return pytime.Date{}, nil, err
	}
	return trading.DayOver(c.now()), zone, nil
}

func (c *Checks) period(rule *pine.Rule, first, last *pytime.Date) (from, to pytime.Date, err error) {
	over, _, err := c.lastDay()
	if err != nil {
		return from, to, err
	}
	to = over
	if last != nil && last.Before(over) {
		to = *last
	}
	if first != nil {
		from = *first
	} else {
		earliest := to.Add(-(summaryDays - 1))
		from = earliest
		if text, is := rule.Kept.Get("created_at").(string); is && text != "" {
			if made, err := pytime.ParseDate(pytext.Head(text, 10)); err == nil && made.After(from) {
				from = made
			}
		}
		if from.After(to) {
			from = to
		}
	}
	if (first != nil || last != nil) && from.After(to) {
		return from, to, refuse.Invalidf("The period ends before it starts")
	}
	if from.After(to) {
		from = to
	}
	if to.Sub(from) >= mostDays {
		return from, to, refuse.Invalidf("A period of %d days at most", mostDays)
	}
	return from, to, nil
}

// liveFacts are what the database says of a rule's days.
type liveFacts struct {
	known     bool // false while the database is down
	rows      []*pyjson.Object
	positions []*pyjson.Object
	ledger    []*ledger.Trade
	engine    livecheck.Engine
}

func isLive(row *pyjson.Object) bool { return row.Get("mode") == "live" }

func liveRows(rows []*pyjson.Object) []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, row := range rows {
		if isLive(row) {
			found = append(found, row)
		}
	}
	return found
}

// live reads the rule's raised signals, the positions they opened, the ledger and the engine's starts.
func (c *Checks) live(ctx context.Context, rule *pine.Rule, first, last pytime.Date) (*liveFacts, error) {
	_, zone, err := c.lastDay()
	if err != nil {
		return nil, err
	}
	rows, err := c.Records.Raised(ctx, rule.ID, first, last, backtests.MostRaised)
	if postgres.Failed(err) {
		return &liveFacts{}, nil
	}
	if err != nil {
		return nil, err
	}
	facts := &liveFacts{known: true, rows: rows}
	if len(liveRows(rows)) > 0 {
		if facts.positions, err = c.Records.Closed(ctx, first, last); err != nil && !postgres.Failed(err) {
			return nil, err
		}
		if facts.ledger, err = c.Records.Ledger(ctx, zone, first, last); err != nil && !postgres.Failed(err) {
			return nil, err
		}
	}
	starts, kept, err := c.Records.EngineStarts(ctx, first.Localize(0, 0, 0, zone).UTC(),
		last.Add(1).Localize(0, 0, 0, zone).UTC())
	switch {
	case postgres.Failed(err):
	case err != nil:
		return nil, err
	default:
		for _, start := range starts {
			if moment, is := livecheck.Moment(start); is {
				facts.engine.Starts = append(facts.engine.Starts, moment)
			}
		}
		if moment, is := livecheck.Moment(kept); is {
			facts.engine.KeptSince = &moment
		}
	}
	return facts, nil
}

// runFiles are a finished run's signals, trades and tested days.
type runFiles struct {
	signals, trades []*pyjson.Object
	tested          map[string]bool
}

type runCache map[string]*runFiles

// files reads a run's once; nil for one that is not done, or cannot be read.
func (c *Checks) files(cache runCache, id string) *runFiles {
	if found, known := cache[id]; known {
		return found
	}
	var found *runFiles
	if state, err := c.Runs.StateOf(id); err == nil && state.Get("state") == string(backtests.Done) {
		signals, errSignals := c.Runs.Signals(id)
		trades, errTrades := c.Runs.Trades(id)
		days, errDays := c.Runs.Days(id)
		if errSignals == nil && errTrades == nil && errDays == nil {
			found = &runFiles{signals: signals, trades: trades, tested: map[string]bool{}}
			for _, row := range days {
				if day, is := row.Get("day").(string); is && row.Get("status") == "tested" {
					found.tested[day] = true
				}
			}
		}
	}
	cache[id] = found
	return found
}

func ofDay(rows []*pyjson.Object, day string) []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, row := range rows {
		if row.Get("day") == day {
			found = append(found, row)
		}
	}
	return found
}

func covers(run *pyjson.Object, day string) bool {
	from, to := run.Text("from"), run.Text("to")
	return cmp.Or(from, "9999") <= day && day <= to
}

// comparedDays are the days with something of the rule, the newest first, each with the runs of its tracks.
type comparedDays struct {
	days      []*livecheck.Day
	runs      []*pyjson.Object // of each day
	all       []*pyjson.Object // the linked configuration's
	tolerance int
}

func (c *Checks) compare(rule *pine.Rule, first, last pytime.Date, facts *liveFacts, zone *time.Location) (*comparedDays, error) {
	cache := runCache{}
	found := &comparedDays{tolerance: compared.DefaultTolerance(rule.Kept.In("bars"))}
	if link := c.linkOf(rule.ID); link != nil {
		var err error
		if found.all, err = c.runsOf(link.Get("configuration")); err != nil {
			return nil, err
		}
	}
	var replays []*pyjson.Object
	var calibrated *pyjson.Object
	for _, run := range found.all {
		if run.Get("kind") == "run" && done(run) && !derived(run) {
			replays = append(replays, run)
		}
		if calibrated == nil && done(run) && pyjson.Truthy(run.Get("calibrated_of")) && run.In("calibrated").Get("rule") == rule.ID {
			calibrated = run
		}
	}
	paperDays := c.Runs.PaperIndex().In(rule.ID)
	rowsByDay := map[string][]*pyjson.Object{}
	for _, row := range facts.rows {
		if raised, is := livecheck.Moment(row.Get("raised_at")); is {
			day := pytime.DateOf(pytime.FromTimestamp(raised, zone)).String()
			rowsByDay[day] = append(rowsByDay[day], row)
		}
	}
	for current := last; !current.Before(first); current = current.Add(-1) {
		name := current.String()
		tracks := map[string]*livecheck.Track{}
		var covering *pyjson.Object
		for _, run := range replays {
			if covers(run, name) {
				covering = run
				break
			}
		}
		ofRun := func(track, id string) {
			if files := c.files(cache, id); files != nil && files.tested[name] {
				tracks[track] = livecheck.RunTrack(ofDay(files.signals, name), ofDay(files.trades, name))
			}
		}
		if covering != nil {
			ofRun(livecheck.Backtest, covering.Text("id"))
		}
		if calibrated != nil && covers(calibrated, name) {
			ofRun(livecheck.Calibrated, calibrated.Text("id"))
		}
		paper := paperDays.Text(name)
		if paper != "" {
			ofRun(livecheck.Paper, paper)
		}
		if live := liveRows(rowsByDay[name]); len(live) > 0 {
			tracks[livecheck.Live] = livecheck.LiveTrack(live, facts.positions, facts.ledger)
		}
		if len(tracks) == 0 {
			continue
		}
		runs := pyjson.Obj(livecheck.Backtest, nil, livecheck.Calibrated, nil, livecheck.Paper, nil)
		if tracks[livecheck.Backtest] != nil {
			runs.Set(livecheck.Backtest, covering.Get("id"))
		}
		if tracks[livecheck.Calibrated] != nil {
			runs.Set(livecheck.Calibrated, calibrated.Get("id"))
		}
		if tracks[livecheck.Paper] != nil {
			runs.Set(livecheck.Paper, paper)
		}
		found.days = append(found.days, livecheck.Compare(current, tracks, found.tolerance, facts.engine))
		found.runs = append(found.runs, runs)
	}
	return found, nil
}

// ── reading it ──

// state is the rule's link, its strategy check, its backtest and its calibrated run as they stand.
func (c *Checks) state(rule *pine.Rule, runs []*pyjson.Object) (*pyjson.Object, error) {
	out := pyjson.Obj("link", nil, "strategy", nil, "template", nil, "calibrated", nil)
	link := c.linkOf(rule.ID)
	if link == nil {
		return out, nil
	}
	template := templateOf(runs)
	entry, err := c.Runs.Configurations.Entry(pytext.Str(link.Get("configuration")))
	if err != nil {
		return nil, err
	}
	nightly := entry.In("nightly")
	out.Set("link", link.Clone().Set("found", len(runs) > 0).
		Set("nightly", pyjson.Obj("on", pyjson.Truthy(nightly.Get("on")), "from", nightly.Get("from"))))
	if template != nil {
		short := &pyjson.Object{}
		for _, key := range []string{"id", "name", "from", "to", "headline", "stale"} {
			short.Set(key, template.Get(key))
		}
		out.Set("template", short)
		strategy, err := c.strategyOf(rule, template.Text("id"))
		switch {
		case errors.Is(err, backtests.ErrUnknown):
		case err != nil:
			return nil, err
		default:
			out.Set("strategy", strategy.Object())
		}
	}
	if last := c.read(calibratedFile).In(rule.ID); last != nil {
		var state any
		if found := c.stateOf(last.Text("run")); found != "" {
			state = string(found)
		}
		out.Set("calibrated", last.Clone().Set("state", state))
	}
	return out, nil
}

// stateOf is the state of a run, "" for none.
func (c *Checks) stateOf(run string) backtests.State {
	if run == "" {
		return ""
	}
	found, err := c.Runs.StateOf(run)
	if err != nil {
		return ""
	}
	state, _ := found.Get("state").(string)
	return backtests.State(state)
}

// Summary is a rule's days side by side over a period, the newest first, without their signals and trades.
func (c *Checks) Summary(ctx context.Context, ruleID string, first, last *pytime.Date) (*pyjson.Object, error) {
	rule, err := c.rule(ruleID)
	if err != nil {
		return nil, err
	}
	from, to, err := c.period(rule, first, last)
	if err != nil {
		return nil, err
	}
	facts, err := c.live(ctx, rule, from, to)
	if err != nil {
		return nil, err
	}
	var calibration *measured
	if facts.known {
		if calibration, err = c.calibration(ctx, rule); err != nil {
			return nil, err
		}
	}
	_, zone, err := c.lastDay()
	if err != nil {
		return nil, err
	}
	found, err := c.compare(rule, from, to, facts, zone)
	if err != nil {
		return nil, err
	}
	days := []*pyjson.Object{}
	for i, day := range found.days {
		days = append(days, pyjson.Obj("day", day.Day.String(), "present", day.Present, "figures", day.FiguresObject(),
			"agreement", day.AgreementObject(), "runs", found.runs[i], "gap", day.Gap(), "bridge", day.Bridge.Object(false)))
	}
	state, err := c.state(rule, found.all)
	if err != nil {
		return nil, err
	}
	var since any
	if rule.Kept.Get("mode") == "live" {
		since = rule.Kept.Get("mode_changed_at")
	}
	out := pyjson.Obj("rule", pyjson.Obj("id", rule.ID, "name", rule.Kept.Get("name"), "mode", rule.Kept.Get("mode"),
		"live_since", since, "bars", rule.Kept.Get("bars")))
	for key, value := range state.All() {
		out.Set(key, value)
	}
	history := c.History(ruleID)
	return out.Set("period", pyjson.Obj("from", from.String(), "to", to.String())).Set("database", facts.known).
		Set("tolerance_seconds", found.tolerance).Set("days", days).Set("summary", livecheck.Summary(found.days)).
		Set("calibration", pyjson.Obj("now", calibration.shown(), "history", history[:min(len(history), shownHistory)])), nil
}

// Day is one day whole: each signal and each trade of the tracks there that day, the bridge, and their runs.
func (c *Checks) Day(ctx context.Context, ruleID string, day pytime.Date) (*pyjson.Object, error) {
	rule, err := c.rule(ruleID)
	if err != nil {
		return nil, err
	}
	over, zone, err := c.lastDay()
	if err != nil {
		return nil, err
	}
	if day.After(over) {
		return nil, refuse.NotPossiblef("That day is not over yet: its trading hours are not")
	}
	facts, err := c.live(ctx, rule, day, day)
	if err != nil {
		return nil, err
	}
	found, err := c.compare(rule, day, day, facts, zone)
	if err != nil {
		return nil, err
	}
	if len(found.days) == 0 {
		return nil, refuse.NotPossiblef("Nothing of the rule that day: no backtest, no paper day, no live signal")
	}
	out := pyjson.Obj("rule", pyjson.Obj("id", rule.ID, "name", rule.Kept.Get("name"), "mode", rule.Kept.Get("mode"),
		"bars", rule.Kept.Get("bars")), "database", facts.known)
	for key, value := range found.days[0].Object().All() {
		out.Set(key, value)
	}
	return out.Set("runs", found.runs[0]), nil
}

// keysOf are an object's, in its order: they are read before it changes.
func keysOf(of *pyjson.Object) []string { return slices.Collect(of.Keys()) }
