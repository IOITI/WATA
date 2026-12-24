package tools

// Pine scripts: the scripts of the Technical Analysis pages (indicators, strategies, libraries), read and, through the
// study child and the store, checked, run and saved.

import (
	"context"
	"encoding/base64"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/compared"
	"github.com/IOITI/wata/internal/admin/dayindicator"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/rulecheck"
	"github.com/IOITI/wata/internal/research/study"
)

// claude is who what an agent makes belongs to.
const claude = "claude"

// Studies run a script in a child of the console.
type Studies interface {
	Study(ctx context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error)
}

// RuleChecks say whether a script can become a signal rule, and keep what a run test found.
type RuleChecks interface {
	OfVersion(ctx context.Context, id string, version int) (*pyjson.Object, error)
	KeepAnswer(ctx context.Context, id string, version int, answer *pyjson.Object) error
	NoticedVersion(id string, version int)
}

// Others are the signals the trader received that the TA engine did not send.
type Others interface {
	OtherSignals(ctx context.Context, indice string, day pytime.Date) ([]*pyjson.Object, error)
}

// Details are what the Indicators page says of a script.
type Details interface {
	Of(id string) (*pyjson.Object, error)
	How(id string) (*pyjson.Object, error)
}

// Origins say where a script's version came from.
type Origins interface {
	Of(id string, version int, source func() (string, error)) *pyjson.Object
}

// RunDays is what a finished run ran and made on one of its days.
type RunDays interface {
	FolderOf(id string) (string, error)
	Days(id string) ([]*pyjson.Object, error)
	Trades(id string) ([]*pyjson.Object, error)
	Signals(id string) ([]*pyjson.Object, error)
}

const (
	mostComparedRows = 300
	howSaid          = 12_000 // characters of a script's How it works that pine_get gives
	mostStudyDays    = 31     // a study covers
	fittedSaid       = "Cut to the 32,000 characters an answer may have: ask for fewer plots (plots), fewer points, " +
		"alert_titles, a lower max_alerts or fewer days"
	rulePlaces = 5 // places said of a rule check's finding
)

func sized(value any) int {
	return pytext.Len(string(pyjson.MustMarshal(value, pyjson.Style{Compact: true, Unicode: true})))
}

// thinned is count of the points, evenly spaced, with the first and the last.
func thinned(points []any, count int) []any {
	if count >= len(points) {
		return points
	}
	if count <= 1 {
		return points[:count]
	}
	step := float64(len(points)-1) / float64(count-1)
	chosen := make([]any, count)
	for i := range chosen {
		chosen[i] = points[int(math.RoundToEven(float64(i)*step))]
	}
	return chosen
}

// fitted is a run's answer within what an answer may have: its plots' points thinned first, then the alerts listed cut, as
// "fitted" says. The summaries, the counts and the warnings stay whole.
func fitted(answer *pyjson.Object) *pyjson.Object {
	if sized(answer) <= endpoint.ContextChars {
		return answer
	}
	plots, _ := answer.Get("plots").(*pyjson.Object)
	if plots == nil {
		plots = &pyjson.Object{}
	}
	alerts, _ := answer.Get("alerts").([]any)
	sampled, most := map[string]bool{}, 0
	for name, value := range plots.All() {
		if plot, is := value.(*pyjson.Object); is {
			if points, is := plot.Get("points").([]any); is {
				sampled[name], most = true, max(most, len(points))
			}
		}
	}
	tried := func(points, listed int) *pyjson.Object {
		thin := &pyjson.Object{}
		for name, value := range plots.All() {
			if sampled[name] {
				plot := value.(*pyjson.Object).Clone()
				value = plot.Set("points", thinned(plot.List("points"), points))
			}
			thin.Set(name, value)
		}
		trial := answer.Clone().Set("plots", thin)
		if answer.Has("alerts") {
			trial.Set("alerts", alerts[:min(listed, len(alerts))])
		}
		return trial.Set("fitted", pyjson.Obj("points_per_plot", points, "alerts_listed", min(listed, len(alerts)), "said", fittedSaid))
	}
	largest := func(fits func(int) bool, high int) int {
		low := 0
		for low < high {
			middle := (low + high + 1) / 2
			if fits(middle) {
				low = middle
			} else {
				high = middle - 1
			}
		}
		return low
	}
	fits := func(trial *pyjson.Object) bool { return sized(trial) <= endpoint.ContextChars }
	// The most points that fit with every alert listed; with none, the most alerts that fit.
	if fits(tried(0, len(alerts))) {
		return tried(largest(func(points int) bool { return fits(tried(points, len(alerts))) }, most), len(alerts))
	}
	return tried(0, largest(func(listed int) bool { return fits(tried(0, listed)) }, len(alerts)))
}

