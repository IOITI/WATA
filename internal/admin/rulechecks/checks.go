package rulechecks

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

const (
	testsKept   = 5
	runsAnHour  = 6
	mostQueued  = 20
	mostStatics = 500
	retryAfter  = time.Minute
	idleWait    = 5 * time.Second
	// checkerFree is what the checker process needs free beside the console, in MB: it is small, but a backtest may be
	// filling the container.
	checkerFree = 384
)

// Studies runs one Pine study at a time (package admin/studies).
type Studies interface {
	Study(ctx context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error)
	Busy() bool
}

// Checker reads sources (rulecheck.Checker). It is asked one thing at a time.
type Checker interface {
	RuleCheck(ctx context.Context, source string, libraries []rulecheck.Library, probe bool) (*rulecheck.Read, error)
	Versions() *pyjson.Object
	Stop()
}

// Settings are what the checks are made with.
type Settings struct {
	Folder  string // the Technical Analysis folder
	Scripts *pine.Scripts
	Rules   *pine.Rules
	Studies Studies // nil where the console has none: no run test then
	Checker Checker
	LockBox func() *experiments.LockBox // the days a test asked without its days leaves out; nil for none
	Memory  func() (process.Usage, bool)
	Now     func() time.Time
	Log     *slog.Logger
}

// source is what a report is made of: what it is about, its source and its libraries.
type source struct {
	about     *pyjson.Object
	text      string
	libraries []rulecheck.Library
}

func (s source) digest() string { return rulecheck.Digest(s.text, s.libraries) }

// job is a run test asked.
type job struct {
	key             string
	about, settings *pyjson.Object
	text            string // of a LuxAlgo source
	askedAt         string
}

// Checks are the reports, and what is asked of them.
type Checks struct {
	Settings
	Store *Store

	asking sync.Mutex // held while the checker is asked

	mu       sync.Mutex
	versions *pyjson.Object // the checker's, once it has started
	statics  queue[source]
	tests    queue[*job]
	testing  *job
	done     []time.Time
	refusal  *pyjson.Object // of the last run test a study refused
	wake     chan struct{}

	background sync.WaitGroup
}

// New are the checks of a Technical Analysis folder.
func New(settings Settings) *Checks {
	if settings.Now == nil {
		settings.Now = pytime.Now
	}
	if settings.Memory == nil {
		settings.Memory = process.Kernel{}.ContainerMemory
	}
	return &Checks{Settings: settings, Store: NewStore(settings.Folder), wake: make(chan struct{}, 1)}
}

// queue keeps what waits in the order it was asked, each once.
type queue[T any] struct {
	keys  []string
	items map[string]T
}

func (q *queue[T]) len() int { return len(q.keys) }

func (q *queue[T]) has(key string) bool { _, is := q.items[key]; return is }

func (q *queue[T]) add(key string, item T) {
	if q.items == nil {
		q.items = map[string]T{}
	}
	if !q.has(key) {
		q.keys = append(q.keys, key)
	}
	q.items[key] = item
}

func (q *queue[T]) pop() (key string, item T) {
	key, q.keys = q.keys[0], q.keys[1:]
	item = q.items[key]
	delete(q.items, key)
	return key, item
}

func (q *queue[T]) clear() { q.keys, q.items = nil, nil }

func (c *Checks) stamp() string { return c.Now().UTC().Format(pytime.Zulu) }

// Available says whether a run test can be asked: it is a Pine study.
func (c *Checks) Available() bool { return c.Studies != nil }

func (c *Checks) librariesOf(pins []pine.Pin) ([]rulecheck.Library, error) {
	libraries := make([]rulecheck.Library, len(pins))
	for i, pin := range pins {
		text, err := c.Scripts.Source(pin.ID, pin.Version)
		if err != nil {
			return nil, err
		}
		libraries[i] = rulecheck.Library{ID: pin.ID, Name: pin.Name, Version: pin.Version, Source: text}
	}
	return libraries, nil
}

