package nightly

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/configurations"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// ── the runs of a configuration ──

// listed is a run as the list of the runs describes it.
type listed struct{ *pyjson.Object }

func (l *listed) id() string { return l.Text("id") }

func (l *listed) text(key string) string {
	if l == nil {
		return ""
	}
	return l.Text(key)
}

func (l *listed) status() *pyjson.Object { return l.In("status") }

func (l *listed) done() bool { return l.status().Get("state") == string(backtests.Done) }

// madeFrom are the runs made from another, and what each is of it. None is a nightly run's template, nor covers its days,
// and the run it was made from is kept: a forward check's candidate stays while it is judged.
var madeFrom = [...]struct{ key, kind string }{
	{"stress_of", "stress"}, {"noise_of", "noise"}, {"model_check_of", "model_check"}, {"forward_of", "forward"}, {"calibrated_of", "calibrated"},
}

// derived is what a run made from another is of it, "" for a run of its own.
func (l *listed) derived() string {
	for _, one := range madeFrom {
		if pyjson.Truthy(l.Get(one.key)) {
			return one.kind
		}
	}
	return ""
}

// from says whether a run was made from another.
func (l *listed) from(id string) bool {
	for _, one := range madeFrom {
		if l.Get(one.key) == id {
			return true
		}
	}
	return false
}

// own says whether a run is a finished one of one combination, made by itself.
func (l *listed) own() bool { return l.Get("kind") == "run" && l.done() && l.derived() == "" }

func (l *listed) seconds() any { return secondsOf(l.status()) }

// secondsOf is how long a run took to make, nil when it does not say.
func secondsOf(status *pyjson.Object) any {
	started, ofZone, errStarted := pytime.Parse(status.Text("started_at"))
	finished, ofZoneToo, errFinished := pytime.Parse(status.Text("finished_at"))
	if errStarted != nil || errFinished != nil || ofZone != ofZoneToo {
		return nil
	}
	return max(0, pytime.Seconds(finished.Sub(started)))
}

// group is the runs of a configuration, the newest first.
type group struct {
	id    string
	runs  []*listed
	asked string // when its nightly run was asked for last
}

// run is one of them, nil when it is none.
func (g *group) run(id string) *listed {
	if g == nil {
		return nil
	}
	for _, run := range g.runs {
		if run.id() == id {
			return run
		}
	}
	return nil
}

func (g *group) first(which func(*listed) bool) *listed {
	if at := slices.IndexFunc(g.runs, which); at >= 0 {
		return g.runs[at]
	}
	return nil
}

// template is the run a nightly run is made of, nil when there is none.
func (g *group) template() *listed { return g.first((*listed).own) }

// latest is the run a configuration is shown by: its newest finished one made by itself, a sweep for a sweep's, or, of one
// that has runs made from another alone, its newest finished one; nil when none finished.
func (g *group) latest() *listed {
	own := g.first(func(run *listed) bool { return run.done() && run.derived() == "" })
	return cmp.Or(own, g.first((*listed).done))
}

// cover says whether a finished run covers these days already, whoever asked for it.
func (g *group) cover(first, last pytime.Date) bool {
	return g.first(func(run *listed) bool {
		from, to := run.Text("from"), run.Text("to")
		return run.own() && from != "" && from <= first.String() && to >= last.String()
	}) != nil
}

// name is the operator's, or that of its oldest run made by itself, without what "Run again with changes" adds.
func (g *group) name(entry *pyjson.Object) string {
	if named := entry.Text("name"); named != "" {
		return named
	}
	oldest := g.runs[len(g.runs)-1]
	for _, run := range slices.Backward(g.runs) {
		if run.derived() == "" {
			oldest = run
			break
		}
	}
	return cmp.Or(configurations.BaseName(oldest.Text("name")), g.id)
}

// whyNoNightly is why a configuration cannot be made again each evening, "" when it can.
func (g *group) whyNoNightly() string {
	switch {
	case g.template() != nil:
		return ""
	case g.first(func(run *listed) bool { return run.derived() == "" }) == nil:
		return "Its runs were made from another run (a day on paper, or one removed): ask for a run of its own first"
	case g.first(func(run *listed) bool { return run.Get("kind") != "sweep" }) == nil:
		return "A sweep is not made again each evening: run one of its combinations as a run of its own"
	}
	return "It has no finished run to make again yet"
}