func orNone(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// versionAsked is a version named, nil for the current one.
func versionAsked(version int64) any {
	if version == 0 {
		return nil
	}
	return version
}

func (r *Research) rules() ([]pine.Rule, error) {
	if r.Rules == nil {
		return nil, nil
	}
	loaded, err := r.Rules.Load()
	return loaded.Rules, err
}

// detailsOf are a script's star, family and How it works without its text, nil when unknown: a script gone meanwhile, or
// details that cannot be read, is listed without them.
func (r *Research) detailsOf(id string) *pyjson.Object {
	if r.Details == nil {
		return nil
	}
	found, err := r.Details.Of(id)
	if err != nil {
		return nil
	}
	return pyjson.Obj("favourite", found.Get("favourite"), "family", found.Get("family"), "how", found.Get("how"),
		"picture", found.Get("picture") != nil || found.Get("luxalgo_picture") != nil)
}

func (r *Research) originOf(id string, version int, source func() (string, error)) *pyjson.Object {
	if r.Origins == nil || r.Scripts == nil {
		return nil
	}
	if source == nil {
		source = func() (string, error) { return r.Scripts.Source(id, version) }
	}
	return r.Origins.Of(id, version, source)
}

func scriptLine(script pine.Script, users []string, origin, details *pyjson.Object) *pyjson.Object {
	imports := []any{}
	for _, one := range script.Imports {
		imports = append(imports, one.Name)
	}
	if users == nil {
		users = []string{}
	}
	line := pyjson.Obj("id", script.ID, "name", script.Name, "kind", string(script.Kind), "version", script.Version,
		"updated_at", script.UpdatedAt, "made_by", orNone(script.MadeBy), "description", pytext.Head(script.Description, 200),
		"imports", imports, "used_by_rules", users)
	if details != nil {
		// What the Indicators page says of it: among the operator's favourites, its family.
		line.Set("favourite", details.Get("favourite")).Set("family", details.Get("family"))
	}
	// Taken from LuxAlgo's Library, or derived from one of its indicators: its licence goes with it.
	if origin != nil {
		line.Set("origin", origin)
	}
	return line
}

func (r *Research) pineTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "pine_list", Run: r.pineList},
		{Name: "pine_get", Export: true, Run: r.pineGet},
		{Name: "pine_rule_check", Jobs: true, Run: r.pineRuleCheck},
		{Name: "chart_view", Jobs: true, Run: r.chartView},
		{Name: "pine_check", Jobs: true, Run: r.pineCheck},
		{Name: "pine_run", Jobs: true, Run: r.pineRun},
		{Name: "pine_signals", Jobs: true, Run: r.pineSignals},
		{Name: "pine_compare", Jobs: true, Run: r.pineCompare},
		{Name: "pine_save", Jobs: true, Run: r.pineSave},
		{Name: "pine_delete", Run: r.pineDelete},
	}
}