func aboutScript(id string, version int) *pyjson.Object {
	return pyjson.Obj("script", pyjson.Obj("id", id, "version", version))
}

// ofSaved is a saved version (the current one for 0), its libraries as a rule made of it now would pin them; nil for a
// library.
func (c *Checks) ofSaved(id string, version int) (*source, error) {
	script, err := c.Scripts.Script(id)
	if err != nil {
		return nil, err
	}
	if version == 0 {
		version = script.Version
	}
	text, err := c.Scripts.Source(script.ID, version)
	if err != nil {
		return nil, err
	}
	facts, err := pine.ReadFacts(text)
	if err != nil {
		return nil, err
	}
	if facts.Kind == pine.Library {
		return nil, nil
	}
	pins, err := c.Rules.LibrariesOf(facts, script.Name)
	if errors.Is(err, pine.ErrInvalid) {
		// A library it imports is not in WATA: the check says so, on the script alone.
		pins = nil
	} else if err != nil {
		return nil, err
	}
	libraries, err := c.librariesOf(pins)
	if err != nil {
		return nil, err
	}
	return &source{aboutScript(script.ID, version), text, libraries}, nil
}

// ofPins is a rule as it runs: its script's version, and its libraries at the versions it pins.
func (c *Checks) ofPins(rule *pine.Rule) (*source, error) {
	text, err := c.Scripts.Source(rule.Script.ID, rule.Script.Version)
	if err != nil {
		return nil, err
	}
	libraries, err := c.librariesOf(rule.Libraries)
	if err != nil {
		return nil, err
	}
	return &source{aboutScript(rule.Script.ID, rule.Script.Version), text, libraries}, nil
}

func (c *Checks) fresh(entry *pyjson.Object) bool {
	c.mu.Lock()
	known := c.versions.Get("rule_check")
	c.mu.Unlock()
	return known == nil || pyjson.Equal(entry.In("static").In("check").Get("version"), known)
}

// static is what the checker reads in a source.
func (c *Checks) static(ctx context.Context, of source) (*pyjson.Object, error) {
	c.asking.Lock()
	defer c.asking.Unlock()
	if found, known := c.Memory(); known && float64(found.Limit-found.Used)/(1<<20) < checkerFree {
		return nil, refuse.NotPossiblef("The admin is short of memory for the rule check now: a backtest is running")
	}
	read, err := c.Checker.RuleCheck(ctx, of.text, of.libraries, false)
	c.mu.Lock()
	c.versions = c.Checker.Versions()
	c.mu.Unlock()
	switch {
	case errors.Is(err, rulecheck.ErrNoChecker):
		return nil, &refuse.Error{Kind: refuse.NotPossible, Said: err.Error(), Cause: err}
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.As(err, new(*runner.Down)):
		// It ended, or took too long: a failure, not a check there is none of. Going live reads this, and must not pass
		// over a script that brings the checker down.
		return nil, err
	case err != nil:
		return nil, refuse.NotPossiblef("The checker did not answer: %s", err)
	}
	return pyjson.Obj("check", read.Check, "tradingview_rules", read.TradingView), nil
}

// entry is the report of a source, its static part made now when it has none, or one of an older check.
func (c *Checks) entry(ctx context.Context, of source, static *pyjson.Object) (*pyjson.Object, error) {
	digest := of.digest()
	kept := c.Store.Get(digest)
	if kept != nil && static == nil && c.fresh(kept) {
		return kept, nil
	}
	made := static
	if made == nil {
		var err error
		if made, err = c.static(ctx, of); err != nil {
			return nil, err
		}
	}
	entry, tests := &pyjson.Object{}, []any{}
	if kept != nil {
		entry = kept.Clone()
		if found := kept.List("tests"); len(found) > 0 {
			tests = found
		}
	}
	entry.Set("digest", digest).Set("about", of.about).Set("static", made).Set("static_at", c.stamp()).Set("tests", tests)
	return entry, c.Store.Put(entry)
}

