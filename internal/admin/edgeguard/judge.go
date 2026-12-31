package edgeguard

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/livecheck"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The tracks of an owner: WATA's real trades, and the paper days.
const (
	Real  = "real"
	Paper = "paper"
)

const (
	folder   = "edge_watch"
	saidFile = "said.json"
	// Fresh is how old judgements may be to be given again.
	Fresh = 30 * time.Second
	// openEvery and closedEvery are how often it judges while the market is open, and while it is not.
	openEvery   = 30 * time.Second
	closedEvery = 15 * time.Minute

	liveName = "the live trades"
)

// Watch judges each owner that has a reference run.
type Watch struct {
	Runs       *backtests.Runs
	Records    Records
	Rules      *pine.Rules
	ConfigPath string
	// Notify says something on Telegram, Publish tells the pages; each may be nil.
	Notify  func(ctx context.Context, text string) error
	Publish func(kind string, data *pyjson.Object)
	// Audit is the audit trail's file, "" to write none.
	Audit string
	Log   *slog.Logger
	// AuditLog is where a failure to write the audit trail is said.
	AuditLog *slog.Logger
	Now      func() time.Time

	models Models
	once   sync.Once
	// judging is held while one judges: the models of the paper runs' trades are its own.
	judging sync.Mutex
	paper   map[string]paperRun // a finished paper run's trades never change: read once

	last     sync.Mutex // guards what follows
	judged   *Judgements
	judgedAt time.Time
}

type paperRun struct {
	rows  []*pyjson.Object
	stale bool
}

func (w *Watch) folder() string { return filepath.Join(w.Runs.Folder, folder) }

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return pytime.Now()
}

func (w *Watch) prepare() {
	w.once.Do(func() {
		w.models = Models{Folder: filepath.Join(w.folder(), "models"), Runs: w.Runs}
		w.paper = map[string]paperRun{}
	})
}

// Track is an owner's judgement on one kind of its trades.
type Track struct {
	Judgement *edgewatch.Judgement
	Path      []any
	// Stale are the paper days made with older code.
	Stale []string
	// Where a real track starts, and its test.
	Since     pytime.Date
	StartedAt time.Time
	TestSince time.Time
	real      bool
}

// Object is the track whole, as the pages have it.
func (t *Track) Object() *pyjson.Object {
	o := t.Judgement.Object().Set("path", t.Path)
	if !t.real {
		return o.Set("stale_days", t.Stale)
	}
	return o.Set("since", t.Since.String()).Set("started_at", pytime.ISO(t.StartedAt)).
		Set("test_since", pytime.ISO(t.TestSince))
}

// Short is the track as the lists have it.
func (t *Track) Short() *pyjson.Object {
	stale := []string{}
	if !t.real {
		stale = t.Stale
	}
	return t.Judgement.Summary().Set("stale_days", stale)
}

// Entry is an owner's: the live trades', or a signal rule's.
type Entry struct {
	Owner       string
	Name, Mode  any
	Reference   *pyjson.Object // nil for a run that is gone
	since       any
	model       *edgewatch.Model
	Paper, Real *Track
}

// Main is the track that the owner's verdict is read on.
func (e *Entry) Main() (string, *Track) {
	if e.Real != nil {
		return Real, e.Real
	}
	return Paper, e.Paper
}

// tracks are those there are, the paper days first.
func (e *Entry) tracks() (names []string, tracks []*Track) {
	names, tracks = []string{Paper}, []*Track{e.Paper}
	if e.Real != nil {
		names, tracks = append(names, Real), append(tracks, e.Real)
	}
	return names, tracks
}

func (e *Entry) head() *pyjson.Object {
	var cone any
	if e.model != nil {
		cone = e.model.Object().Get("cone")
	}
	var reference any
	if e.Reference != nil {
		reference = e.Reference
	}
	return pyjson.Obj("owner", e.Owner, "name", e.Name, "mode", e.Mode, "reference", reference, "since", e.since,
		"model", Parts(e.model, "usable", "why_not", "reference", "test", "horizon"), "cone", cone)
}

// Object is the entry whole.
func (e *Entry) Object() *pyjson.Object {
	all := &pyjson.Object{}
	names, tracks := e.tracks()
	for i, name := range names {
		all.Set(name, tracks[i].Object())
	}
	main, track := e.Main()
	return e.head().Set("tracks", all).Set("main", main).Set("verdict", track.Judgement.Verdict)
}

