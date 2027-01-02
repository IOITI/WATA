// Package forward is the forward checks (src/admin/forward_checks.py): a kept conclusion's candidate, run again each
// evening on the days that no run had seen, and judged as Edge Watch judges a rule.
package forward

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/admin/edgeguard"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/record"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/telegram"
)

const (
	// MaxActive is the checks that may run at once.
	MaxActive = 10
	// mostTestedDays ends a check: that many days judged.
	mostTestedDays = 60
	// historyLines are what each evening's run said, kept at most per check, the newest first.
	historyLines = 120

	// Active and Ended are the states of a check.
	Active = "active"
	ended  = "ended"

	endedHorizon, endedDays, endedBroken, endedGone, endedStopped = "horizon", "days", "broken", "gone", "stopped"

	checksFile = "checks.json"
)

var endedSaid = map[string]string{
	endedHorizon: "past the trades its candidate was drawn for",
	endedDays:    strconv.Itoa(mostTestedDays) + " days judged",
	endedBroken:  "judged broken",
	endedGone:    "its candidate is gone",
	endedStopped: "stopped by the operator",
}

// told are the verdicts said on Telegram when a check comes to one.
func told(verdict string) bool { return verdict == edgewatch.Watch || verdict == edgewatch.Broken }

// ErrUnknown says that no forward check has that id.
var ErrUnknown = errors.New("no such forward check")

func checkedID(id string) bool {
	if len(id) != 9 || id[0] != 'f' {
		return false
	}
	return strings.Trim(id[1:], "0123456789abcdef") == ""
}

// Checks are the forward checks, kept in a file under the backtests' folder. Runs, Journal, Config and Log are needed,
// the rest may be nil. Safe for concurrent use.
type Checks struct {
	Runs    *backtests.Runs
	Journal *experiments.Journal
	// Again reads what a candidate needs to be asked again over other days.
	Again      func(ctx context.Context, template string, first, last pytime.Date, zone *time.Location) (*backtests.Again, error)
	ConfigPath string
	// Portfolios are those that a conclusion may keep in the place of a run; nil when there are none.
	Portfolios Portfolios
	// NightlyDue says whether a configuration's nightly run waits to be asked: those go first.
	NightlyDue func(now time.Time) (bool, error)
	// Notify says something on Telegram, Publish tells the pages.
	Notify  func(ctx context.Context, text string) error
	Publish func(kind string, data *pyjson.Object)
	Log     *slog.Logger
	Now     func() time.Time
	Random  io.Reader

	once   sync.Once
	models edgeguard.Models
	woken  chan struct{}

	// working is held while checks are started, stopped, asked for and settled, one at a time.
	working sync.Mutex
	// writing is held while the file is read, changed and written again.
	writing sync.Mutex
	telling telegram.Lines
}

func (c *Checks) prepare() {
	c.once.Do(func() {
		c.models = edgeguard.Models{Folder: filepath.Join(c.folder(), "models"), Runs: c.Runs}
		c.woken = make(chan struct{}, 1)
	})
}

// Follow has the checks told of each run that ends. It is called before the backtests work.
func (c *Checks) Follow() { c.prepare(); c.Runs.OnFinished(c.finished) }

func (c *Checks) folder() string { return filepath.Join(c.Runs.Folder, "_research", "forward") }

func (c *Checks) path() string { return filepath.Join(c.folder(), checksFile) }

func (c *Checks) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return pytime.Now()
}

func (c *Checks) stamp() string { return c.now().UTC().Format(pytime.Zulu) }

// read is the file as it is: its checks by id, in the order they were started.
func (c *Checks) read() *pyjson.Object {
	found, err := jsonfile.Object(c.path())
	if err != nil || found == nil || found.In("checks") == nil {
		return pyjson.Obj("checks", &pyjson.Object{})
	}
	return found
}

// entries are the checks of the file.
func (c *Checks) entries() []*pyjson.Object {
	c.writing.Lock()
	defer c.writing.Unlock()
	var found []*pyjson.Object
	for _, value := range c.read().In("checks").All() {
		if entry, is := value.(*pyjson.Object); is {
			found = append(found, entry)
		}
	}
	return found
}

func (c *Checks) entry(id string) *pyjson.Object {
	c.writing.Lock()
	defer c.writing.Unlock()
	return c.read().In("checks").In(id)
}

