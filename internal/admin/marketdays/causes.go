package marketdays

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/causes"
	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Kept is what the console keeps of the strategies outside the market days. What is nil is not told.
type Kept struct {
	// Changes are what a rule ran, or was traded with, made otherwise, in the order of their moments.
	Changes func(rule string) ([]causes.Change, error)
	// Linked is the configuration a rule's real trades are checked against, "" for none.
	Linked func(rule string) string
	// Scripts are the scripts, each {id, name, versions: [{number, saved_at}]}.
	Scripts func() []*pyjson.Object
	// ConfigurationOf is the configuration a run is, or was, of; "" when nothing says it.
	ConfigurationOf func(run string) string
	Experiments     func() ([]*experiments.Experiment, error)
}

// strategy is what the causes of a day are counted for.
type strategy struct {
	ref, kind, id string
	name          any
	rule          *pyjson.Object   // a rule's
	runs          []*pyjson.Object // those of a configuration, or of every configuration of a script
	versions      []*pyjson.Object // a script's
}

func (of *strategy) object() *pyjson.Object {
	said := pyjson.Obj("strategy", of.ref, "kind", of.kind, "id", of.id, "name", of.name)
	if of.rule != nil {
		said.Set("mode", of.rule.Get("mode"))
	}
	return said
}

var modes = []string{"live", "shadow", "off"}

// followed are the signal rules, the live ones first, then the configurations, then the scripts.
func (s *Service) followed(ctx context.Context) ([]*strategy, error) {
	var found []*strategy
	if s.Rules != nil {
		rules, err := s.Rules()
		if err != nil {
			return nil, err
		}
		for _, rule := range rules {
			id := rule.Text("id")
			found = append(found, &strategy{ref: daynotes.Rule + ":" + id, kind: daynotes.Rule, id: id, name: rule.Get("name"), rule: rule})
		}
		slices.SortStableFunc(found, func(a, b *strategy) int {
			return cmp.Compare(slices.Index(modes, a.rule.Text("mode")), slices.Index(modes, b.rule.Text("mode")))
		})
	}
	candidates, err := s.strategies(ctx)
	if err != nil {
		return nil, err
	}
	ofScript := map[string][]*pyjson.Object{}
	for _, one := range candidates {
		id, runs := one.Text("id"), listed(one, "runs")
		script := one.In("script")
		said := make([]*pyjson.Object, len(runs))
		for i, run := range runs {
			said[i] = run.Clone().Set("version", script.Get("version"))
		}
		found = append(found, &strategy{ref: daynotes.Configuration + ":" + id, kind: daynotes.Configuration, id: id, name: one.Get("name"), runs: said})
		// Made-up turbos stand beside recorded ones for a configuration that asked for them, never among another's.
		if of := script.Text("id"); of != "" && !pyjson.Truthy(one.Get("modelled")) {
			ofScript[of] = append(ofScript[of], said...)
		}
	}
	if s.Kept.Scripts != nil {
		for _, script := range s.Kept.Scripts() {
			id := script.Text("id")
			runs := ofScript[id]
			slices.SortStableFunc(runs, func(a, b *pyjson.Object) int { return cmp.Compare(pytext.Str(b.Get("run")), pytext.Str(a.Get("run"))) })
			found = append(found, &strategy{ref: daynotes.Script + ":" + id, kind: daynotes.Script, id: id, name: script.Get("name"),
				runs: runs, versions: listed(script, "versions")})
		}
	}
	return found, nil
}

// theStrategy is the one asked, or the first of those followed that has something to count; nil when there is none.
func theStrategy(followed []*strategy, asked string) (*strategy, error) {
	if asked == "" {
		for _, one := range followed {
			if one.rule != nil || len(one.runs) > 0 {
				return one, nil
			}
		}
		return nil, nil
	}
	if !daynotes.IsAbout(asked) {
		return nil, refuse.Invalidf("strategy is rule:<id>, configuration:<id> or script:<id>")
	}
	for _, one := range followed {
		if one.ref == asked {
			return one, nil
		}
	}
	kind, id, _ := strings.Cut(asked, ":")
	return nil, refuse.NotFoundf("No %s %s", map[string]string{
		daynotes.Rule: "signal rule", daynotes.Configuration: "backtest configuration", daynotes.Script: "script",
	}[kind], id)
}