func (c *Checks) wakeUp() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Checks) want(of source) {
	digest := of.digest()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.statics.has(digest) && c.statics.len() < mostStatics {
		c.statics.add(digest, of)
		c.wakeUp()
	}
}

// Noticed keeps the report of a source read elsewhere: made in the background when static (what a check study already
// read in it) is nil.
func (c *Checks) Noticed(about *pyjson.Object, text string, libraries []rulecheck.Library, static *pyjson.Object) {
	of := source{about, text, libraries}
	if static == nil {
		c.want(of)
		return
	}
	c.background.Go(fault.Guarded(c.Log, "A rule check was not kept", func() {
		if _, err := c.entry(context.Background(), of, static); err != nil {
			c.Log.Warn("A rule check was not kept: " + err.Error())
		}
	}))
}

// NoticedVersion has the report of a version saved (the current one for 0) made in the background.
func (c *Checks) NoticedVersion(id string, version int) {
	found, err := c.ofSaved(id, version)
	if err != nil {
		said := "None"
		if version != 0 {
			said = strconv.Itoa(version)
		}
		c.Log.Error("The rule check of "+id+" v"+said+" could not be asked", "error", err)
		return
	}
	if found != nil {
		c.want(*found)
	}
}

// OfVersion is the whole report of a saved version, made when it has none; nil for a library.
func (c *Checks) OfVersion(ctx context.Context, id string, version int) (*pyjson.Object, error) {
	found, err := c.ofSaved(id, version)
	if err != nil || found == nil {
		return nil, err
	}
	entry, err := c.entry(ctx, *found, nil)
	if err != nil {
		return nil, err
	}
	return View(entry, nil), nil
}

// OfLuxAlgo is the whole report of a LuxAlgo indicator's source.
func (c *Checks) OfLuxAlgo(ctx context.Context, slug, text string) (*pyjson.Object, error) {
	entry, err := c.entry(ctx, source{pyjson.Obj("luxalgo", slug), text, nil}, nil)
	if err != nil {
		return nil, err
	}
	return View(entry, nil), nil
}

// LuxAlgoSummary is what the Library's cards say of an indicator: its newest report, never made here.
func (c *Checks) LuxAlgoSummary(slug string) *pyjson.Object {
	return Summary(c.Store.OfLuxAlgo(slug), nil)
}

// matching is the newest run test of a report made as a rule runs: its asset, side, bars, inputs and history.
func matching(entry *pyjson.Object, rule *pine.Rule) *pyjson.Object {
	asset := rule.Asset.Provider + "/" + rule.Asset.Key
	inputs := &pyjson.Object{}
	for _, one := range rule.Kept.Objects("inputs") {
		inputs.Set(one.Text("id"), one.Get("value"))
	}
	for _, test := range entry.Objects("tests") {
		settings := test.In("settings")
		used := settings.In("inputs")
		if used == nil {
			used = &pyjson.Object{}
		}
		history := rule.Kept.Get("history_days")
		if settings.Get("rule") == rule.ID && settings.Get("asset") == asset && settings.Get("side") == rule.Kept.Get("side") &&
			pyjson.Equal(settings.Get("bars"), rule.Kept.Get("bars")) && pyjson.Equal(used, inputs) &&
			(history == nil || pyjson.Equal(settings.Get("history_days"), history)) {
			return test
		}
	}
	return nil
}

func untested(entry *pyjson.Object) *pyjson.Object { return entry.Clone().Set("tests", []any{}) }

// ofRule is a rule's report and the run test made as it runs, nil when there is none.
func (c *Checks) ofRule(ctx context.Context, rule *pine.Rule) (entry, test *pyjson.Object, err error) {
	of, err := c.ofPins(rule)
	if err != nil {
		return nil, nil, err
	}
	entry, err = c.entry(ctx, *of, nil)
	if err != nil {
		return nil, nil, err
	}
	return entry, matching(entry, rule), nil
}

