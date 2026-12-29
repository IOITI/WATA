package backtests

import (
	"cmp"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/assumed"
	"github.com/IOITI/wata/internal/admin/configurations"
	"github.com/IOITI/wata/internal/pyjson"
)

// known is what was read of the runs that does not change: a sweep's grid while its file stays as it was, and what
// decides a run's configuration, which is never written again once it was asked for.
type known struct {
	mu         sync.Mutex
	grids      map[string]keptGrid
	identities map[string]identity
}

type keptGrid struct {
	written time.Time
	grid    *pyjson.Object
}

// identity is what a run is of: its own configuration, "" for a day on paper or for settings that cannot be read, its
// strategy, and the run it was made from, "" for none.
type identity struct {
	own, strategy, base string
	rules               []OwnRule // those that only a backtest has
}

func newKnown() known {
	return known{grids: map[string]keptGrid{}, identities: map[string]identity{}}
}

// Get is a run whole: what was asked of it, its settings, what it found, and how it goes while it is made.
func (r *Runs) Get(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	return r.whole(run, r.standing(run)), nil
}

func (r *Runs) whole(run folder, stands standing) *pyjson.Object {
	of := r.described(run, stands)
	var progress, summary any
	lines := []string{}
	switch State(stands.status.Text("state")) {
	case Running:
		progress, lines = read(run.file(progressFile)), tail(run.file(outputFile), linesShown)
	case Failed:
		lines = tail(run.file(outputFile), linesShown)
	case Done:
		summary = read(run.file(summaryFile))
	}
	return of.Set("request", orElse(read(run.file(requestFile)), &pyjson.Object{})).
		Set("settings", orElse(read(run.file(settingsFile)), &pyjson.Object{})).
		Set("summary", summary).Set("progress", progress).Set("lines", lines)
}

// Listed is a run as the list describes it: what was asked of it, where it stands, and the figures at its head.
func (r *Runs) Listed(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	return r.described(run, r.standing(run)), nil
}

// Filter chooses runs: by who asked for them, by the experiment they are of, by the script they ran, whichever version.
// What it leaves empty is not looked at.
type Filter struct{ Maker, Experiment, Script string }

func (f Filter) takes(request *pyjson.Object) bool {
	return (f.Maker == "" || request.Get("made_by") == f.Maker) &&
		(f.Experiment == "" || request.Get("experiment") == f.Experiment) &&
		(f.Script == "" || request.In("source").In("rule").In("script").Get("id") == f.Script)
}

// IDs are the runs chosen, the newest first. The days on paper have a place of their own.
func (r *Runs) IDs(chosen Filter) []string {
	onPaper, ids := r.onPaper(), []string{}
	for _, run := range r.newest() {
		if !onPaper[run.id()] && (chosen == Filter{} || chosen.takes(run.request())) {
			ids = append(ids, run.id())
		}
	}
	return ids
}

// List describes the runs chosen, the newest first, so many of them from a place on.
func (r *Runs) List(chosen Filter, from, most int) []*pyjson.Object {
	ids := r.IDs(chosen)
	ids = ids[min(max(from, 0), len(ids)):]
	ids = ids[:min(max(most, 0), len(ids))]
	runs := make([]*pyjson.Object, 0, len(ids))
	for _, id := range ids {
		if run, err := r.Listed(id); err == nil { // or it was removed meanwhile
			runs = append(runs, run)
		}
	}
	return runs
}

// standing is where a run is: its status, and its place in the line, 0 when it does not wait.
type standing struct {
	status *pyjson.Object
	place  int
}

// standing reads both at once, for a run that starts or ends meanwhile.
func (r *Runs) standing(run folder) standing {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	return r.line.standing(run)
}

// join puts a run at the end of the line, and gives how it stands there.
func (l *line) join(run folder, madeBy, family string) standing {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.waiting = append(l.waiting, place{run.id(), madeBy, family})
	return l.standing(run)
}

// standing is a run's in the line. One that is said to be made and is not there was cut. The lock is held.
func (l *line) standing(run folder) standing {
	status := run.status()
	if status.Get("state") == string(Running) && l.beingMade(run.id()) == nil {
		status = status.Clone().Set("state", string(Interrupted))
	}
	return standing{status, slices.Index(l.inTurn(), run.id()) + 1}
}

func placeOrNull(place int) any {
	if place == 0 {
		return nil
	}
	return place
}

// StateOf is where a run stands, without its results: its state, its place in the line, and how far it is while it is
// made.
func (r *Runs) StateOf(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	stands := r.standing(run)
	status := stands.status
	var progress any
	if status.Get("state") == string(Running) {
		progress = read(run.file(progressFile))
	}
	return pyjson.Obj(
		"id", id, "state", status.Get("state"), "error", status.Get("error"), "position", placeOrNull(stands.place), "progress", progress,
	), nil
}

// orElse is a value that says something, and else what stands for it.
func orElse(value, otherwise any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return otherwise
}

