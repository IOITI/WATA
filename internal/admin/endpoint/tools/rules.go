package tools

// Signal rules: what the TA engine runs (each rule a script on an asset's bars, its alerts mapped to signals), live or in
// shadow, and each shadow rule's days traded on paper. Read here; Claude's own shadow rules are made in shadow.go, once
// the operator switched them on. Going live is the operator's alone.

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/admin/compared"
	"github.com/IOITI/wata/internal/admin/edgeguard"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/enginemonitor"
	"github.com/IOITI/wata/internal/admin/livechecks"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/signalrules"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Engine is what the TA engine and the trader wrote down: signals raised and received, and the engine's states.
type Engine interface {
	OtherSignals(ctx context.Context, indice string, day pytime.Date) ([]*pyjson.Object, error)
	Signals(ctx context.Context, which enginemonitor.Which, limit int) ([]*pyjson.Object, error)
	RuleStates(ctx context.Context) (*pyjson.Object, error)
	State(ctx context.Context) (*pyjson.Object, error)
}

// EdgeWatch judges the trades since each reference run.
type EdgeWatch interface {
	Judgements(ctx context.Context, maxAge time.Duration) (*edgeguard.Judgements, error)
}

// LiveChecks is what the tools may read of the live check: a rule's days side by side, and one day whole.
type LiveChecks interface {
	Summary(ctx context.Context, rule string, first, last *pytime.Date) (*pyjson.Object, error)
	Day(ctx context.Context, rule string, day pytime.Date) (*pyjson.Object, error)
}

// Readiness reads a rule's script as a rule, as going live reads it; nil where the checker is not built.
type Readiness interface {
	ForReadiness(ctx context.Context, rule *pine.Rule) (*pyjson.Object, error)
}

// barsLabel is the bars of a rule in one word: 5 (minutes), 45S (seconds) or R60 (range of 60 ticks).
func barsLabel(chart *pyjson.Object) string {
	if chart.Get("type") == "time" {
		return pytext.Str(chart.Get("timeframe"))
	}
	return "R" + pytext.Str(chart.Get("ticks"))
}

// edgeLine is a rule's Edge Watch in short: the verdict of its paper trades against its reference, and why.
func edgeLine(entry *pyjson.Object) any {
	if entry == nil || entry.Len() == 0 || pyjson.Truthy(entry.Get("off")) {
		return nil
	}
	track := objectOf(entry.In("tracks").Get("paper"))
	line := pyjson.Obj("reference", entry.In("reference").Get("run_id"), "since", entry.Get("since"))
	return extend(line, picked(track, []string{"verdict", "reasons", "n", "cumulative", "rank", "drawdown_rank", "streak_rank",
		"cusum", "h", "trades_to_tell", "progress", "sample"}))
}

// keyed are a list's entries by a key, each with another, in their order.
func keyed(rule *pyjson.Object, list, key, value string) *pyjson.Object {
	found := &pyjson.Object{}
	for _, entry := range objectsOf(rule.Get(list)) {
		found.Set(pytext.Str(entry.Get(key)), entry.Get(value))
	}
	return found
}

type ruleFacts struct {
	state, paper, edge, origin *pyjson.Object
	readiness                  []string
}

func ruleLine(rule *pyjson.Object, script *pine.Script, facts ruleFacts) *pyjson.Object {
	var name, latest any
	if script != nil {
		name, latest = script.Name, script.Version
	}
	asset, pinned := rule.In("asset"), rule.In("script")
	line := pyjson.Obj(
		"id", rule.Get("id"), "name", rule.Get("name"), "mode", rule.Get("mode"), "made_by", rule.Get("made_by"),
		"indice", rule.Get("indice"), "asset", pytext.Str(asset.Get("provider"))+"/"+pytext.Str(asset.Get("key")), "side", rule.Get("side"),
		"bars", barsLabel(rule.In("bars")),
		// Its own days of bars before each engine day; None: the engine's.
		"history_days", rule.Get("history_days"),
		"script", pyjson.Obj("id", pinned.Get("id"), "version", pinned.Get("version"), "name", name, "latest_version", latest),
		"inputs", keyed(rule, "inputs", "id", "value"),
		"alerts", keyed(rule, "alerts", "title", "action"),
		"updated_at", rule.Get("updated_at"), "mode_changed_at", rule.Get("mode_changed_at"),
		"engine", nil,
		"paper", orNothing(facts.paper),
		// Its paper trades against its reference (Edge Watch): broken, worth watching, as expected...
		"edge_watch", edgeLine(facts.edge),
		// What keeps it from going live, as the Signal rules page's checks say (the operator's alone to switch).
		"readiness", facts.readiness,
	)
	if facts.state != nil && facts.state.Len() > 0 {
		line.Set("engine", picked(facts.state, []string{"state", "detail", "last_bar_time", "last_alert_at", "updated_at"}))
	}
	if facts.origin != nil && facts.origin.Len() > 0 {
		// Its script taken from LuxAlgo's Library or made from one of its indicators: under that licence.
		line.In("script").Set("origin", facts.origin)
	}
	return line
}