func (c *Checks) write(kept *pyjson.Object) error {
	if err := os.MkdirAll(c.folder(), 0o755); err != nil {
		return err
	}
	return jsonfile.Write(c.path(), kept, edgeguard.Indented)
}

// change changes one check and writes the file whole; it gives the check as it now is.
func (c *Checks) change(id string, change func(entry *pyjson.Object)) (*pyjson.Object, error) {
	c.writing.Lock()
	defer c.writing.Unlock()
	kept := c.read()
	entry := kept.In("checks").In(id)
	if entry == nil {
		return nil, ErrUnknown
	}
	change(entry)
	if err := c.write(kept); err != nil {
		return nil, err
	}
	return entry.Clone(), nil
}

func (c *Checks) config() (*pyjson.Object, error) { return jsonfile.Object(c.ConfigPath) }

// dayOf is the day a written value begins with; false for none.
func dayOf(value any) (pytime.Date, bool) {
	if !pyjson.Truthy(value) {
		return pytime.Date{}, false
	}
	day, err := pytime.ParseDate(pytext.Head(pytext.Str(value), 10))
	return day, err == nil
}

func nextWeekday(day pytime.Date) pytime.Date {
	for day = day.Add(1); day.Weekend(); {
		day = day.Add(1)
	}
	return day
}

// Results are a run's trades in the order they closed: their results (% of the turbo), and the path Edge Watch draws.
func Results(trades []*pyjson.Object) ([]float64, []any, error) {
	type closed struct {
		at     string
		result float64
	}
	var found []closed
	for _, trade := range trades {
		at := trade.In("exit").Get("filled_at")
		result := trade.Get("performance_percent")
		if result == nil || !pyjson.Truthy(at) {
			continue
		}
		number, is := pyjson.Real(result)
		if !is {
			return nil, nil, errors.New("could not convert to float: " + pytext.ReprOf(result))
		}
		found = append(found, closed{pytext.Str(at), number})
	}
	slices.SortStableFunc(found, func(a, b closed) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.result, b.result))
	})
	at, results := []string{}, []float64{}
	for _, one := range found {
		at, results = append(at, one.at), append(results, one.result)
	}
	return results, edgeguard.Path(at, results), nil
}

// SaidLine is what a check says on Telegram: its turn to watch or broken, or, why given, its end; "" for nothing.
func SaidLine(entry, judgement *pyjson.Object, why string) string {
	if entry.In(portfolioKey) != nil {
		return saidOfPortfolio(entry, why)
	}
	title, _ := entry.Get("title").(string)
	if title == "" {
		title, _ = entry.Get("experiment").(string)
	}
	title = pytext.Head(title, 80)
	judged := judgement
	if judged.Len() == 0 {
		judged = entry.In("judgement")
	}
	n := int64(0)
	if whole, is := pyjson.Whole(judged.Get("n")); is {
		n = whole
	}
	cumulative, _ := pyjson.Real(judged.Get("cumulative"))
	figures := counted.Of(n, "trade") + ", " + pynum.Signed(cumulative, 2) + " %"
	verdict, _ := judged.Get("verdict").(string)
	if why != "" {
		said, known := endedSaid[why]
		if !known {
			said = why
		}
		return "Forward check of '" + title + "' ended (" + said + "): " +
			strings.ReplaceAll(cmp.Or(verdict, "none"), "_", " ") + " after " + figures + " on days no run had seen."
	}
	if !told(verdict) {
		return ""
	}
	line := "Forward check of '" + title + "': " + strings.ReplaceAll(verdict, "_", " ") + " after " + figures
	reason := ""
	switch reasons := judged.Get("reasons").(type) {
	case []any:
		if len(reasons) > 0 {
			reason = pytext.Str(reasons[0])
		}
	case []string:
		if len(reasons) > 0 {
			reason = reasons[0]
		}
	}
	if reason != "" {
		return line + " — " + reason + "."
	}
	return line + "."
}

// ── starting and stopping one ──

// belongs says whether a run is one of the experiment's: written down in it, or asked for it.
func (c *Checks) belongs(experiment *experiments.Experiment, run string) bool {
	for _, one := range experiment.Runs {
		if one.Run == run {
			return true
		}
	}
	request, err := c.Runs.RequestOf(run)
	return err == nil && request.Get("experiment") == experiment.ID
}