// groups are the configurations, the one run most lately first.
type groups struct {
	inOrder []*group
	byID    map[string]*group
}

func grouped(all []*listed) groups {
	found := groups{byID: map[string]*group{}}
	for _, run := range all {
		id := run.Text("configuration")
		if id == "" {
			continue
		}
		one := found.byID[id]
		if one == nil {
			one = &group{id: id}
			found.byID[id] = one
			found.inOrder = append(found.inOrder, one)
		}
		one.runs = append(one.runs, run)
	}
	return found
}

func (g groups) find(id string) *group { return g.byID[id] }

// all are the runs as the list describes them, the newest first, without those on paper.
func (b *Backtests) all() []*listed {
	found := []*listed{}
	for _, id := range b.Runs.IDs(backtests.Filter{}) {
		if run, err := b.Runs.Listed(id); err == nil { // or it was removed meanwhile
			found = append(found, &listed{run})
		}
	}
	return found
}

func (b *Backtests) find(id string) (*group, error) {
	if err := configurations.CheckID(id); err != nil {
		return nil, err
	}
	if one := grouped(b.all()).find(id); one != nil {
		return one, nil
	}
	return nil, configurations.ErrUnknown
}

// entries are what the operator gave each configuration, with its last ask.
func (b *Backtests) entries() iter.Seq2[string, *pyjson.Object] {
	index := b.Runs.Configurations.Index()
	return func(yield func(string, *pyjson.Object) bool) {
		for id := range index.Keys() {
			if !yield(id, index.In(id)) {
				return
			}
		}
	}
}

// ── what keeps a run ──

// rests is what rests on the runs: those that Edge Watch judges against, those another was made from, and those the AI agent
// gave a verdict on.
type rests struct{ references, bases, judged map[string]bool }

func (b *Backtests) rests(all []*listed) rests {
	found := rests{references: map[string]bool{}, bases: map[string]bool{}, judged: map[string]bool{}}
	for _, run := range all {
		for _, one := range madeFrom {
			if base := run.Text(one.key); base != "" {
				found.bases[base] = true
			}
		}
		// The other bar sizes of a run are set beside it: a family without its base says nothing.
		// So are its twins, with and without a rule of its own.
		for _, key := range []string{"sizes_of", "switched_of"} {
			if base := run.Text(key); base != "" {
				found.bases[base] = true
			}
		}
	}
	for _, run := range b.Runs.References().All() {
		if id, is := run.(string); is {
			found.references[id] = true
		}
	}
	if b.Judged == nil {
		return found
	}
	judged, err := b.Judged()
	if err != nil {
		b.Log.Warn("The AI agent's verdicts could not be read for the nightly backtests: " + err.Error())
		return found
	}
	for _, id := range judged {
		found.judged[id] = true
	}
	return found
}

// on is why a run that ended is kept by the next nightly run of its configuration.
func (r rests) on(run *listed) []string {
	kept, id := []string{}, run.id()
	if pyjson.Truthy(run.Get("favourite")) {
		kept = append(kept, "favourite")
	}
	if r.references[id] {
		kept = append(kept, "reference")
	}
	if r.bases[id] {
		kept = append(kept, "judged")
	}
	if r.judged[id] {
		kept = append(kept, "verdict")
	}
	return kept
}

// ── as the pages have them ──

// Configurations are all of them, the one run most lately first: the newest runs of each, or every one, its latest result
// and where its nightly runs stand.
func (b *Backtests) Configurations(everyRun bool) (*pyjson.Object, error) {
	_, shown, now, err := b.described("", everyRun)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("items", shown, "day", now.day.String(), "market_open", now.open, "most_days", b.mostDays("")), nil
}