func (r *Research) ruleTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "rule_list", Run: r.ruleList},
		{Name: "edge_watch", Run: r.edgeWatch},
		{Name: "rule_compare", Run: r.ruleCompare},
		{Name: "rule_live_check", Run: r.ruleLiveCheck},
		{Name: "rule_shadow_save", Jobs: true, Run: r.ruleShadowSave},
		{Name: "rule_shadow_remove", Run: r.ruleShadowRemove},
		{Name: "rule_set_reference", Run: r.ruleSetReference},
	}
}

func (r *Research) ruleList(ctx context.Context, _ *pyjson.Object) (any, error) {
	var paper *pyjson.Object
	if r.Backtests != nil {
		paper = r.Backtests.Paper(true)
	}
	loaded, err := r.Rules.Load()
	if err != nil {
		return nil, livechecks.Said(err)
	}
	origins := make([]*pyjson.Object, len(loaded.Rules))
	for i, rule := range loaded.Rules {
		if r.Origins != nil {
			pin := rule.Script
			origins[i] = r.Origins.Of(pin.ID, pin.Version, func() (string, error) { return r.Scripts.Source(pin.ID, pin.Version) })
		}
	}
	scripts := map[string]pine.Script{}
	for _, script := range r.Scripts.All() {
		scripts[script.ID] = script
	}
	states, err := r.Signals.RuleStates(ctx)
	if err != nil {
		return nil, err
	}
	var judged *edgeguard.Judgements
	if r.EdgeWatch != nil {
		if judged, err = r.EdgeWatch.Judgements(ctx, edgeguard.Fresh); err != nil {
			return nil, err
		}
	}
	now := r.Now().UTC()
	lines := []any{}
	for i := range loaded.Rules {
		rule := &loaded.Rules[i]
		facts := ruleFacts{state: states.In(rule.ID), paper: paper.In("rules").In(rule.ID), origin: origins[i]}
		edge := signalrules.Edge{Off: true}
		if judged != nil {
			edge = signalrules.Edge{}
			if entry := judged.Rule(rule.ID); entry != nil {
				facts.edge = entry.Object()
				if entry.Paper != nil {
					edge.Paper = entry.Paper.Judgement
				}
			}
		}
		var check *pyjson.Object
		if r.Readiness != nil {
			if check, err = r.Readiness.ForReadiness(ctx, rule); err != nil {
				return nil, livechecks.Said(err)
			}
		}
		if facts.readiness, err = signalrules.Unmet(rule.Kept, facts.state, edge, now, r.Zone, check); err != nil {
			return nil, err
		}
		if facts.readiness == nil {
			facts.readiness = []string{}
		}
		var script *pine.Script
		if found, there := scripts[rule.Script.ID]; there {
			script = &found
		}
		lines = append(lines, ruleLine(rule.Kept, script, facts))
	}
	return compacted(pyjson.Obj("rules", lines, "shadow_rules_switch", r.Limits.ShadowAllowed)), nil
}