// StrategyName is the name of a strategy whose days can be noted; an unknown rule, configuration or script is refused.
func (s *Service) StrategyName(ctx context.Context, asked string) (string, error) {
	followed, err := s.followed(ctx)
	if err != nil {
		return "", err
	}
	one, err := theStrategy(followed, asked)
	if err != nil || one == nil {
		return "", err
	}
	return pytext.Str(one.name), nil
}

// CausesAsked is the strategy whose causes are asked, over a period.
type CausesAsked struct {
	Strategy, Asset string // "" for the live rule, and for the first index
	First, Last     *pytime.Date
}

func (q CausesAsked) holds(day string) bool {
	return (q.First == nil || day >= q.First.String()) && (q.Last == nil || day <= q.Last.String())
}

// studied is a strategy with its sessions, as the pages of the causes read them.
type studied struct {
	q          CausesAsked
	strategies []*strategy
	of         *strategy
	linked     *strategy // the configuration of a rule
	asset      Asset
	window     daykind.Window
	// sessions are those with a result, in the order of their days; made, beside and typed what is known of each.
	sessions []causes.Session
	made     map[string]*made
	beside   map[string]*made
	typed    map[string]*pyjson.Object
	changes  []causes.Change
	locked   int
	// without are the days noted for the strategy that have no result, unnamed the notes that name no strategy.
	without []string
	unnamed []*pyjson.Object
	unread  bool
}

func (s *Service) study(ctx context.Context, q CausesAsked) (*studied, error) {
	if q.First != nil && q.Last != nil && q.Last.Before(*q.First) {
		return nil, refuse.Invalidf("The period ends before it starts")
	}
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	asset, err := assetOf(config, q.Asset)
	if err != nil {
		return nil, err
	}
	here := &studied{q: q, asset: asset, window: found.windows[0], without: []string{}}
	if here.strategies, err = s.followed(ctx); err != nil {
		return nil, err
	}
	if here.of, err = theStrategy(here.strategies, q.Strategy); err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx, config, found, asset, here.window.Name, nil)
	if err != nil {
		return nil, err
	}
	here.typed = byDay(rows)
	t := trading{found.windows, found.digest(), hours.Timezone(config)}
	ref := ""
	if here.of != nil {
		ref = here.of.ref
		if err := s.madeBy(ctx, config, here, t); err != nil {
			return nil, err
		}
	}
	notes, err := s.Notes.Every()
	if err != nil {
		return nil, err
	}
	counted, unnamed := causes.Counting(notes, ref, s.configurationOf())
	for _, note := range unnamed {
		if q.holds(note.Text("day")) {
			here.unnamed = append(here.unnamed, note)
		}
	}
	return here, s.sessionsWith(here, counted)
}

// madeBy reads what the strategy made of its sessions, and what it changed.
func (s *Service) madeBy(ctx context.Context, config *pyjson.Object, here *studied, t trading) (err error) {
	of := here.of
	switch of.kind {
	case daynotes.Rule:
		if s.Kept.Changes != nil {
			if here.changes, err = s.Kept.Changes(of.id); err != nil {
				return err
			}
		}
		if here.made, here.unread, err = s.madeByRule(ctx, config, of.rule, here.changes, t); err != nil {
			return err
		}
		if s.Kept.Linked == nil {
			return nil
		}
		linked := daynotes.Configuration + ":" + s.Kept.Linked(of.id)
		for _, one := range here.strategies {
			if one.ref == linked {
				here.linked = one
				here.beside, err = s.madeOfRuns(one.runs, t)
			}
		}
		return err
	case daynotes.Script:
		for _, version := range of.versions {
			// The first one changed nothing: there was no script before it.
			if at, is := seconds(version.Get("saved_at")); is && numbered(version.Get("number")) > 1 {
				here.changes = append(here.changes, causes.Change{At: at, Kind: "version", Version: numbered(version.Get("number")),
					Said: pyjson.Obj("version", version.Get("number"))})
			}
		}
		slices.SortStableFunc(here.changes, func(a, b causes.Change) int { return cmp.Compare(a.At, b.At) })
	}
	here.made, err = s.madeOfRuns(of.runs, t)
	return err
}

// configurationOf remembers the configurations asked while a page is made: notes name the same runs.
func (s *Service) configurationOf() func(run string) string {
	known := map[string]string{}
	return func(run string) string {
		if s.Kept.ConfigurationOf == nil {
			return ""
		}
		of, is := known[run]
		if !is {
			of = s.Kept.ConfigurationOf(run)
			known[run] = of
		}
		return of
	}
}