// familyLastDay is the latest day that any run of the experiment's family had covered: the days after it no run had seen.
func (c *Checks) familyLastDay(experiment *experiments.Experiment, all []*experiments.Experiment) (latest pytime.Date, is bool) {
	for _, other := range all {
		if other.Family != experiment.Family {
			continue
		}
		for _, run := range other.Runs {
			request, err := c.Runs.RequestOf(run.Run)
			if err != nil {
				continue
			}
			if last, has := dayOf(request.Get("to")); has && (!is || last.After(latest)) {
				latest, is = last, true
			}
		}
	}
	return latest, is
}

// CandidateRefusal is why a run cannot be a forward check's candidate; "" when it can.
func (c *Checks) CandidateRefusal(run string) string {
	request, err := c.Runs.RequestOf(run)
	if err != nil {
		return "No backtest " + run
	}
	state, err := c.Runs.StateOf(run)
	if err != nil {
		return "No backtest " + run
	}
	if request.Get("kind") != "run" || pyjson.Truthy(request.Get("paper")) || pyjson.Truthy(request.Get("forward_of")) {
		return "A forward check judges a finished run of one combination: a sweep's cell made a run of its own first"
	}
	for _, key := range []string{"stress_of", "noise_of", "model_check_of"} {
		if pyjson.Truthy(request.Get(key)) {
			return "A stress or a model check judges another run: name the run it was made from"
		}
	}
	if state.Get("state") != string(backtests.Done) {
		return "Only a finished run can be judged on the days after it"
	}
	return ""
}

// Start starts a forward check of a concluded experiment's candidate. It is refused in words when ten run already, the
// experiment has one under way, the candidate is not one of its finished runs of one combination, its model cannot be
// drawn from, or it makes no more than random entries. by may be nil.
func (c *Checks) Start(ctx context.Context, experimentID, candidate string, by any) (*pyjson.Object, error) {
	c.prepare()
	c.working.Lock()
	defer c.working.Unlock()
	experiment, err := c.Journal.Get(experimentID)
	if errors.Is(err, experiments.ErrUnknown) {
		return nil, refuse.NotPossiblef("No experiment %s", experimentID)
	}
	if err != nil {
		return nil, err
	}
	if experiment.Verdict == "" {
		return nil, refuse.NotPossiblef("Only a concluded experiment's candidate is judged on the days after it")
	}
	if portfolios.IsID(candidate) {
		return c.startPortfolio(ctx, experiment, candidate, by)
	}
	if refusal := c.CandidateRefusal(candidate); refusal != "" {
		return nil, refuse.NotPossiblef("%s", refusal)
	}
	if !c.belongs(experiment, candidate) {
		return nil, refuse.NotPossiblef("Backtest %s is not one of experiment %s's runs", candidate, experimentID)
	}
	if err := c.room(experimentID); err != nil {
		return nil, err
	}
	model, err := c.models.Of(candidate)
	if err != nil {
		return nil, err
	}
	switch {
	case model == nil:
		return nil, refuse.NotPossiblef("Its candidate's results cannot be read")
	case !model.Usable:
		why := model.WhyNot
		if why == "" {
			why = "None"
		}
		return nil, refuse.NotPossiblef("Its candidate cannot be judged on later days: %s", why)
	case model.Test == nil:
		reference := model.Object().In("reference")
		clipped, _ := pyjson.Real(reference.Get("mean_clipped"))
		random, _ := pyjson.Real(reference.Get("h1_mean"))
		return nil, refuse.NotPossiblef("Its candidate makes %s %% a trade, no more than random entries (%s %%): later days "+
			"have no edge to judge", pynum.Signed(clipped, 2), pynum.Signed(random, 2))
	}
	all, err := c.Journal.Experiments()
	if err != nil {
		return nil, err
	}
	seen, has := c.familyLastDay(experiment, all)
	if last, is := dayOf(c.Runs.ReferenceOf(candidate).Get("last_day")); is && (!has || last.After(seen)) {
		seen, has = last, true
	}
	if !has {
		seen = pytime.DateOf(c.now().UTC())
	}
	return c.begin(experiment, candidate, seen, by, nil)
}