// Short is the entry without its cone and its paths.
func (e *Entry) Short() *pyjson.Object {
	all := &pyjson.Object{}
	names, tracks := e.tracks()
	for i, name := range names {
		all.Set(name, tracks[i].Short())
	}
	main, track := e.Main()
	o := e.head()
	o.Delete("cone")
	return o.Set("main", main).Set("verdict", track.Judgement.Verdict).Set("tracks", all)
}

// Unwatched is a live rule that no reference of its own judges.
type Unwatched struct {
	ID   string
	Name any
}

// Judgements are every owner's, as judged at one moment. They are not changed once made.
type Judgements struct {
	Live      *Entry   // nil without a live reference
	Rules     []*Entry // each rule with a reference, by its id
	Unwatched []Unwatched
	At        time.Time
	GuardOn   bool
}

// Entries are those there are, the live trades' first.
func (j *Judgements) Entries() []*Entry {
	if j.Live == nil {
		return j.Rules
	}
	return append([]*Entry{j.Live}, j.Rules...)
}

// Rule is the entry of a rule, nil without one.
func (j *Judgements) Rule(id string) *Entry {
	for _, entry := range j.Rules {
		if entry.Owner == id {
			return entry
		}
	}
	return nil
}

func (j *Judgements) object(entry func(*Entry) *pyjson.Object) *pyjson.Object {
	var live any
	if j.Live != nil {
		live = entry(j.Live)
	}
	judged := &pyjson.Object{}
	for _, one := range j.Rules {
		judged.Set(one.Owner, entry(one))
	}
	unwatched := []any{}
	for _, one := range j.Unwatched {
		unwatched = append(unwatched, pyjson.Obj("id", one.ID, "name", one.Name))
	}
	return pyjson.Obj("live", live, "rules", judged, "unwatched", unwatched, "judged_at", pytime.ISO(j.At.UTC()),
		"guard", j.Guard())
}

// Guard is the state of the edge guard.
func (j *Judgements) Guard() *pyjson.Object {
	return pyjson.Obj("on", j.GuardOn, "least_trades", edgewatch.GuardLeastTrades)
}

// Object are the judgements whole.
func (j *Judgements) Object() *pyjson.Object { return j.object((*Entry).Object) }

// Listed are the judgements without their cones and paths: for the lists.
func (j *Judgements) Listed() *pyjson.Object { return j.object((*Entry).Short) }

func (w *Watch) config() (*pyjson.Object, error) { return jsonfile.Object(w.ConfigPath) }

// GuardOn says whether the edge guard may pause entries: risk_management.pause_when_edge_broken set to true.
func (w *Watch) GuardOn() (bool, error) {
	config, err := w.config()
	if err != nil {
		return false, err
	}
	return guardOn(config), nil
}

func guardOn(config *pyjson.Object) bool {
	for _, rule := range config.In("trade").Objects("rules") {
		if rule.Get("rule_type") == "risk_management" {
			return rule.In("rule_config").Get("pause_when_edge_broken") == true
		}
	}
	return false
}

// Judgements are every owner's, made again once older than maxAge.
func (w *Watch) Judgements(ctx context.Context, maxAge time.Duration) (*Judgements, error) {
	w.prepare()
	if found := w.fresh(maxAge); found != nil {
		return found, nil
	}
	w.judging.Lock()
	defer w.judging.Unlock()
	if found := w.fresh(maxAge); found != nil {
		return found, nil
	}
	judged, err := w.judge(ctx)
	if err != nil {
		return nil, err
	}
	w.last.Lock()
	defer w.last.Unlock()
	w.judged, w.judgedAt = judged, w.now()
	return judged, nil
}

func (w *Watch) fresh(maxAge time.Duration) *Judgements {
	w.last.Lock()
	defer w.last.Unlock()
	if w.judged != nil && w.now().Sub(w.judgedAt) < maxAge {
		return w.judged
	}
	return nil
}

// State is the last judgements (nil before the first) and how long ago they were made; it never judges.
func (w *Watch) State() (*Judgements, time.Duration) {
	w.last.Lock()
	defer w.last.Unlock()
	if w.judged == nil {
		return nil, 0
	}
	return w.judged, w.now().Sub(w.judgedAt)
}

// judging is what one judgement of every owner is made with.
type judging struct {
	zone      *time.Location
	live      *pyjson.Object // the live settings
	resumed   time.Time
	leaving   []string // the live rules judged apart
	realRows  map[string][]*pyjson.Object
	rowsKnown bool
}