// sessionsWith puts the sessions of the period together with their notes. Those of the lock box are counted alone.
func (s *Service) sessionsWith(here *studied, notes map[string][]*pyjson.Object) error {
	held := s.lockbox()
	for _, day := range slices.Sorted(maps.Keys(notes)) {
		if here.made[day] == nil && here.q.holds(day) && !held.holds(day) {
			here.without = append(here.without, day)
		}
	}
	for _, day := range slices.Sorted(maps.Keys(here.made)) {
		if !here.q.holds(day) {
			continue
		}
		if held.holds(day) {
			here.locked++
			continue
		}
		date, err := pytime.ParseDate(day)
		if err != nil {
			return err
		}
		_, early, _ := s.usDay(date)
		opens, _, _, err := here.window.Bounds(date, early)
		if err != nil {
			return err
		}
		of, row := here.made[day], here.typed[day]
		kind := row.In("type")
		session := causes.Session{
			Day: date, Opens: opens, Shape: kind.Text("shape"), Size: kind.Text("size"), Gap: row.In("context").Text("gap"),
			Release: s.releaseOf(date, market.DefaultKinds, 0, 0, false).release == "with",
			Percent: of.percent, Trades: of.trades, Facts: of.facts, Version: numbered(of.version), Notes: notes[day],
		}
		session.Facts.AgainstTrend = of.against(session.Shape)
		here.sessions = append(here.sessions, session)
	}
	return nil
}

// numbered is a script's version, 0 where there is none.
func numbered(version any) int {
	number, _ := pyjson.Number(version)
	return int(number)
}

// head is what both pages say first.
func (here *studied) head() *pyjson.Object {
	var of, linked, first, last any
	if here.of != nil {
		of = here.of.object()
	}
	if here.linked != nil {
		linked = here.linked.object()
	}
	if n := len(here.sessions); n > 0 {
		first, last = here.sessions[0].Day.String(), here.sessions[n-1].Day.String()
	}
	days := map[string]bool{}
	for _, note := range here.unnamed {
		days[note.Text("day")] = true
	}
	return pyjson.Obj("strategy", of, "linked", linked, "asset", here.asset.Ref(), "window", here.window.Label,
		"period", pyjson.Obj("from", dayOrNull(here.q.First), "to", dayOrNull(here.q.Last)), "first", first, "last", last,
		"coverage", causes.Cover(here.sessions).Object(), "lockbox", here.locked, "unread", here.unread,
		"noted_without_result", here.without, "unnamed", pyjson.Obj("notes", len(here.unnamed), "days", slices.Sorted(maps.Keys(days))),
		"means", pyjson.Obj("recurring", pyjson.Obj("sessions", causes.LeastSessions, "weeks", causes.LeastWeeks), "since", causes.LeastSince))
}

func dayOrNull(day *pytime.Date) any {
	if day == nil {
		return nil
	}
	return day.String()
}

// Causes are what the notes say of a strategy's sessions, cause by cause, with how many sessions somebody noted.
func (s *Service) Causes(ctx context.Context, q CausesAsked) (*pyjson.Object, error) {
	here, err := s.study(ctx, q)
	if err != nil {
		return nil, err
	}
	menu, rows := []*pyjson.Object{}, []*pyjson.Object{}
	for _, one := range here.strategies {
		if one.kind != daynotes.Script || len(one.runs) > 0 {
			menu = append(menu, one.object())
		}
	}
	for _, row := range causes.Rows(here.sessions, here.changes) {
		rows = append(rows, row.Object())
	}
	return here.head().Set("strategies", menu).Set("rows", rows), nil
}