// room refuses a check when ten run already, or when the experiment has one under way.
func (c *Checks) room(experiment string) error {
	active := 0
	for _, entry := range c.entries() {
		if entry.Get("state") != Active {
			continue
		}
		active++
		if entry.Get("experiment") == experiment {
			return refuse.NotPossiblef("Experiment %s's candidate is being judged already", experiment)
		}
	}
	if active >= MaxActive {
		return refuse.NotPossiblef("%d forward checks run already: one must end, or be stopped, first", MaxActive)
	}
	return nil
}

// begin writes a check down, from the weekday after the last day that was seen. of is the portfolio it judges, nil for a run.
func (c *Checks) begin(experiment *experiments.Experiment, candidate string, seen pytime.Date, by any, of *pyjson.Object) (*pyjson.Object, error) {
	start := nextWeekday(seen)
	random := c.Random
	if random == nil {
		random = rand.Reader
	}
	word := make([]byte, 4)
	if _, err := io.ReadFull(random, word); err != nil {
		return nil, err
	}
	id := "f" + hex.EncodeToString(word)
	entry := pyjson.Obj(
		"id", id, "experiment", experiment.ID, "title", experiment.Title, "family", experiment.Family,
		"made_via", experiment.MadeVia, "candidate", candidate, "first_candidate", candidate,
		"start", start.String(), "state", Active, "started_at", c.stamp(), "by", by,
		"ended_at", nil, "why", nil, "last", nil, "judgement", nil, "path", []any{}, "days", []any{}, "said", nil,
		"history", []any{},
	)
	if of != nil {
		entry.Set(portfolioKey, of)
	}
	if err := c.add(id, entry); err != nil {
		return nil, err
	}
	if _, err := c.Journal.RecordForward(experiment.ID, id, "started",
		pyjson.Obj("candidate", candidate, "start", start.String())); err != nil {
		c.Log.Warn("The start of forward check " + id + " could not be written in the journal: " + err.Error())
	}
	c.announce(entry)
	c.Wake()
	return entry.Clone(), nil
}

// Stop ends a check at the operator's word: its run under way, if any, goes on and is let be.
func (c *Checks) Stop(id string) (*pyjson.Object, error) {
	c.prepare()
	c.working.Lock()
	defer c.working.Unlock()
	if !checkedID(id) {
		return nil, ErrUnknown
	}
	entry := c.entry(id)
	if entry == nil {
		return nil, ErrUnknown
	}
	if entry.Get("state") != Active {
		return nil, refuse.NotPossiblef("This forward check has ended already")
	}
	return c.end(id, endedStopped)
}

func (c *Checks) end(id, why string) (*pyjson.Object, error) {
	entry, err := c.change(id, func(entry *pyjson.Object) {
		entry.Set("state", ended).Set("ended_at", c.stamp()).Set("why", why)
	})
	if err != nil {
		return nil, err
	}
	judged := entry.In("judgement")
	trades := judged.Get("n")
	if !pyjson.Truthy(trades) {
		trades = 0
	}
	days := entry.List("days")
	if _, err := c.Journal.RecordForward(text(entry, "experiment"), id, "ended", pyjson.Obj(
		"why", why, "candidate", entry.Get("candidate"), "verdict", judged.Get("verdict"), "trades", trades,
		"cumulative", judged.Get("cumulative"), "days_tested", len(days))); err != nil {
		c.Log.Warn("The end of forward check " + id + " could not be written in the journal: " + err.Error())
	}
	c.tell(SaidLine(entry, nil, why))
	c.announce(entry)
	return entry, nil
}

func text(entry *pyjson.Object, key string) string { return pytext.Str(entry.Get(key)) }

// ── telling ──

func (c *Checks) announce(entry *pyjson.Object) {
	if c.Publish != nil {
		c.Publish("forward_check_changed", pyjson.Obj("check", entry.Get("id"), "experiment", entry.Get("experiment"),
			"state", entry.Get("state"), "verdict", entry.In("judgement").Get("verdict")))
	}
}

func (c *Checks) add(id string, entry *pyjson.Object) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	kept := c.read()
	kept.In("checks").Set(id, entry)
	return c.write(kept)
}