// OfRule is a rule's report: its pins' static part, and the newest run test made as it runs, as_rule false when there
// is none (another test may be shown).
func (c *Checks) OfRule(ctx context.Context, rule *pine.Rule) (*pyjson.Object, error) {
	entry, test, err := c.ofRule(ctx, rule)
	if err != nil {
		return nil, err
	}
	return View(entry, test).Set("as_rule", test != nil), nil
}

// SummaryOfRule is what going live reads of a rule's script: its report's verdict, worst finding, and whether tested as
// it runs.
func (c *Checks) SummaryOfRule(ctx context.Context, rule *pine.Rule) (*pyjson.Object, error) {
	entry, test, err := c.ofRule(ctx, rule)
	if err != nil {
		return nil, err
	}
	of := entry
	if test == nil {
		of = untested(entry)
	}
	return Summary(of, test).Set("as_rule", test != nil), nil
}

// ForReadiness is SummaryOfRule as going live reads it: nil where it cannot be read here (no checker, the memory short).
func (c *Checks) ForReadiness(ctx context.Context, rule *pine.Rule) (*pyjson.Object, error) {
	found, err := c.SummaryOfRule(ctx, rule)
	if refuse.Is(err, refuse.NotPossible) {
		c.Log.Warn("The rule check of " + rule.ID + " could not be read for its readiness: " + err.Error())
		return nil, nil
	}
	return found, err
}

// Summaries are the summary of every script's newest version, and of every version a rule pins: from what is kept, the
// missing ones asked in the background.
func (c *Checks) Summaries(ctx context.Context) (*pyjson.Object, error) {
	loaded, err := c.Rules.Load()
	if err != nil {
		return nil, err
	}
	report := func(of *source) *pyjson.Object {
		kept := c.Store.Get(of.digest())
		if kept == nil || !c.fresh(kept) {
			c.want(*of)
		}
		return kept
	}
	scripts, rules := &pyjson.Object{}, &pyjson.Object{}
	for _, script := range c.Scripts.All() {
		if script.Kind == pine.Library {
			continue
		}
		found, err := c.ofSaved(script.ID, script.Version)
		if err != nil || found == nil {
			continue
		}
		var said any
		if kept := report(found); kept != nil {
			version, _ := found.about.In("script").Get("version").(int)
			said = Summary(kept, nil).Set("version", version)
		}
		scripts.Set(script.ID, said)
	}
	for i := range loaded.Rules {
		rule := &loaded.Rules[i]
		of, err := c.ofPins(rule)
		if err != nil {
			continue
		}
		var said any
		if kept := report(of); kept != nil {
			test := matching(kept, rule)
			read := kept
			if test == nil {
				read = untested(kept)
			}
			said = Summary(read, test).Set("as_rule", test != nil)
		}
		rules.Set(rule.ID, said)
	}
	return pyjson.Obj("scripts", scripts, "rules", rules, "state", c.State()), nil
}

// Ask asks for a run test: of a saved version (about {"script"}), a rule as it runs ({"rule"}) or a LuxAlgo source
// ({"luxalgo"}, its text). Each waits once, 20 at most; it gives where they stand then: the lock keeps the one asked from
// being taken before.
func (c *Checks) Ask(about, settings *pyjson.Object, text string) (*pyjson.Object, error) {
	if !c.Available() {
		return nil, refuse.NotPossiblef("The run test is a Pine study, which this admin does not run")
	}
	key := string(pyjson.MustMarshal([]any{about, settings}, pyjson.Style{SortKeys: true}))
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enqueue(&job{key: key, about: about, settings: settings, text: text, askedAt: c.stamp()}); err != nil {
		return nil, err
	}
	return c.state(), nil
}