// asWritten are settings as a run's file would give them once read, to be set beside one that was.
func asWritten(settings *pyjson.Object) *pyjson.Object {
	read, err := pyjson.Unmarshal(pyjson.MustMarshal(settings, pyjson.Style{}))
	if found, is := read.(*pyjson.Object); err == nil && is {
		return found
	}
	return &pyjson.Object{}
}

func (w *Watch) judge(ctx context.Context) (*Judgements, error) {
	config, err := w.config()
	if err != nil {
		return nil, err
	}
	with := judging{live: &pyjson.Object{}}
	if with.zone, err = hours.Zone(config); err != nil {
		return nil, err
	}
	if live, err := w.Runs.Live(nil); err != nil {
		w.Log.Warn("Edge Watch could not read the live settings: " + err.Error())
	} else {
		with.live = asWritten(live.Object())
	}
	references := w.Runs.References()
	loaded, err := w.Rules.Load()
	if err != nil {
		return nil, err
	}
	byID, own := map[string]*pine.Rule{}, map[string]*pine.Rule{}
	for i := range loaded.Rules {
		if rule := &loaded.Rules[i]; rule.ID != "" {
			byID[rule.ID] = rule
		}
	}
	judged := &Judgements{GuardOn: guardOn(config)}
	// Each real trade is judged once: a live rule with a reference judges its own positions, "live" the others.
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		switch rule := byID[id]; {
		case kept(rule, "mode") != "live":
		case references.Has(id):
			own[id] = rule
			with.leaving = append(with.leaving, id)
		default:
			judged.Unwatched = append(judged.Unwatched, Unwatched{ID: id, Name: kept(rule, "name")})
		}
	}
	if resumed, err := w.Records.ResumedAt(ctx); err == nil {
		with.resumed = resumed
	} else if !postgres.Failed(err) {
		return nil, err
	}
	if with.realRows, with.rowsKnown, err = w.rulesRows(ctx, own, with.leaving); err != nil {
		return nil, err
	}
	for _, owner := range slices.Sorted(maps.Keys(maps.Collect(references.All()))) {
		if owner != backtests.LivePaper && byID[owner] == nil {
			continue
		}
		entry, err := w.owner(ctx, owner, references.Text(owner), byID[owner], &with)
		if err != nil {
			w.Log.Warn("Edge Watch could not judge " + owner + ": " + err.Error())
			continue
		}
		if owner == backtests.LivePaper {
			judged.Live = entry
		} else {
			judged.Rules = append(judged.Rules, entry)
		}
	}
	named := map[string]bool{}
	for _, run := range references.All() {
		named[pytext.Str(run)] = true
	}
	w.models.Prune(named)
	judged.At = w.now()
	return judged, nil
}

// kept is a key of a rule as rules.json has it.
func kept(rule *pine.Rule, key string) any {
	if rule == nil {
		return nil
	}
	return rule.Kept.Get(key)
}

// Moment is a moment written by the services or the rules' store, in UTC when it says no zone; zero for none.
func Moment(value any) (time.Time, error) {
	if moment, is := value.(time.Time); is {
		return moment, nil
	}
	if !pyjson.Truthy(value) {
		return time.Time{}, nil
	}
	moment, _, err := pytime.Parse(pytext.Str(value))
	return moment, err
}

// dayOf is the day a written moment says, in its own offset; false for none.
func dayOf(value any) (pytime.Date, bool, error) {
	if !pyjson.Truthy(value) {
		return pytime.Date{}, false, nil
	}
	moment, _, err := pytime.Parse(pytext.Str(value))
	if err != nil {
		return pytime.Date{}, false, err
	}
	return pytime.DateOf(moment), true, nil
}

// dayStart is the start of a day of the trading timezone, in UTC.
func dayStart(day pytime.Date, zone *time.Location) time.Time {
	return day.Localize(0, 0, 0, zone).UTC()
}

// WentLiveAt is when a live rule went live, its last change of mode; zero for a rule that is not live.
func WentLiveAt(rule *pine.Rule) (time.Time, error) {
	if kept(rule, "mode") != "live" {
		return time.Time{}, nil
	}
	value := kept(rule, "mode_changed_at")
	if !pyjson.Truthy(value) {
		value = kept(rule, "created_at")
	}
	return Moment(value)
}