// Page is a configuration with every run of it, what its nightly runs said, and those of its strategy that ran with other
// settings.
func (b *Backtests) Page(id string) (*pyjson.Object, error) {
	if err := configurations.CheckID(id); err != nil {
		return nil, err
	}
	all, described, now, err := b.described(id, false)
	if err != nil {
		return nil, err
	}
	one := all.find(id)
	if one == nil {
		return nil, configurations.ErrUnknown
	}
	shown := described[slices.Index(all.inOrder, one)]
	mine, related := b.settingsOf(one), []any{}
	for i, other := range described {
		if all.inOrder[i] != one && other.Get("strategy") == shown.Get("strategy") {
			related = append(related, pyjson.Obj("id", other.Get("id"), "name", other.Get("name"), "count", other.Get("count"),
				"latest", other.Get("latest"), "differences", configurations.Differences(mine, b.settingsOf(all.inOrder[i]))))
		}
	}
	history, err := b.Runs.Configurations.History(id)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("configuration", shown, "history", history, "related", related, "day", now.day.String(), "market_open", now.open), nil
}

// described are the configurations, each with its newest runs, or with every one, as whole has them.
func (b *Backtests) described(whole string, everyRun bool) (groups, []*pyjson.Object, evening, error) {
	now, err := b.evening()
	if err != nil {
		return groups{}, nil, now, err
	}
	runs := b.all()
	all, index, rests := grouped(runs), b.Runs.Configurations.Index(), b.rests(runs)
	shown := make([]*pyjson.Object, len(all.inOrder))
	for i, one := range all.inOrder {
		shown[i] = b.describe(one, index.In(one.id), now, rests, everyRun || one.id == whole)
	}
	b.tellApart(all, shown)
	return all, shown, now, nil
}

func (b *Backtests) describe(one *group, entry *pyjson.Object, now evening, rests rests, everyRun bool) *pyjson.Object {
	latest := one.latest()
	shown := cmp.Or(latest, one.first(func(run *listed) bool { return run.derived() == "" }), one.runs[0])
	lines, judging, tags, removable := []any{}, []any{}, []any{}, []any{}
	var makers, experiments []string
	favourite, mine := false, false
	for i, run := range one.runs {
		if everyRun || i < runsInARow {
			lines = append(lines, b.line(run, rests))
		}
		if latest != nil && run.from(latest.id()) {
			judging = append(judging, run.Object)
		}
		for _, tag := range run.List("tags") {
			if !slices.ContainsFunc(tags, func(one any) bool { return pyjson.Equal(one, tag) }) {
				tags = append(tags, tag)
			}
		}
		favourite = favourite || pyjson.Truthy(run.Get("favourite"))
		if maker := run.Text("made_by"); maker != "" {
			makers = append(makers, maker)
		} else {
			mine = true
		}
		if experiment := run.Text("experiment"); experiment != "" {
			experiments = append(experiments, experiment)
		}
		// Neither waiting, made now nor a reference that Edge Watch judges against.
		if !b.Runs.IsActive(run.id()) && !rests.references[run.id()] {
			removable = append(removable, run.id())
		}
	}
	return pyjson.Obj(
		"id", one.id, "strategy", pyjson.TextOrNull(b.Runs.StrategyOf(shown.id())),
		"name", one.name(entry), "named", entry.Text("name") != "",
		"kind", shown.Get("kind"), "indice", shown.Get("indice"), "turbos", shown.Get("turbos"),
		"source", shown.Get("source"), "chart", shown.Get("chart"),
		"runs", lines, "count", len(one.runs), "latest", orNothing(latest), "judging", judging,
		"tags", tags, "favourite", favourite,
		// Who made its runs, whether the operator made one, and for which experiments.
		"made_by", sorted(makers), "mine", mine, "experiments", sorted(experiments),
		"removable", removable, "updated_at", one.runs[0].status().Get("created_at"),
		"nightly", orNothingIn(b.nightlyOf(one, entry, now)), "why_no_nightly", pyjson.TextOrNull(one.whyNoNightly()), "distinct", []any{},
	)
}