// enqueue has a run test wait, once. The caller holds the lock.
func (c *Checks) enqueue(asked *job) error {
	if c.tests.has(asked.key) || (c.testing != nil && c.testing.key == asked.key) {
		return nil
	}
	if c.tests.len() >= mostQueued {
		return refuse.NotPossiblef("%d run tests wait already: ask again once some are done", mostQueued)
	}
	c.tests.add(asked.key, asked)
	c.wakeUp()
	return nil
}

// doneThisHour is how many run tests ended in the last hour. The caller holds the lock.
func (c *Checks) doneThisHour() int {
	hourAgo := c.Now().Add(-time.Hour)
	c.done = slices.DeleteFunc(c.done, func(at time.Time) bool { return !at.After(hourAgo) })
	return len(c.done)
}

// State is that of the run tests.
func (c *Checks) State() *pyjson.Object {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state()
}

func (c *Checks) state() *pyjson.Object {
	queued := []any{}
	for _, key := range c.tests.keys {
		one := c.tests.items[key]
		queued = append(queued, pyjson.Obj("about", one.about, "settings", one.settings, "asked_at", one.askedAt))
	}
	var testing, refusal any
	if c.testing != nil {
		testing = pyjson.Obj("about", c.testing.about, "settings", c.testing.settings)
	}
	if c.refusal != nil {
		refusal = c.refusal
	}
	return pyjson.Obj("available", c.Available(), "queued", queued, "testing", testing, "this_hour", c.doneThisHour(),
		"an_hour", runsAnHour, "checking", c.statics.len(), "last_refusal", refusal)
}

// avoid are the days of the research lock box, which a test asked without its days leaves out.
func (c *Checks) avoid() []any {
	if c.LockBox == nil {
		return []any{}
	}
	box := c.LockBox()
	if box == nil {
		return []any{}
	}
	object := box.Object()
	return []any{[]any{object.Get("from"), object.Get("to")}}
}

// request is what the study is asked for a job.
func (c *Checks) request(asked *job) *pyjson.Object {
	request := &pyjson.Object{}
	if rule := asked.about.Get("rule"); rule != nil {
		request.Set("rule", rule)
	} else {
		if asked.about.Has("luxalgo") {
			request.Set("source", asked.text).Set("name", asked.about.Get("luxalgo"))
		} else {
			request.Set("script", asked.about.In("script").Clone())
		}
		request.Set("asset", asked.settings.Get("asset")).Set("side", asked.settings.Get("side")).
			Set("bars", barsText(asked.settings.In("bars"))).Set("inputs", asked.settings.Get("inputs")).
			Set("history_days", asked.settings.Get("history_days"))
	}
	return request.Set("avoid", c.avoid())
}

// test runs a job and keeps what it found.
func (c *Checks) test(ctx context.Context, asked *job) error {
	var found *source
	var err error
	switch about := asked.about; {
	case about.Has("rule"):
		rule, missing := c.Rules.Rule(about.Text("rule"))
		if missing != nil {
			return missing
		}
		found, err = c.ofPins(&rule)
	case about.Has("luxalgo"):
		found = &source{pyjson.Obj("luxalgo", about.Get("luxalgo")), asked.text, nil}
	default:
		script := about.In("script")
		version, _ := pyjson.Whole(script.Get("version"))
		found, err = c.ofSaved(script.Text("id"), int(version))
	}
	if err != nil || found == nil {
		return err
	}
	answer, err := c.Studies.Study(ctx, "rule", c.request(asked))
	if err != nil {
		return err
	}
	if !pyjson.Truthy(answer.Get("ok")) {
		refusal := pyjson.Obj("about", asked.about, "message", answer.In("error").Get("message"), "at", c.stamp())
		c.mu.Lock()
		c.refusal = refusal
		c.mu.Unlock()
		return nil
	}
	c.mu.Lock()
	c.refusal = nil
	c.mu.Unlock()
	return c.keep(ctx, *found, answer, asked.settings)
}