// orNothing is an object as a value of another: null when there is none.
func orNothing(object *pyjson.Object) any {
	if object == nil {
		return nil
	}
	return object
}

func (r *Runs) described(run folder, stands standing) *pyjson.Object {
	id, request, status := run.id(), run.request(), stands.status
	var summary *pyjson.Object
	if status.Get("state") == string(Done) {
		summary = run.object(summaryFile)
	}
	var grid any
	if summary != nil && request.Get("kind") == "sweep" {
		grid = orNothing(r.gridOf(run))
	}
	source := request.In("source")
	rule := source.In("rule")
	var script any
	if pinned := rule.In("script"); pinned.Len() > 0 {
		script = pyjson.Obj("id", pinned.Get("id"), "version", pinned.Get("version"), "name", rule.Get("name"))
	}
	from := orElse(source.Get("from_rule"), nil)
	if from == nil && source.Get("kind") == raisedSource { // a run of a rule's own signals
		from = orElse(source.Get("rule"), &pyjson.Object{})
	}
	var nightly any
	if of := request.In(nightlyKey); of.Len() > 0 {
		nightly = pyjson.Obj("configuration", of.Get("configuration"), "on", r.Configurations.NightlyOn(of.Text("configuration")))
	}
	of := pyjson.Obj(
		"id", id,
		"kind", request.Get("kind"),
		"name", request.Get("name"),
		"tags", orElse(request.Get("tags"), []any{}),
		"favourite", pyjson.Truthy(request.Get("favourite")),
		"from", request.Get("from"),
		"to", request.Get("to"),
		"indice", request.Get("indice"),
		"source", pyjson.Obj("kind", source.Get("kind"), "script", script, "from_rule", from, "signals", source.Get("signals")),
		"chart", request.Get("chart"),
		"changes", orElse(request.Get("changes"), &pyjson.Object{}),
		"stress_of", request.Get("stress_of"),
		"noise_of", request.Get("noise_of"),
		"model_check_of", request.Get("model_check_of"),
		"turbos", orElse(request.Get("turbos"), recorded),
		"paper", request.Get("paper"),
		"made_by", request.Get("made_by"),
		"made_via", request.Get("made_via"),
		"experiment", request.Get("experiment"),
		"forward_of", request.Get("forward_of"),
		"forward", orNothing(request.In(forwardKey)),
		"calibrated_of", request.Get("calibrated_of"),
		"calibrated", orNothing(request.In(calibratedKey)),
		"decomposes", request.Get("decomposes"),
		"remade_from", request.Get("remade_from"),
		"remade_by", run.object(remadeFile).Get("by"),
		"configuration", pyjson.TextOrNull(r.ConfigurationOf(id)),
		"nightly", nightly,
		"status", status,
		"headline", headline(summary, grid),
		"position", placeOrNull(stands.place),
	)
	if size := request.Get(sizesKey); pyjson.Truthy(size) {
		of.Set(sizesKey, size)
	}
	if switched := request.In(switchedKey); switched.Len() > 0 {
		of.Set(switchedOfKey, request.Get(switchedOfKey)).Set(switchedKey, switched)
	}
	if owned := r.identityOf(run).rules; len(owned) > 0 {
		// WATA does not trade by them: whoever reads its result is told, and of what it rests on that nobody recorded.
		of.Set("own_rules", namesOf(owned)).Set("assumed", assumed.Objects(assumedOf(owned)...))
	}
	if summary == nil {
		return of
	}
	of.Set("stale", summary.In("made_with").Get("code") != r.Code)
	if pyjson.Truthy(request.Get("experiment")) && request.Get("kind") == "run" {
		// What the experiment journal adds to it, once it was worked out, which this asks for.
		research := r.keptResearch(id)
		if research == nil {
			r.wantResearch(id)
		}
		of.Set("research", orNothing(research))
	}
	return of
}

// headline are the figures of a finished run that the list shows, and that its verdict is read from: those that a run's
// page reads in the whole summary. It is null without a summary.
func headline(summary *pyjson.Object, grid any) any {
	if summary.Len() == 0 {
		return nil
	}
	figures, against := summary.In("figures"), summary.In("against_random")
	return pyjson.Obj(
		"total_percent", figures.Get("total_percent"),
		"trades", figures.Get("trades"),
		"win_rate", figures.Get("win_rate"),
		"worst_drawdown", figures.Get("worst_drawdown"),
		"sample", figures.Get("sample"),
		"beaten", against.Get("beaten"),
		"days_tested", summary.In("days").Get("tested"),
		"profit_loss", summary.In("money").Get("profit_loss"),
		"cells", summary.Get("cells"),
		"days", figures.Get("days"),
		"repetitions", against.Get("repetitions"),
		"edge", summary.Get("edge"),
		"pbo", some(summary.Get("pbo"), "probability"),
		"deflated_sharpe", some(summary.Get("deflated_sharpe"), "probability", "trials"),
		"model_check", some(summary.Get("model_check"), "paired", "correlation"),
		"rests_on", summary.Get("rests_on"),
		"grid", grid,
	)
}