// RealStart is where a live rule's real track starts: the latest of the day after its reference's last day (nil without a
// tested day), the last change of what it runs and the moment it went live; zero when it has none.
func RealStart(rule *pine.Rule, since *pytime.Date, zone *time.Location) (time.Time, error) {
	var start time.Time
	if since != nil {
		start = dayStart(*since, zone)
	}
	changed, err := Moment(kept(rule, "run_changed_at"))
	if err != nil {
		return start, err
	}
	live, err := WentLiveAt(rule)
	if err != nil {
		return start, err
	}
	for _, moment := range []time.Time{changed, live} {
		if !moment.IsZero() && (start.IsZero() || moment.After(start)) {
			start = moment
		}
	}
	return start, nil
}

// rulesRows are the live rules' real positions closed since the earliest went live, by rule; false while the database is
// down.
func (w *Watch) rulesRows(ctx context.Context, own map[string]*pine.Rule, ids []string) (map[string][]*pyjson.Object, bool, error) {
	if len(own) == 0 {
		return nil, true, nil
	}
	var earliest time.Time
	for _, id := range ids {
		start, err := WentLiveAt(own[id])
		if err != nil {
			return nil, false, err
		}
		if !start.IsZero() && (earliest.IsZero() || start.Before(earliest)) {
			earliest = start
		}
	}
	if earliest.IsZero() {
		earliest = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	rows, err := w.Records.RulesClosedSince(ctx, ids, earliest)
	if postgres.Failed(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	found := map[string][]*pyjson.Object{}
	for _, row := range rows {
		id := pytext.Str(row.Get("rule_id"))
		found[id] = append(found[id], row)
	}
	return found, true, nil
}

// trade is one of a track: when it closed, as written, and what it made.
type trade struct {
	at     string
	result float64
}

// Path is a track's trades one after the other, each with what they made compounded so far.
func Path(at []string, results []float64) []any {
	level, walked := 1.0, []any{}
	for i, result := range results {
		level = float64(level * max(0, 1+float64(result/100)))
		walked = append(walked, pyjson.Obj("n", i+1, "at", at[i], "result", result,
			"cumulative", pynum.Round(float64((level-1)*100), 2)))
	}
	return walked
}

func split(trades []trade) (at []string, results []float64) {
	at, results = []string{}, []float64{}
	for _, one := range trades {
		at, results = append(at, one.at), append(results, one.result)
	}
	return at, results
}

// paperResults are an owner's paper trades since a day, in the order they closed, and the days made with older code.
func (w *Watch) paperResults(owner string, since pytime.Date) (at []string, results []float64, stale []string, err error) {
	var trades []trade
	stale = []string{}
	days := w.Runs.PaperIndex().In(owner)
	for _, day := range slices.Sorted(maps.Keys(maps.Collect(days.All()))) {
		run := days.Text(day)
		if run == "" {
			continue
		}
		date, err := pytime.ParseDate(day)
		if err != nil {
			return nil, nil, nil, err
		}
		if date.Before(since) {
			continue
		}
		read, known := w.paper[run]
		if !known {
			state, err := w.Runs.StateOf(run)
			if err != nil || state.Get("state") != string(backtests.Done) {
				continue
			}
			rows, err := w.Runs.Trades(run)
			if err != nil {
				continue
			}
			read = paperRun{rows: rows, stale: pyjson.Truthy(w.Runs.ReferenceOf(run).Get("stale"))}
			w.paper[run] = read
		}
		if len(read.rows) > 0 && read.stale {
			stale = append(stale, day)
		}
		for _, row := range read.rows {
			closed := row.In("exit").Get("filled_at")
			if result := row.Get("performance_percent"); result != nil && pyjson.Truthy(closed) {
				number, is := pyjson.Real(result)
				if !is {
					return nil, nil, nil, errNotANumber(result)
				}
				trades = append(trades, trade{pytext.Str(closed), number})
			}
		}
	}
	slices.SortStableFunc(trades, func(a, b trade) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.result, b.result))
	})
	at, results = split(trades)
	return at, results, stale, nil
}

// sinceStart are the closed positions' results from a moment on, in the order they closed, and those the test reads.
func sinceStart(rows []*pyjson.Object, start, testSince time.Time) (at []string, results, tested []float64, err error) {
	at, results, tested = []string{}, []float64{}, []float64{}
	for _, row := range rows {
		closed := row.Get("execution_time_close")
		moment, err := Moment(closed)
		if err != nil {
			return nil, nil, nil, err
		}
		if moment.IsZero() || moment.Before(start) {
			continue
		}
		result, is := pyjson.Real(row.Get("position_total_performance_percent"))
		if !is {
			return nil, nil, nil, errNotANumber(row.Get("position_total_performance_percent"))
		}
		results = append(results, result)
		if !moment.Before(testSince) {
			tested = append(tested, result)
		}
		if t, is := closed.(time.Time); is {
			at = append(at, pytime.Text(t.UTC()))
		} else {
			at = append(at, pytext.Str(closed))
		}
	}
	return at, results, tested, nil
}