func (r *Research) edgeWatch(ctx context.Context, a *pyjson.Object) (any, error) {
	if r.EdgeWatch == nil {
		return nil, refuse.NotPossiblef("Edge Watch is off: backtests are switched off in the configuration")
	}
	judged, err := r.EdgeWatch.Judgements(ctx, edgeguard.Fresh)
	if err != nil {
		return nil, err
	}
	owner := a.Text("owner")
	found := judged.Live
	if owner != "live" {
		found = judged.Rule(owner)
	}
	if found == nil {
		if owner == "live" {
			return nil, refuse.NotPossiblef("No live reference: the operator chooses one on a replay's page")
		}
		return nil, refuse.NotPossiblef("No rule %s with a reference run (rule_set_reference)", pytext.Repr(owner))
	}
	entry := found.Object()
	answer := picked(entry, []string{"owner", "name", "mode", "reference", "since", "model", "verdict", "main"})
	tracks := &pyjson.Object{}
	for name, value := range entry.In("tracks").All() {
		track := objectOf(value)
		said := &pyjson.Object{}
		for key, item := range track.All() {
			if key != "reference" && key != "path" {
				said.Set(key, item)
			}
		}
		path := []any{}
		for _, step := range objectsOf(track.Get("path")) {
			path = append(path, step.Get("cumulative"))
		}
		tracks.Set(name, said.Set("path", path))
	}
	var cone any
	if held := entry.In("cone"); held != nil && held.Len() > 0 {
		// Every fifth point past the first ten, the levels' cumulative result there: what fits an answer.
		numbers, sums := sequence(held.Get("n")), sequence(held.Get("cumulative"))
		points := []any{}
		for place := range min(len(numbers), len(sums)) {
			if place < 10 || place%5 == 0 {
				points = append(points, pyjson.Obj("n", numbers[place], "cumulative", sums[place]))
			}
		}
		cone = pyjson.Obj("levels", held.Get("levels"), "points", points)
	}
	return compacted(answer.Set("tracks", tracks).Set("cone", cone).Set("guard", judged.Guard())), nil
}

func (r *Research) ruleCompare(ctx context.Context, a *pyjson.Object) (any, error) {
	rule, err := r.Rules.Rule(a.Text("rule_id"))
	if err != nil {
		return nil, livechecks.Said(err)
	}
	of := *day(a, "day")
	wata, err := r.Signals.Signals(ctx, enginemonitor.Which{From: &of, To: &of, Rule: &rule.ID}, 2000)
	if err != nil {
		return nil, err
	}
	others, err := r.Signals.OtherSignals(ctx, rule.Indice, of)
	if err != nil {
		return nil, err
	}
	tolerance := whole(a, "tolerance_seconds")
	if tolerance < 1 || tolerance > 3600 {
		tolerance = int64(compared.DefaultTolerance(rule.Kept.In("bars")))
	}
	found := compared.Compare(wata, others, int(tolerance))
	rows := []any{}
	for _, row := range found.Rows {
		rows = append(rows, pyjson.Obj("at", row.At, "action", row.Action, "delta_seconds", pyjson.OrNull(row.Delta),
			"wata", row.WATA != nil && row.WATA.Len() > 0, "tradingview", row.TradingView != nil && row.TradingView.Len() > 0))
	}
	return compacted(pyjson.Obj("day", of.String(), "indice", rule.Indice, "tolerance_seconds", found.Tolerance,
		"paired", found.Paired, "only_wata", found.OnlyWATA, "only_tradingview", found.OnlyTradingView, "rows", rows)), nil
}

func (r *Research) ruleLiveCheck(ctx context.Context, a *pyjson.Object) (any, error) {
	if r.LiveChecks == nil {
		return nil, refuse.NotPossiblef("The live check is off: backtests are switched off in the configuration")
	}
	rule, part := a.Text("rule_id"), a.Text("part")
	if part == "day" {
		of := day(a, "day")
		if of == nil {
			return nil, refuse.NotPossiblef("part day needs the day: day=YYYY-MM-DD")
		}
		found, err := r.LiveChecks.Day(ctx, rule, *of)
		if err != nil {
			return nil, livechecks.Said(err)
		}
		return compacted(found), nil
	}
	if part != "summary" && part != "calibration" {
		return nil, refuse.NotPossiblef("part is summary, day or calibration")
	}
	found, err := r.LiveChecks.Summary(ctx, rule, nil, nil)
	if err != nil {
		return nil, livechecks.Said(err)
	}
	if part == "calibration" {
		return compacted(picked(found, []string{"rule", "link", "template", "calibrated", "calibration"})), nil
	}
	calibration := objectOf(found.Get("calibration"))
	var last any
	if history := sequence(calibration.Get("history")); len(history) > 0 {
		last = history[0]
	}
	days := []any{}
	for _, line := range objectsOf(found.Get("days")) {
		results := &pyjson.Object{}
		for name, value := range objectOf(line.Get("figures")).All() {
			figures := objectOf(value)
			results.Set(name, []any{figures.Get("trades"), figures.Get("sum")})
		}
		days = append(days, pyjson.Obj("day", line.Get("day"), "present", line.Get("present"), "gap", line.Get("gap"), "results", results))
	}
	answer := picked(found, []string{"rule", "link", "strategy", "template", "calibrated", "period", "database",
		"tolerance_seconds", "summary"})
	return compacted(answer.Set("calibration", pyjson.Obj("now", calibration.Get("now"), "last_evening", last)).Set("days", days)), nil
}