// Cause is one cause of a strategy: its sessions, before and after each change, and what was tried against it.
func (s *Service) Cause(ctx context.Context, q CausesAsked, cause string) (*pyjson.Object, error) {
	if !slices.Contains(daynotes.Causes, cause) {
		return nil, refuse.Invalidf("cause is one of %s", strings.Join(daynotes.Causes, ", "))
	}
	here, err := s.study(ctx, q)
	if err != nil {
		return nil, err
	}
	tried, err := s.tried(here, cause)
	if err != nil {
		return nil, err
	}
	rows := causes.Rows(here.sessions, here.changes)
	row := rows[slices.IndexFunc(rows, func(r *causes.Row) bool { return r.Cause == cause })]
	met := causes.Met(cause, here.sessions)
	sessions, calendar := []*pyjson.Object{}, []*pyjson.Object{}
	for i := range slices.Backward(here.sessions) {
		session := &here.sessions[i]
		noted := session.Noted(cause)
		calendar = append(calendar, pyjson.Obj("day", session.Day.String(), "percent", session.Percent, "trades", session.Trades,
			"looked", len(session.Notes) > 0, "noted", noted, "measured", met[i]))
		if noted || met[i] == true {
			sessions = append(sessions, here.said(session).Set("noted", noted).Set("measured", met[i]))
		}
	}
	return here.head().Set("cause", cause).Set("row", row.Object()).Set("sessions", sessions).Set("calendar", calendar).
		Set("changes", causes.Line(here.sessions, cause, here.changes)).
		Set("kinds", causes.Kinds(here.sessions, cause, daykind.Shapes, daykind.Sizes)).
		Set("tests", causes.Fitting(cause)).Set("base", here.base()).Set("experiments", tried), nil
}

// base is the run a test of the strategy starts from: its newest, or that of the configuration a rule is linked to.
func (here *studied) base() any {
	of := here.of
	if here.linked != nil {
		of = here.linked
	}
	newest := ""
	if of != nil {
		for _, run := range of.runs {
			newest = max(newest, run.Text("run"))
		}
	}
	return pyjson.TextOrNull(newest)
}

// said is a session as a cause's page has it.
func (here *studied) said(session *causes.Session) *pyjson.Object {
	day := session.Day.String()
	of := here.made[day]
	var beside any
	if other := here.beside[day]; other != nil {
		beside = pyjson.Obj("percent", other.percent, "trades", other.trades, "run", other.run)
	}
	notes := []*pyjson.Object{}
	for _, note := range session.Notes {
		notes = append(notes, omitting(note, "day"))
	}
	return pyjson.Obj("day", day, "weekday", daykind.Weekday(session.Day), "shape", pyjson.TextOrNull(session.Shape),
		"size", pyjson.TextOrNull(session.Size), "gap", pyjson.TextOrNull(session.Gap), "release", session.Release,
		"percent", session.Percent, "trades", session.Trades, "source", of.source, "run", pyjson.TextOrNull(of.run),
		"run_day", of.runDay, "version", of.version, "experiment", of.experiment, "stale", of.stale, "partial", of.partial,
		"linked", beside, "notes", notes)
}

// tried are the experiments opened on a cause of the strategy, the newest first, each with how often the cause was noted
// once it was concluded.
func (s *Service) tried(here *studied, cause string) ([]*pyjson.Object, error) {
	found := []*pyjson.Object{}
	if s.Kept.Experiments == nil || here.of == nil {
		return found, nil
	}
	all, err := s.Kept.Experiments()
	if err != nil {
		return nil, err
	}
	for _, e := range slices.Backward(all) {
		if e.Cause != cause || e.About != "" && e.About != here.of.ref {
			continue
		}
		var after any
		if at, is := seconds(e.ConcludedAt); is {
			after = causes.After(here.sessions, cause, at).Object()
		}
		found = append(found, pyjson.Obj("id", e.ID, "title", e.Title, "family", e.Family, "about", pyjson.TextOrNull(e.About),
			"candidate", e.Candidate, "verdict", pyjson.TextOrNull(e.Verdict), "opened_at", e.OpenedAt, "concluded_at", e.ConcludedAt, "trials", e.Trials,
			"noted_since", after))
	}
	return found, nil
}

// Noted are the days that hold notes, each with how many and for what, an answered one left out.
func (s *Service) Noted() (*pyjson.Object, error) {
	notes, err := s.Notes.Every()
	if err != nil {
		return nil, err
	}
	answered, found := daynotes.Answered(notes), &pyjson.Object{}
	for _, note := range notes {
		if answered[note.Text("id")] {
			continue
		}
		day := note.Text("day")
		if !found.Has(day) {
			found.Set(day, pyjson.Obj("notes", 0, "causes", []any{}))
		}
		of := found.In(day)
		count, _ := pyjson.Whole(of.Get("notes"))
		named := of.List("causes")
		for _, cause := range note.List("causes") {
			if !slices.Contains(named, cause) {
				named = append(named, cause)
			}
		}
		of.Set("notes", count+1).Set("causes", named)
	}
	return found, nil
}