// line is a run of a configuration as its row and its page list it.
func (b *Backtests) line(run *listed, rests rests) *pyjson.Object {
	headline, status := run.In("headline"), run.status()
	return pyjson.Obj(
		"id", run.id(), "kind", run.Get("kind"), "name", run.Get("name"), "from", run.Get("from"), "to", run.Get("to"),
		"state", status.Get("state"), "error", status.Get("error"), "created_at", status.Get("created_at"),
		"finished_at", status.Get("finished_at"), "seconds", run.seconds(), "position", run.Get("position"),
		"total_percent", headline.Get("total_percent"), "trades", headline.Get("trades"),
		"days", headline.Get("days_tested"), "beaten", headline.Get("beaten"), "profit_loss", headline.Get("profit_loss"),
		"nightly", pyjson.Truthy(run.Get("nightly")), "kept", rests.on(run),
		"derived", pyjson.TextOrNull(run.derived()), "of", pyjson.TextOrNull(configurations.BaseOf(run.Object)),
		"remade_by", run.Get("remade_by"), "remade_from", run.Get("remade_from"),
		"stale", run.Get("stale"), "favourite", pyjson.Truthy(run.Get("favourite")), "made_by", run.Get("made_by"),
		"experiment", run.Get("experiment"), "tags", append([]any{}, run.List("tags")...),
	)
}

// nightlyOf is where the nightly runs of a configuration stand: on or off, the last one asked for, the days of the next and
// what it waits for. It is nil for one that never had any, and can have none.
func (b *Backtests) nightlyOf(one *group, entry *pyjson.Object, now evening) *pyjson.Object {
	set, template := entry.In("nightly"), one.template()
	if template == nil && set.Len() == 0 {
		return nil
	}
	begins, most := anchor(entry, template, now.day), b.mostDays(template.text("turbos"))
	var last *pyjson.Object
	var state backtests.State
	if asked := entry.In("last"); asked.Len() > 0 {
		var status *pyjson.Object
		if run := one.run(asked.Text("run")); run != nil {
			status = run.status()
		}
		state = backtests.State(status.Text("state"))
		why := asked.Get("error")
		if !pyjson.Truthy(why) {
			why = status.Get("error")
		}
		last = pyjson.Obj("day", asked.Get("day"), "run", asked.Get("run"), "asked_at", asked.Get("asked_at"),
			"state", pyjson.TextOrNull(string(state)), "error", why, "seconds", secondsOf(status), "by_hand", pyjson.Truthy(asked.Get("by_hand")))
	}
	upToDate := one.cover(configurations.NightlyWindow(begins, now.day, most))

	// While the market is open, the next one goes to its day of now, once its hours are over.
	target := now.day
	if now.open {
		target = now.today
	}
	first, to := configurations.NightlyWindow(begins, target, most)
	covered := one.cover(first, to)
	if covered {
		for target = target.Add(1); target.Weekend(); {
			target = target.Add(1)
		}
		first, to = configurations.NightlyWindow(begins, target, most)
	}
	run := last.Text("run")
	refused := run == "" && pyjson.Truthy(last.Get("error"))
	var waits any
	switch {
	case (state == backtests.Queued || state == backtests.Running) && b.Runs.IsActive(run):
		waits = "under_way"
	case covered:
		waits = "market"
	case last.Get("day") == to.String() && (state == backtests.Failed || state == backtests.Cancelled || refused):
		waits = "failed"
	case now.open:
		waits = "market"
	case b.Runs.OperatorWaiting() > 0:
		waits = "line"
	}
	return pyjson.Obj(
		"on", pyjson.Truthy(set.Get("on")), "from", begins.String(), "since", set.Get("since"), "telegram", pyjson.Truthy(set.Get("telegram")),
		"most_days", most, "last", orNothingIn(last), "up_to_date", upToDate,
		"next", pyjson.Obj("day", target.String(), "from", first.String(), "to", to.String(), "waits", waits),
	)
}

// settingsOf are those a configuration is told from another by.
func (b *Backtests) settingsOf(one *group) *pyjson.Object {
	found, err := b.Runs.SettingsOf(cmp.Or(one.latest(), one.runs[0]).id())
	if err != nil {
		return &pyjson.Object{} // removed meanwhile
	}
	return found
}