// some are a few of the figures of an object, null when it is none.
func some(value any, names ...string) any {
	of, is := value.(*pyjson.Object)
	if !is {
		return nil
	}
	few := &pyjson.Object{}
	for _, name := range names {
		few.Set(name, of.Get(name))
	}
	return few
}

// compactGrid is a sweep's grid with what the list's verdict reads of it: its axes, and of each combination its values and
// its totals, over its days, its days held out and all of them.
func compactGrid(tried *pyjson.Object) *pyjson.Object {
	cells, is := tried.Get("cells").([]any)
	if !is {
		return nil
	}
	compact := []any{}
	for _, one := range cells {
		cell, is := one.(*pyjson.Object)
		if !is {
			continue
		}
		compact = append(compact, pyjson.Obj(
			"values", orElse(cell.Get("values"), []any{}),
			"tuning", some(cell.Get("tuning"), "total_percent", "days"),
			"held_out", some(cell.Get("held_out"), "total_percent", "days"),
			"whole", some(cell.Get("whole"), "total_percent", "days"),
		))
	}
	return pyjson.Obj(
		"axes", orElse(tried.Get("axes"), []any{}), "held_out", tried.Get("held_out"), "held_out_from", tried.Get("held_out_from"),
		"cells", compact,
	)
}

// gridOf is a sweep's compact grid, read again only once its file has changed.
func (r *Runs) gridOf(run folder) *pyjson.Object {
	info, err := os.Stat(run.file(sweepFile))
	if err != nil {
		return nil
	}
	r.known.mu.Lock()
	kept, is := r.known.grids[run.id()]
	r.known.mu.Unlock()
	if !is || !kept.written.Equal(info.ModTime()) {
		kept = keptGrid{info.ModTime(), compactGrid(run.object(sweepFile))}
		r.known.mu.Lock()
		r.known.grids[run.id()] = kept
		r.known.mu.Unlock()
	}
	return kept.grid
}

// identityOf reads what decides a run's configuration. What could not be read this time is read again the next.
func (r *Runs) identityOf(run folder) identity {
	r.known.mu.Lock()
	found, is := r.known.identities[run.id()]
	r.known.mu.Unlock()
	if is {
		return found
	}
	request := run.request()
	onPaper, own := pyjson.Truthy(request.Get("paper")), ""
	var owned []OwnRule
	if !onPaper { // a day on paper is traded as WATA trades
		own, _ = configurations.ID(request, read(run.file(settingsFile)))
		owned = OwnRulesOf(request, run.settings())
	}
	found = identity{own, configurations.StrategyID(request), configurations.BaseOf(request), owned}
	if request.Len() > 0 && (own != "" || onPaper) {
		r.known.mu.Lock()
		r.known.identities[run.id()] = found
		r.known.mu.Unlock()
	}
	return found
}

// StrategyOf is the strategy of a run, whatever its settings are: "" for a run that is gone.
func (r *Runs) StrategyOf(id string) string {
	run, err := r.folder(id)
	if err != nil {
		return ""
	}
	return r.identityOf(run).strategy
}

// ConfigurationOf is the configuration of a run, the one of the run that it was made from while that one is there: a
// stress, a fill-noise one, a model check. It is "" for a day on paper, and for settings that cannot be read.
func (r *Runs) ConfigurationOf(id string) string {
	run, err := r.folder(id)
	if err != nil {
		return ""
	}
	of := r.identityOf(run)
	if of.base != "" && of.base != id {
		if base, err := r.folder(of.base); err == nil {
			return cmp.Or(r.identityOf(base).own, of.own)
		}
	}
	return of.own
}

// RequestOf is what was asked of a run; it holds nothing when it cannot be read.
func (r *Runs) RequestOf(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	if request := run.request(); request != nil {
		return request, nil
	}
	return &pyjson.Object{}, nil
}

// MadeWith is the version of WATA that a finished run was made with, "" when it says none.
func (r *Runs) MadeWith(id string) (string, error) {
	run, err := r.folder(id)
	if err != nil {
		return "", err
	}
	return run.madeWith().Text("version"), nil
}

// ChosenIn is the sweep that a run is a combination of, whole, with the combination's place in it: where an experiment's
// criteria on the choice are read. It is nil for any other run, once that sweep is gone, and for a twin without the day's
// caps, which is not that combination.
func (r *Runs) ChosenIn(id string) (*pyjson.Object, error) {
	request, err := r.RequestOf(id)
	if err != nil {
		return nil, err
	}
	origin := request.In("from_sweep")
	if request.Get("kind") != "run" || pyjson.Truthy(request.Get("decomposes")) || origin == nil {
		return nil, nil
	}
	of, err := r.Get(origin.Text("id"))
	if err != nil {
		return nil, nil //nolint:nilerr // the sweep is gone
	}
	return of.Set("cell", origin.Get("cell")), nil
}