// keep keeps a run test's answer with its report, by the settings it ran with: the newest of each, 5 in all.
func (c *Checks) keep(ctx context.Context, of source, answer, asked *pyjson.Object) error {
	tested := answer.In("tested")
	entry, err := c.entry(ctx, of, answer.In("static"))
	if err != nil || tested == nil {
		return err
	}
	settings := &pyjson.Object{}
	if asked != nil {
		settings = asked.Clone()
	}
	if made := tested.In("settings"); made != nil {
		for key, value := range made.All() {
			if value != nil {
				settings.Set(key, value)
			}
		}
	}
	tests := []any{pyjson.Obj("settings", settings, "at", c.stamp(), "tested", tested)}
	for _, one := range entry.Objects("tests") {
		if !pyjson.Equal(one.Get("settings"), settings) && len(tests) < testsKept {
			tests = append(tests, one)
		}
	}
	return c.Store.Put(entry.Clone().Set("tests", tests))
}

// KeepAnswer keeps a run test of a saved version made elsewhere (Claude's pine_rule_check) for its page.
func (c *Checks) KeepAnswer(ctx context.Context, id string, version int, answer *pyjson.Object) error {
	found, err := c.ofSaved(id, version)
	if err != nil || found == nil || !pyjson.Truthy(answer.Get("ok")) {
		return err
	}
	return c.keep(ctx, *found, answer, nil)
}

// Run makes what the sources say, first, as asked; then the run tests, one at a time while no study runs. It returns
// once ctx ends.
func (c *Checks) Run(ctx context.Context) {
	pause := func(long time.Duration) {
		timer := time.NewTimer(long)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
	}
	for ctx.Err() == nil {
		c.mu.Lock()
		if c.statics.len() > 0 {
			digest, of := c.statics.pop()
			c.mu.Unlock()
			err := fault.Try(func() error { _, err := c.entry(ctx, of, nil); return err })
			switch {
			case err == nil || ctx.Err() != nil:
			case errors.Is(err, rulecheck.ErrNoChecker):
				// Not built here: nothing to wait for.
				c.Log.Warn("No rule check is made: " + err.Error())
				c.mu.Lock()
				c.statics.clear()
				c.mu.Unlock()
			case refuse.Is(err, refuse.NotPossible):
				c.Log.Info("A rule check waits: " + err.Error())
				c.mu.Lock()
				c.statics.add(digest, of)
				c.mu.Unlock()
				pause(retryAfter)
			default:
				c.Log.Error("A rule check failed", "error", fault.Told(err))
			}
			continue
		}
		if c.tests.len() == 0 {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-c.wake:
			}
			continue
		}
		spent := c.doneThisHour() >= runsAnHour
		c.mu.Unlock()
		if busy := c.Studies.Busy(); busy {
			pause(idleWait)
			continue
		} else if spent {
			pause(retryAfter)
			continue
		}
		c.mu.Lock()
		key, asked := c.tests.pop()
		c.testing = asked
		c.mu.Unlock()
		err := fault.Try(func() error { return c.test(ctx, asked) })
		c.mu.Lock()
		c.testing = nil
		switch {
		case err == nil:
			c.done = append(c.done, c.Now())
		case ctx.Err() != nil:
		case refuse.Is(err, refuse.NotPossible):
			// The studies busy or out of room: tried again later.
			c.Log.Info("A run test waits: " + err.Error())
			c.tests.add(key, asked)
			c.mu.Unlock()
			pause(retryAfter)
			continue
		default:
			c.Log.Error("A run test failed", "error", fault.Told(err))
		}
		c.mu.Unlock()
	}
}

// Close stops the checker, once what was being kept is.
func (c *Checks) Close() {
	c.background.Wait()
	c.asking.Lock()
	defer c.asking.Unlock()
	c.Checker.Stop()
}