// tell says a line on Telegram without making anyone wait for it.
func (c *Checks) tell(line string) {
	if c.Notify != nil && line != "" {
		c.telling.Say(c.Log, "A forward check's line could not be said on Telegram", time.Minute, line, c.Notify)
	}
}

// Wait waits for what is being said on Telegram.
func (c *Checks) Wait() { c.telling.Wait() }

// ── reading them ──

// newestFirst are the checks, the active first, then the newest first.
func (c *Checks) newestFirst(entries []*pyjson.Object) []*pyjson.Object {
	started := func(entry *pyjson.Object) string {
		at, _ := entry.Get("started_at").(string)
		return at
	}
	slices.SortStableFunc(entries, func(a, b *pyjson.Object) int { return cmp.Compare(started(b), started(a)) })
	slices.SortStableFunc(entries, func(a, b *pyjson.Object) int {
		rank := func(entry *pyjson.Object) int {
			if entry.Get("state") == Active {
				return 0
			}
			return 1
		}
		return cmp.Compare(rank(a), rank(b))
	})
	return entries
}

// championOf are the live paper days a check kept, as the challenger board reads them.
func championOf(entry *pyjson.Object) []any {
	kept := entry.In("champion")
	found := []any{}
	for _, day := range slices.Sorted(maps.Keys(maps.Collect(kept.All()))) {
		found = append(found, []any{day, kept.Get(day)})
	}
	return found
}

// All are every check, the active first, the newest first, without its path and history.
func (c *Checks) All() []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, entry := range c.entries() {
		days := entry.List("days")
		short := entry.Clone()
		for _, key := range []string{"path", "history", "days", "champion"} {
			short.Delete(key)
		}
		for _, member := range short.In(portfolioKey).Objects("members") {
			member.Delete("days")
		}
		found = append(found, short.Set("days_tested", len(days)))
	}
	return c.newestFirst(found)
}

// Check is one check whole: its judgement with its path, the cone of its candidate's model, its history.
func (c *Checks) Check(id string) (*pyjson.Object, error) {
	c.prepare()
	if !checkedID(id) {
		return nil, ErrUnknown
	}
	entry := c.entry(id)
	if entry == nil {
		return nil, ErrUnknown
	}
	var model *edgewatch.Model
	if entry.In(portfolioKey) == nil {
		model = c.models.Kept(text(entry, "candidate"))
	}
	champion := championOf(entry)
	whole := entry.Clone()
	whole.Delete("champion")
	var cone, against any
	if model != nil {
		cone = model.Object().Get("cone")
	}
	if days := entry.List("days"); len(days) > 0 && entry.In(portfolioKey) == nil {
		against = record.Against(days, champion, record.Seed(id))
	}
	return whole.Set("model", edgeguard.Parts(model, "usable", "why_not", "reference", "test", "horizon")).
		Set("cone", cone).Set("against_live", against), nil
}

// Board is each check with days judged beside the live configuration's paper days of the same days: a run's alone, a
// portfolio's days being counted on the account and those on the turbo.
func (c *Checks) Board() []any {
	entries := slices.DeleteFunc(c.newestFirst(c.entries()), func(entry *pyjson.Object) bool { return entry.In(portfolioKey) != nil })
	for i, entry := range entries {
		entries[i] = entry.Clone().Set("champion", championOf(entry))
	}
	return record.Board(entries, nil)
}

// OfExperiments is the newest check of each experiment in short, what the journal's pages and tools show beside it.
func (c *Checks) OfExperiments() *pyjson.Object {
	found := &pyjson.Object{}
	for _, entry := range c.All() {
		experiment := text(entry, "experiment")
		// Python compares with a moment that its short form does not keep, so a later check in this order takes the place
		// of the one before whenever it says when it started.
		if found.Has(experiment) && !pyjson.Truthy(entry.Get("started_at")) {
			continue
		}
		judged := entry.In("judgement")
		trades := judged.Get("n")
		if !pyjson.Truthy(trades) {
			trades = 0
		}
		found.Set(experiment, pyjson.Obj(
			"id", entry.Get("id"), "state", entry.Get("state"), "why", entry.Get("why"), "candidate", entry.Get("candidate"),
			"start", entry.Get("start"), "verdict", judged.Get("verdict"), "trades", trades,
			"cumulative", judged.Get("cumulative"), "days_tested", entry.Get("days_tested")))
	}
	return found
}