func (r *Research) pineList(_ context.Context, a *pyjson.Object) (any, error) {
	kind, madeBy, family := a.Text("kind"), a.Text("made_by"), a.Text("family")
	if !slices.Contains([]string{"", "indicator", "strategy", "library"}, kind) {
		return nil, refuse.NotPossiblef("kind is indicator, strategy or library (or empty for all)")
	}
	rules, err := r.rules()
	if err != nil {
		return nil, err
	}
	var chosen []*pyjson.Object
	for _, script := range r.Scripts.All() {
		origin, details := r.originOf(script.ID, script.Version, nil), r.detailsOf(script.ID)
		if (kind != "" && string(script.Kind) != kind) || (madeBy != "" && script.MadeBy != madeBy) {
			continue
		}
		if family != "" {
			named := ""
			if details != nil {
				named, _ = details.Get("family").(string)
			}
			if pytext.Fold(named) != pytext.Fold(family) {
				continue
			}
		}
		chosen = append(chosen, scriptLine(script, pine.Users(rules, script.ID), origin, details))
	}
	page, err := pageOf(chosen, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	return compacted(page), nil
}

func (r *Research) pineGet(ctx context.Context, a *pyjson.Object) (any, error) {
	id := a.Text("script_id")
	script, err := r.Scripts.Script(id)
	if err != nil {
		return nil, err
	}
	number := int(whole(a, "version"))
	if number == 0 {
		number = script.Version
	}
	source := script.Source
	if number != script.Version {
		if _, source, err = r.Scripts.Version(id, number); err != nil {
			return nil, err
		}
	}
	rules, err := r.rules()
	if err != nil {
		return nil, err
	}
	origin := r.originOf(id, number, func() (string, error) { return source, nil })
	details := r.detailsOf(id)
	var how *pyjson.Object
	if details != nil {
		if how, err = r.Details.How(id); err != nil {
			return nil, err
		}
	}
	var checked any
	if r.RuleChecks != nil && script.Kind != pine.Library {
		found, err := r.RuleChecks.OfVersion(ctx, id, number)
		if err != nil {
			if refused, is := asRefused(err); !is || refused.Kind != refuse.NotPossible {
				return nil, err
			}
		} else if found != nil {
			checked = saidRuleCheck(found)
		}
	}
	answer := scriptLine(script, pine.Users(rules, id), origin, details).Set("rule_check", checked)
	if details != nil {
		said := pyjson.Obj("text", "", "revision", 0)
		if held, is := details.Get("how").(*pyjson.Object); is && held.Has("revision") {
			said.Set("revision", held.Get("revision"))
		}
		if how != nil {
			text := how.Text("text")
			said = pyjson.Obj("text", pytext.Head(text, howSaid), "cut", pytext.Len(text) > howSaid, "revision", how.Get("revision"),
				"by", how.Get("by"), "at", how.Get("at"), "from", how.Get("from"))
		}
		answer.Set("how_it_works", said).Set("picture", details.Get("picture"))
	}
	versions := []any{}
	for _, one := range script.Versions {
		versions = append(versions, pyjson.Obj("number", one.Number, "saved_at", one.SavedAt, "size", one.Size, "made_by", orNone(one.MadeBy)))
	}
	var pineVersion any
	if script.PineVersion != 0 {
		pineVersion = script.PineVersion
	}
	answer.Set("description", script.Description).Set("pine_version", pineVersion).Set("library_name", orNone(script.LibraryName)).
		Set("version", number).Set("current_version", script.Version).Set("versions", versions).Set("source", source)
	return compacted(answer), nil
}

// saidRuleCheck is a rule check as Claude reads it: its verdict, each finding with where and what to change, the alerts to
// add.
func saidRuleCheck(report *pyjson.Object) *pyjson.Object {
	findings, alerts, candidates := []any{}, []any{}, []any{}
	for _, finding := range report.Objects("findings") {
		said := &pyjson.Object{}
		for _, key := range []string{"id", "area", "level", "message", "fix", "excerpt", "through"} {
			if value := finding.Get(key); value != nil {
				said.Set(key, value)
			}
		}
		places := []any{}
		for _, place := range finding.Objects("places") {
			if len(places) == rulePlaces {
				break
			}
			file := place.Get("file")
			if !pyjson.Truthy(file) {
				file = "script"
			}
			places = append(places, pytext.Str(file)+":"+pytext.Str(place.Get("line")))
		}
		findings = append(findings, said.Set("places", places))
	}
	for _, alert := range report.Objects("alerts") {
		alerts = append(alerts, alert.Get("title"))
	}
	for _, candidate := range report.Objects("candidates") {
		candidates = append(candidates, picked(candidate, []string{"title", "condition", "call", "line"}))
	}
	var tested any
	if found, is := report.Get("tested").(*pyjson.Object); is && found.Len() > 0 {
		said := &pyjson.Object{}
		for _, key := range []string{"settings", "at", "spoken", "days", "checkpoints", "history", "alerts"} {
			if value := found.Get(key); value != nil {
				said.Set(key, value)
			}
		}
		tested = said
	}
	return pyjson.Obj("verdict", report.Get("verdict"), "findings", findings, "alerts", alerts, "candidates", candidates,
		"whole_because", report.Get("whole_because"), "tested", tested)
}

func (r *Research) studies() (Studies, error) {
	if r.Studies == nil {
		return nil, refuse.NotPossiblef("Pine studies are not available here (the admin's MCP endpoint is off)")
	}
	return r.Studies, nil
}

// study runs one, refused when there is none.
func (r *Research) study(ctx context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error) {
	studies, err := r.studies()
	if err != nil {
		return nil, err
	}
	return studies.Study(ctx, mode, request)
}

// whichScript names in a request the script a study runs: a source not saved yet, or a saved one.
func whichScript(request *pyjson.Object, a *pyjson.Object) *pyjson.Object {
	if source := a.Text("source"); source != "" {
		name := a.Text("name")
		if name == "" {
			name = "Draft"
		}
		return request.Set("source", source).Set("name", name)
	}
	return request.Set("script", pyjson.Obj("id", a.Text("script_id"), "version", versionAsked(whole(a, "version"))))
}

func objectOf(value any) *pyjson.Object {
	if object, is := value.(*pyjson.Object); is && object != nil {
		return object
	}
	return &pyjson.Object{}
}

func listOf(value any) []any {
	if list, is := value.([]any); is && list != nil {
		return list
	}
	return []any{}
}

var oneOfTheTwo = refuse.NotPossiblef("Name a saved script (script_id, version) or give a source not saved yet, one of them")

func (r *Research) pineRuleCheck(ctx context.Context, a *pyjson.Object) (any, error) {
	source, id, version := a.Text("source"), a.Text("script_id"), whole(a, "version")
	if (source != "") == (id != "") {
		return nil, oneOfTheTwo
	}
	if test, _ := a.Get("test").(bool); !test {
		if id != "" {
			if r.RuleChecks == nil {
				return nil, refuse.NotPossiblef("The rule check is not available here")
			}
			report, err := r.RuleChecks.OfVersion(ctx, id, int(version))
			if err != nil {
				return nil, err
			}
			if report == nil {
				return nil, refuse.NotPossiblef("A library: it is checked through the scripts that import it")
			}
			return compacted(saidRuleCheck(report)), nil
		}
		name := a.Text("name")
		if name == "" {
			name = "Draft"
		}
		found, err := r.study(ctx, "check", pyjson.Obj("source", source, "name", name))
		if err != nil {
			return nil, err
		}
		static, _ := found.Get("rule_check").(*pyjson.Object)
		if static == nil || static.Len() == 0 {
			return nil, refuse.NotPossiblef("The checker is not built here (npm run build:checker)")
		}
		check := static.In("check")
		findings, verdict := rulecheck.Combined(check, nil)
		report := check.Clone().Set("alert_calls", check.Get("alertCalls")).Set("whole_because", check.Get("wholeBecause")).
			Set("findings", findings).Set("verdict", verdict)
		return compacted(saidRuleCheck(report)), nil
	}
	request := pyjson.Obj("asset", a.Get("asset"), "bars", a.Get("bars"), "side", a.Get("side"),
		"inputs", objectOf(a.Get("inputs")), "history_days", a.Get("history_days"))
	if first := day(a, "start_day"); first != nil {
		from, to, err := periodOf(*first, day(a, "end_day"), mostStudyDays)
		if err != nil {
			return nil, err
		}
		if err := refuseLockBox(r.Journal, from, to); err != nil {
			return nil, err
		}
		request.Set("from", from.String()).Set("to", to.String()).Set("timezone", r.Zone.String())
	} else {
		avoid := []any{}
		if box := r.Journal.LockBox(); box != nil {
			var until any
			if box.To != nil {
				until = box.To.String()
			}
			avoid = append(avoid, []any{box.From.String(), until})
		}
		request.Set("avoid", avoid)
	}
	answer, err := r.study(ctx, "rule", whichScript(request, a))
	if err != nil {
		return nil, err
	}
	if !pyjson.Truthy(answer.Get("ok")) {
		return compacted(answer), nil
	}
	if id != "" && r.RuleChecks != nil {
		if err := r.RuleChecks.KeepAnswer(ctx, id, int(version), answer); err != nil {
			return nil, err
		}
	}
	check := objectOf(objectOf(answer.Get("static")).Get("check"))
	report := check.Clone().Set("whole_because", check.Get("wholeBecause")).Set("findings", answer.Get("findings")).
		Set("verdict", answer.Get("verdict")).Set("tested", answer.Get("tested"))
	return compacted(saidRuleCheck(report)), nil
}

var clockPattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d\n?$`)

// tradingHours are a run's, and the timezone they are read in, as its settings say them.
func (r *Research) tradingHours(settings *pyjson.Object) (zone string, start, end int) {
	zone, _ = settings.Get("market_timezone").(string)
	if zone == "" || zone == "trading" {
		if zone, _ = settings.Get("timezone").(string); zone == "" {
			zone = r.Zone.String()
		}
	}
	number := func(key string, usual int) int {
		if n, is := pyjson.Real(settings.Get(key)); is {
			return int(n)
		}
		return usual
	}
	return zone, number("trading_start_hour", 8), number("trading_end_hour", 22)
}

// liveHours are the live rules' trading hours; the trading timezone's 8 to 22 when they cannot be read.
func (r *Research) liveHours() (zone string, start, end int) {
	if config, err := r.Config(); err == nil {
		if trading, err := hours.Of(config); err == nil {
			return trading.Zone.String(), trading.Start, trading.End
		}
	}
	return r.Zone.String(), 8, 22
}

// shownWindow is the hours chart_view shows: start to end in the trading timezone, or the day's trading hours.
func (r *Research) shownWindow(on pytime.Date, zone string, startHour, endHour int, start, end string) ([]any, error) {
	for _, said := range []string{start, end} {
		if said != "" && !clockPattern.MatchString(said) {
			return nil, refuse.NotPossiblef("start and end are HH:MM, in the trading timezone")
		}
	}
	market, err := pytime.Zone(zone)
	if err != nil {
		return nil, err
	}
	begin := on.Localize(startHour, 0, 0, market)
	finish := on.Add(1).Localize(0, 0, 0, market)
	if endHour < 24 {
		finish = on.Localize(endHour, 0, 0, market)
	}
	at := func(said string) time.Time {
		return on.Localize(int(said[0]-'0')*10+int(said[1]-'0'), int(said[3]-'0')*10+int(said[4]-'0'), 0, r.Zone)
	}
	if start != "" {
		begin = at(start)
	}
	if end != "" {
		finish = at(end)
	}
	if !finish.After(begin) {
		return nil, refuse.NotPossiblef("end comes after start, on the day asked")
	}
	return []any{begin.Unix(), finish.Unix()}, nil
}

var notTraded = []string{"refused", "failed", "unpriced"} // the fates of a run's signals that made no trade

func ofDay(rows []*pyjson.Object, on pytime.Date) []any {
	chosen := []any{}
	for _, row := range rows {
		if row.Get("day") == on.String() {
			chosen = append(chosen, row)
		}
	}
	return chosen
}

// runDay is what a finished run ran and made on a day, as chart_view asks the study.
type runDay struct {
	parts         *dayindicator.Parts
	trades        []any
	signals, days []*pyjson.Object
}

func (r *Research) runDay(id string, on pytime.Date) (*runDay, error) {
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	folder, err := runs.FolderOf(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	found := &runDay{}
	if found.parts, err = r.Drawn.Run(folder, on); err != nil {
		return nil, unknownRun(err, id)
	}
	trades, err := runs.Trades(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	found.trades = ofDay(trades, on)
	if found.signals, err = runs.Signals(id); err != nil {
		return nil, unknownRun(err, id)
	}
	if found.days, err = runs.Days(id); err != nil {
		return nil, unknownRun(err, id)
	}
	return found, nil
}

func (r *Research) chartView(ctx context.Context, a *pyjson.Object) (any, error) {
	source, id, asset := a.Text("source"), a.Text("script_id"), a.Text("asset")
	on := *day(a, "day")
	if id != "" && source != "" {
		return nil, refuse.NotPossiblef("Name a saved script (script_id, version) or give a source not saved yet, not both")
	}
	if err := refuseLockBox(r.Journal, on, on); err != nil {
		return nil, err
	}
	plots, _ := a.Get("plots").([]any)
	if len(plots) > 8 {
		return nil, refuse.NotPossiblef("8 plots at most")
	}
	request := pyjson.Obj("day", on.String(), "timezone", r.Zone.String(), "rows", a.Get("rows"), "picture", a.Get("picture"),
		"plots", listOf(a.Get("plots")))
	notes := []any{}
	mapping, _ := a.Get("alerts").(*pyjson.Object)
	var chart *pyjson.Object
	given := objectOf(a.Get("inputs"))
	historyDays := a.Get("history_days")
	zone, startHour, endHour := r.liveHours()
	var ran *pyjson.Object // the run's script, libraries and inputs
	if run := a.Text("run_id"); run != "" {
		found, err := r.runDay(run, on)
		if err != nil {
			return nil, err
		}
		parts := found.parts
		var regime any
		for _, line := range found.days {
			if line.Get("day") == on.String() {
				regime = line.Get("regime")
				break
			}
		}
		zone, startHour, endHour = r.tradingHours(parts.Settings)
		chart = parts.Chart
		fates, untraded := &pyjson.Object{}, []any{}
		for _, signal := range found.signals {
			if signal.Get("day") != on.String() {
				continue
			}
			fate, _ := signal.Get("fate").(string)
			count(fates, fate)
			if !slices.Contains(notTraded, fate) {
				continue
			}
			at := signal.Get("decided_at")
			if !pyjson.Truthy(at) {
				at = signal.Get("arrived_at")
			}
			reason, _ := signal.Get("reason").(string)
			untraded = append(untraded, pyjson.Obj("at", at, "action", signal.Get("action"), "fate", signal.Get("fate"),
				"rule", signal.Get("rule"), "reason", orNone(pytext.Head(reason, 200))))
		}
		var byFate any
		if fates.Len() > 0 {
			byFate = fates
		}
		request.Set("engine", []any{parts.Begin, parts.End}).Set("trades", found.trades).Set("regime", regime).
			Set("signals_by_fate", byFate).Set("signals", untraded)
		if historyDays == nil {
			historyDays = parts.HistoryDays
		}
		request.Set("history_days", historyDays)
		if alerts, _ := parts.Alerts.([]any); mapping == nil && len(alerts) > 0 {
			mapping = &pyjson.Object{}
			for _, one := range alerts {
				if entry, is := one.(*pyjson.Object); is && entry.Text("title") != "" {
					mapping.Set(entry.Text("title"), entry.Get("action"))
				}
			}
		}
		notes = append(notes, parts.Notes...)
		if source == "" && id == "" && parts.Script != nil {
			kept := []any{}
			version := parts.Script.Get("version")
			if pyjson.Equal(parts.InputsVersion, version) {
				for _, one := range parts.Inputs {
					kept = append(kept, objectOf(one).Clone())
				}
			}
			if len(parts.Inputs) > 0 && len(kept) == 0 {
				notes = append(notes, "The run's inputs were set for version "+pytext.Str(parts.InputsVersion)+" of its script: "+
					"version "+pytext.Str(version)+" is shown with its own.")
			}
			for input, value := range given.All() {
				at := slices.IndexFunc(kept, func(one any) bool { return one.(*pyjson.Object).Get("id") == input })
				if at < 0 {
					kept = append(kept, pyjson.Obj("id", input, "value", value))
				} else {
					kept[at].(*pyjson.Object).Set("value", value)
				}
			}
			ran = pyjson.Obj("script", parts.Script, "libraries", parts.Libraries, "inputs", kept)
			request.Set("parts", ran)
		} else if parts.Script == nil && source == "" && id == "" {
			notes = append(notes, "TradingView's alerts made this run's signals: its trades and signals on the prices alone.")
		}
	} else if historyDays != nil {
		request.Set("history_days", historyDays)
	}
	if chart == nil && asset == "" {
		return nil, refuse.NotPossiblef("Name the asset (a ref of data_assets), or a run whose day it is (run_id)")
	}
	var shownAsset, side, bars any
	if asset != "" {
		provider, key, _ := strings.Cut(asset, "/")
		shownAsset = pyjson.Obj("provider", provider, "key", key)
	} else {
		shownAsset = chart.Get("asset")
	}
	if side = a.Get("side"); !pyjson.Truthy(side) && chart != nil {
		side = chart.Get("side")
	}
	if !pyjson.Truthy(side) {
		side = "bid"
	}
	word := a.Text("bars")
	if word == "" && chart != nil {
		bars = chart.Get("bars")
	}
	if !pyjson.Truthy(bars) {
		if word == "" {
			word = "1"
		}
		read, err := study.BarsOf(word)
		if err != nil {
			return nil, err
		}
		bars = read.Object()
	}
	shown := pyjson.Obj("asset", shownAsset, "side", side, "bars", bars)
	if ran != nil {
		ran.Set("chart", shown)
	} else {
		at := objectOf(shownAsset)
		request.Set("asset", pytext.Str(at.Get("provider"))+"/"+pytext.Str(at.Get("key"))).Set("side", side).
			Set("bars", barsWord(objectOf(bars))).Set("inputs", given)
		if source != "" || id != "" {
			whichScript(request, a)
		}
	}
	window, err := r.shownWindow(on, zone, startHour, endHour, a.Text("start"), a.Text("end"))
	if err != nil {
		return nil, err
	}
	request.Set("alerts", objectOf(mapping)).Set("view", window).
		Set("hours", pyjson.Obj("zone", zone, "start_hour", startHour, "end_hour", endHour))
	answer, err := r.study(ctx, "view", request)
	if err != nil {
		return nil, err
	}
	if !pyjson.Truthy(answer.Get("ok")) {
		return compacted(answer), nil
	}
	drawn, _ := answer.Get("picture").(*pyjson.Object)
	answer = answer.Clone()
	answer.Delete("picture")
	if len(notes) > 0 {
		answer.Set("notes", notes)
	}
	if drawn == nil || drawn.Len() == 0 {
		return compacted(answer), nil
	}
	answer.Set("picture", picked(drawn, []string{"width", "height", "plots", "title"}))
	png, err := base64.StdEncoding.DecodeString(drawn.Text("png"))
	if err != nil {
		return nil, err
	}
	return endpoint.Pictured{Answer: compacted(answer), PNG: png}, nil
}

// barsWord is a rule's bars in the one word a study is asked them by: R60, or a timeframe.
func barsWord(bars *pyjson.Object) string {
	if bars.Get("type") == "range" {
		return "R" + pytext.Str(bars.Get("ticks"))
	}
	return bars.Text("timeframe")
}

func (r *Research) pineCheck(ctx context.Context, a *pyjson.Object) (any, error) {
	source, id := a.Text("source"), a.Text("script_id")
	if (source != "") == (id != "") {
		return nil, refuse.NotPossiblef("Give a source, or a script_id, one of them")
	}
	answer, err := r.study(ctx, "check", whichScript(&pyjson.Object{}, a))
	if err != nil {
		return nil, err
	}
	return compacted(answer), nil
}

// studyRequest is what a study of a script on recorded bars is asked with, and the days it covers.
func (r *Research) studyRequest(a *pyjson.Object, alerts *pyjson.Object, alertCalls string) (*pyjson.Object, pytime.Date, pytime.Date, error) {
	var none pytime.Date
	if (a.Text("source") != "") == (a.Text("script_id") != "") {
		return nil, none, none, oneOfTheTwo
	}
	first, last, err := periodOf(*day(a, "start_day"), day(a, "end_day"), mostStudyDays)
	if err != nil {
		return nil, none, none, err
	}
	if err := refuseLockBox(r.Journal, first, last); err != nil {
		return nil, none, none, err
	}
	if alertCalls != "ignore" && alertCalls != "message" {
		return nil, none, none, refuse.NotPossiblef("alert_calls is ignore or message")
	}
	request := pyjson.Obj("asset", a.Get("asset"), "bars", a.Get("bars"), "side", a.Get("side"), "inputs", objectOf(a.Get("inputs")),
		"from", first.String(), "to", last.String(), "timezone", r.Zone.String(), "alerts", objectOf(alerts), "alert_calls", alertCalls)
	return whichScript(request, a), first, last, nil
}

func (r *Research) pineRun(ctx context.Context, a *pyjson.Object) (any, error) {
	request, _, _, err := r.studyRequest(a, nil, "ignore")
	if err != nil {
		return nil, err
	}
	request.Set("warmup_days", a.Get("warmup_days")).Set("points", a.Get("points")).Set("plots", listOf(a.Get("plots"))).
		Set("alert_titles", listOf(a.Get("alert_titles"))).Set("max_alerts", a.Get("max_alerts"))
	answer, err := r.study(ctx, "run", request)
	if err != nil {
		return nil, err
	}
	return fitted(compactedObject(answer)), nil
}

func (r *Research) pineSignals(ctx context.Context, a *pyjson.Object) (any, error) {
	alerts, _ := a.Get("alerts").(*pyjson.Object)
	request, _, _, err := r.studyRequest(a, alerts, a.Text("alert_calls"))
	if err != nil {
		return nil, err
	}
	if days := a.Get("history_days"); days != nil {
		request.Set("history_days", days)
	}
	answer, err := r.study(ctx, "signals", request)
	if err != nil {
		return nil, err
	}
	return compacted(answer), nil
}

func (r *Research) pineCompare(ctx context.Context, a *pyjson.Object) (any, error) {
	alerts, _ := a.Get("alerts").(*pyjson.Object)
	request, first, last, err := r.studyRequest(a, alerts, "ignore")
	if err != nil {
		return nil, err
	}
	indice := a.Text("indice")
	request.Set("indice", indice)
	found, err := r.study(ctx, "signals", request)
	if err != nil {
		return nil, err
	}
	if !pyjson.Truthy(found.Get("ok")) {
		return compacted(found), nil
	}
	tolerance := int(whole(a, "tolerance_seconds"))
	if tolerance < 1 || tolerance > 3600 {
		read, err := study.BarsOf(a.Text("bars"))
		if err != nil {
			return nil, err
		}
		tolerance = compared.DefaultTolerance(read.Object())
	}
	var ours []*pyjson.Object
	for _, signal := range found.Objects("signals") {
		at, _, err := pytime.Parse(signal.Text("bar_time"))
		if err != nil {
			return nil, err
		}
		ours = append(ours, signal.Clone().Set("bar_time", at))
	}
	days, pairs := []any{}, []any{}
	paired, onlyScript, onlyTradingView := 0, 0, 0
	for on := first; !on.After(last); on = on.Add(1) {
		theirs, err := r.Others.OtherSignals(ctx, indice, on)
		if err != nil {
			return nil, err
		}
		var mine []*pyjson.Object
		for _, signal := range ours {
			if at, is := signal.Get("bar_time").(time.Time); is && pytime.DateOf(at.In(r.Zone)) == on {
				mine = append(mine, signal)
			}
		}
		set := compared.Compare(mine, theirs, tolerance)
		days = append(days, pyjson.Obj("day", on.String(), "paired", set.Paired, "only_script", set.OnlyWATA,
			"only_tradingview", set.OnlyTradingView))
		paired, onlyScript, onlyTradingView = paired+set.Paired, onlyScript+set.OnlyWATA, onlyTradingView+set.OnlyTradingView
		for _, row := range set.Rows {
			pairs = append(pairs, pyjson.Obj("at", row.At, "action", row.Action, "delta_seconds", pyjson.OrNull(row.Delta),
				"script", row.WATA != nil, "tradingview", row.TradingView != nil))
		}
	}
	shown := max(0, min(whole(a, "rows"), mostComparedRows))
	return compacted(pyjson.Obj("tolerance_seconds", tolerance, "days", days, "paired", paired, "only_script", onlyScript,
		"only_tradingview", onlyTradingView, "rows", pairs[:min(int(shown), len(pairs))], "rows_total", len(pairs),
		"signals_total", found.Get("signals_total"))), nil
}

func (r *Research) pineSave(ctx context.Context, a *pyjson.Object) (any, error) {
	source, name, id, description := a.Text("source"), a.Text("name"), a.Text("script_id"), a.Text("description")
	draft := name
	if draft == "" {
		draft = "Draft"
	}
	checked, err := r.study(ctx, "check", pyjson.Obj("source", source, "name", draft))
	if err != nil {
		return nil, err
	}
	if !pyjson.Truthy(checked.Get("ok")) {
		return compacted(pyjson.Obj("saved", false, "check", checked)), nil
	}
	var saved pine.Script
	if id != "" {
		script, err := r.Scripts.Script(id)
		if err != nil {
			return nil, err
		}
		if script.MadeBy != claude {
			return nil, refuse.NotPossiblef("%s is the operator's: save the change as a new script, under a new name", pytext.Repr(script.Name))
		}
		change := pine.Change{Source: &source, MadeBy: claude}
		if description != "" {
			change.Description = &description
		}
		if saved, err = r.Scripts.Save(id, script.Version, change); err != nil {
			return nil, err
		}
	} else {
		if name == "" {
			return nil, refuse.NotPossiblef("A new script needs a name")
		}
		if most := r.Limits.Scripts; int64(r.Scripts.CountMadeBy(claude)) >= int64(most) {
			return nil, refuse.NotPossiblef("Claude keeps %d scripts at most: pine_delete one first", most)
		}
		if saved, err = r.Scripts.Create(pine.Draft{Name: name, Source: source, Description: description, MadeBy: claude}); err != nil {
			return nil, err
		}
	}
	if r.RuleChecks != nil && saved.Kind != pine.Library {
		// Its rule check made in the background, as for a version the operator saves.
		r.RuleChecks.NoticedVersion(saved.ID, saved.Version)
	}
	return compacted(pyjson.Obj("saved", true, "id", saved.ID, "name", saved.Name, "kind", string(saved.Kind), "version", saved.Version,
		"inputs", checked.Get("inputs"), "plots", checked.Get("plots"), "warnings", checked.Get("warnings"))), nil
}

func (r *Research) pineDelete(_ context.Context, a *pyjson.Object) (any, error) {
	id := a.Text("script_id")
	script, err := r.Scripts.Script(id)
	if err != nil {
		return nil, err
	}
	if script.MadeBy != claude {
		return nil, refuse.NotPossiblef("Claude removes only its own scripts")
	}
	if err := r.Scripts.Delete(id, func(found pine.Script) ([]string, error) { return r.Rules.UsersOf(found.ID) }); err != nil {
		return nil, err
	}
	return pyjson.Obj("removed", script.ID, "name", script.Name), nil
}