// tellApart has each of the configurations of one strategy say the settings that differ from the others', with its values.
func (b *Backtests) tellApart(all groups, shown []*pyjson.Object) {
	siblings := map[string][]int{}
	for i, one := range shown {
		strategy := one.Text("strategy")
		siblings[strategy] = append(siblings[strategy], i)
	}
	settings := make([]*pyjson.Object, len(shown))
	for i, one := range shown {
		if len(siblings[one.Text("strategy")]) > 1 {
			settings[i] = b.settingsOf(all.inOrder[i])
		}
	}
	for i, one := range shown {
		names := &pyjson.Object{}
		for _, other := range siblings[one.Text("strategy")] {
			if other == i {
				continue
			}
			for _, difference := range configurations.Differences(settings[i], settings[other]) {
				if name := difference.Text("name"); !names.Has(name) {
					names.Set(name, difference.Get("here"))
				}
			}
		}
		distinct := []any{}
		for name, value := range names.All() {
			distinct = append(distinct, pyjson.Obj("name", name, "value", value))
		}
		one.Set("distinct", distinct)
	}
}

// ── what the operator changes ──

// Change is what is changed of a configuration: what is not given stays as it is.
type Change struct {
	Name *string
	// AsRuns has it named after its runs again.
	AsRuns  bool
	Nightly *Switch
}

// Switch is what is changed of its nightly runs.
type Switch struct {
	On       *bool
	From     *pytime.Date // their first day
	Telegram *bool        // whether each says its end there
}

// Update changes a configuration, and gives its page. Nothing of it trades: it is not in the audit.
func (b *Backtests) Update(id string, change Change) (*pyjson.Object, error) {
	one, err := b.find(id)
	if err != nil {
		return nil, err
	}
	name := ""
	if change.Name != nil {
		if name = strings.Join(pytext.Fields(*change.Name), " "); name == "" {
			return nil, refuse.Invalidf("A configuration's name is a text")
		}
		if pytext.Len(name) > backtests.LongestName {
			return nil, refuse.Invalidf("A configuration's name is %d characters at most", backtests.LongestName)
		}
	}
	template, set := one.template(), change.Nightly
	if set != nil {
		if set.On != nil && *set.On && template == nil {
			return nil, refuse.NotPossiblef("%s", one.whyNoNightly())
		}
		if set.From != nil {
			now, err := b.evening()
			if err != nil {
				return nil, err
			}
			if set.From.After(now.day) {
				return nil, refuse.Invalidf("Its first day is one whose trading hours are over")
			}
		}
	}
	if _, err := b.Runs.Configurations.Update(id, func(entry *pyjson.Object) {
		if !entry.Has("seed_run") {
			entry.Set("seed_run", one.runs[len(one.runs)-1].id())
		}
		if !entry.Has("digest_version") {
			entry.Set("digest_version", configurations.DigestVersion)
		}
		switch {
		case name != "":
			entry.Set("name", name)
		case change.AsRuns:
			entry.Delete("name")
		}
		if set != nil {
			entry.Set("nightly", b.switched(entry.In("nightly"), set, template))
		}
	}); err != nil {
		return nil, err
	}
	return b.Page(id)
}

// switched is what is kept of the nightly runs of a configuration once changed.
func (b *Backtests) switched(before *pyjson.Object, set *Switch, template *listed) *pyjson.Object {
	kept := before.Clone()
	if kept == nil {
		kept = &pyjson.Object{}
	}
	if set.On != nil {
		if *set.On && !pyjson.Truthy(kept.Get("on")) {
			kept.Set("since", b.stamp())
		}
		kept.Set("on", *set.On)
	}
	if set.From != nil {
		kept.Set("from", set.From.String())
	}
	if template != nil && !pyjson.Truthy(kept.Get("from")) {
		kept.Set("from", template.Get("from"))
	}
	if set.Telegram != nil {
		kept.Set("telegram", *set.Telegram)
	}
	return kept
}

// ── texts and nothing ──

func sorted(texts []string) []string {
	slices.Sort(texts)
	return append([]string{}, slices.Compact(texts)...)
}

func orNothing(run *listed) any {
	if run == nil {
		return nil
	}
	return run.Object
}

func orNothingIn(object *pyjson.Object) any {
	if object == nil {
		return nil
	}
	return object
}