// changedSince are the parts of a rule that its reference run was not made with, by their ids: none for a run that says
// nothing of the strategy it played.
func (w *Watch) changedSince(rule *pine.Rule, run string, settings *pyjson.Object, with *judging) ([]string, error) {
	request, err := w.Runs.RequestOf(run)
	if err != nil {
		return nil, err
	}
	if request.In("source").Get("kind") != "pine" {
		return nil, nil
	}
	history := with.live.Get("history_days")
	if history == nil { // the live settings were not read: nothing is said of the history
		history = settings.Get("history_days")
	}
	return livecheck.SameStrategy(rule.Kept, request, settings, history).Apart(), nil
}

// owner is one owner's judgement.
func (w *Watch) owner(ctx context.Context, owner, run string, rule *pine.Rule, with *judging) (*Entry, error) {
	reference := w.Runs.ReferenceOf(run)
	var model *edgewatch.Model
	if reference.Get("done") == true {
		var err error
		if model, err = w.models.Of(run); err != nil {
			return nil, err
		}
	}
	var after, since *pytime.Date
	if last := reference.Text("last_day"); last != "" {
		day, err := pytime.ParseDate(last)
		if err != nil {
			return nil, err
		}
		next := day.Add(1)
		after, since = &next, &next
	}
	if rule != nil {
		moments := []any{kept(rule, "run_changed_at")}
		if kept(rule, "mode") == "shadow" {
			moments = append(moments, kept(rule, "mode_changed_at"))
		}
		for _, moment := range moments {
			day, known, err := dayOf(moment)
			if err != nil {
				return nil, err
			}
			if known && (since == nil || day.After(*since)) {
				since = &day
			}
		}
	}
	differ, changed := []string{}, []string(nil)
	if reference != nil {
		settings, err := w.Runs.SettingsOf(run)
		if err != nil {
			return nil, err
		}
		differ = edgewatch.SettingsDiffer(settings, with.live)
		if rule != nil {
			if changed, err = w.changedSince(rule, run, settings, with); err != nil {
				return nil, err
			}
		}
	}
	entry := &Entry{Owner: owner, Name: kept(rule, "name"), Mode: kept(rule, "mode"), Reference: reference, model: model}
	if owner == backtests.LivePaper {
		entry.Name = liveName
	}
	at, results, stale := []string{}, []float64{}, []string{}
	if since != nil {
		entry.since = since.String()
		var err error
		if at, results, stale, err = w.paperResults(owner, *since); err != nil {
			return nil, err
		}
	}
	entry.Paper = &Track{Judgement: edgewatch.Judge(model, results, differ), Path: Path(at, results), Stale: stale}
	entry.Paper.Judgement.RuleDiffers = changed

	var start time.Time
	var rows []*pyjson.Object
	known := false
	switch {
	case owner == backtests.LivePaper && since != nil:
		start = dayStart(*since, with.zone)
		read, err := w.Records.ClosedSince(ctx, start, with.leaving)
		if err != nil && !postgres.Failed(err) {
			return nil, err
		}
		rows, known = read, err == nil
	case rule != nil && kept(rule, "mode") == "live":
		// Its positions are left out of the live trades': judged here, said not to be watched while its reference cannot
		// be drawn from.
		var err error
		if start, err = RealStart(rule, after, with.zone); err != nil {
			return nil, err
		}
		rows, known = with.realRows[owner], with.rowsKnown
	}
	if start.IsZero() || !known {
		return entry, nil
	}
	testSince := start
	if with.resumed.After(testSince) {
		testSince = with.resumed
	}
	at, results, tested, err := sinceStart(rows, start, testSince)
	if err != nil {
		return nil, err
	}
	entry.Real = &Track{
		Judgement: edgewatch.JudgeRestarted(model, results, tested, differ), Path: Path(at, results),
		Since: pytime.DateOf(start.In(with.zone)), StartedAt: start, TestSince: testSince, real: true,
	}
	entry.Real.Judgement.RuleDiffers = changed
	return entry, nil
}

func errNotANumber(value any) error {
	return &notANumber{pytext.ReprOf(value)}
}

type notANumber struct{ value string }

func (e *notANumber) Error() string { return "could not convert to float: " + e.value }
