package tools

// Backtests: what can be asked, the runs and what they found, read in parts; and, for Claude's experiments, runs and
// sweeps asked for, waited on and removed.

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/autopsy"
	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/dayrisk"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/propfirm"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/requests"
)

// Backtests are the runs: read, asked for and removed.
type Backtests interface {
	RunDays
	Autopsy(ctx context.Context, id string, bars autopsy.Bars) (*pyjson.Object, error)
	Baseline(id string) (any, error)
	Breakdowns(id string) (*pyjson.Object, error)
	Cancel(id string) (*pyjson.Object, error)
	Checked(id string) (any, error)
	ChosenIn(id string) (*pyjson.Object, error)
	Paper(withReports bool) *pyjson.Object
	SetReference(id string) (*pyjson.Object, error)
	Decomposition(id string) (*pyjson.Object, error)
	Delete(id string) error
	Edge(id string) (any, error)
	Get(id string) (*pyjson.Object, error)
	IDs(chosen backtests.Filter) []string
	Judged(id string) (*verdict.Judgement, error)
	List(chosen backtests.Filter, from, most int) []*pyjson.Object
	Line() (running, waiting []string)
	Live(capital *float64) (settings.Settings, error)
	MeasureTurbos(first, last pytime.Date) (*pyjson.Object, error)
	ModelCheck(id string, by backtests.By) (*pyjson.Object, error)
	Offered(balance *float64) (*pyjson.Object, error)
	Reconciliation(id string) (any, error)
	RequestOf(id string) (*pyjson.Object, error)
	Research(id string) (*pyjson.Object, error)
	Risks(id string) (iter.Seq2[string, *dayrisk.Risk], error)
	RunCell(id string, cell int, titles *pyjson.Object, by backtests.By) (*pyjson.Object, error)
	SettingsOf(id string) (*pyjson.Object, error)
	StateOf(id string) (*pyjson.Object, error)
	Stress(id, kind string, by backtests.By) (*pyjson.Object, error)
	Sweep(id string) (*pyjson.Object, error)
	Switched(id string, rule backtests.OwnRule, asked *pyjson.Object, by backtests.By) (*pyjson.Object, error)
	TurboModel() *pyjson.Object
	WaitingOf(agent string) int
	WithoutCaps(id string, by backtests.By) (*pyjson.Object, error)
}

// Requester asks for a run as the Backtests form does.
type Requester interface {
	Ask(ctx context.Context, body *pyjson.Object, by backtests.By) (*pyjson.Object, error)
	Balance(ctx context.Context) (*float64, error)
}

const (
	barSizes     = "bar_sizes"
	mostCompared = 4
	// The turbo model is measured again by Claude only when it is older than this.
	modelFresh = 7 * 24 * time.Hour
	// Under the 60 s after which Claude Code ends a call: wait again for longer.
	mostWait       = 45
	mostWaitedRuns = 10
)

var (
	parts = []string{"summary", "edge", "breakdowns", "baseline", "sweep", "reconciliation", "model_check", "settings", "r_series",
		"autopsy", "decomposition", "sizes", "twin"}
	tradeOrders = []string{"time", "worst", "best"}
	fates       = []string{"executed", "refused", "failed", "unpriced", "closed", "ignored", "not_a_signal"}
	derivedRuns = []string{"stress", "noise_stress", "cell", "neighbours", "model_check", "caps_off", barSizes, string(backtests.TwoParts), string(backtests.Limit)}
	// The figures a run or a sweep's combination is told by in a list.
	headlineFigures = []string{"total_percent", "trades", "win_rate", "worst_drawdown", "profit_factor", "expectancy", "sample"}
)

// or is a value that says something, else the other.
func or(value, other any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return other
}

// sourceLine is what the signals of a run are, in a few fields.
func sourceLine(source *pyjson.Object) *pyjson.Object {
	kind := source.Get("kind")
	if kind != "pine" {
		line := pyjson.Obj("kind", kind, "signals", source.Get("signals"), "rule", source.Get("rule"))
		// A rule's signals: the versions of its script that raised them.
		if versions := source.Get("versions"); pyjson.Truthy(versions) {
			line.Set("versions", versions)
		}
		return line
	}
	rule := objectOf(source.Get("rule"))
	libraries, inputs, alerts := []any{}, &pyjson.Object{}, &pyjson.Object{}
	for _, one := range rule.Objects("libraries") {
		libraries = append(libraries, pyjson.Obj("name", one.Get("name"), "version", one.Get("version")))
	}
	for _, one := range rule.Objects("inputs") {
		inputs.Set(pytext.Str(one.Get("id")), one.Get("value"))
	}
	for _, one := range rule.Objects("alerts") {
		alerts.Set(pytext.Str(one.Get("title")), one.Get("action"))
	}
	return pyjson.Obj("kind", kind, "script", objectOf(rule.Get("script")).Clone().Set("name", rule.Get("name")),
		"libraries", libraries, "asset", rule.Get("asset"), "side", rule.Get("side"), "bars", rule.Get("bars"),
		"inputs", inputs, "alerts", alerts, "alert_calls", rule.Get("alert_calls"), "confidence_plot", rule.Get("confidence_plot"),
		"from_rule", source.Get("from_rule"))
}

// runLine is a run in a list: what it was asked, its state, and its headline.
func runLine(run *pyjson.Object) *pyjson.Object {
	status, source := objectOf(run.Get("status")), objectOf(run.Get("source"))
	said, _ := status.Get("error").(string)
	tags := run.Get("tags")
	line := pyjson.Obj(
		"id", run.Get("id"), "kind", run.Get("kind"), "name", run.Get("name"), "from", run.Get("from"), "to", run.Get("to"),
		"source", pyjson.Obj("kind", source.Get("kind"), "script", source.Get("script")),
		"turbos", run.Get("turbos"), "state", status.Get("state"), "error", orNone(pytext.Head(said, 600)),
		// A run that ended badly: how, where it was (the engine day, its bars), the memory then.
		"failure", status.Get("failure"),
		"position", run.Get("position"), "headline", run.Get("headline"), "stale", run.Get("stale"),
		"made_by", run.Get("made_by"), "experiment", run.Get("experiment"), "stress_of", run.Get("stress_of"),
		"noise_of", run.Get("noise_of"), "model_check_of", run.Get("model_check_of"), "tags", or(tags, []any{}),
		// The runs of the same things but their days, and a configuration's nightly run, replaced by the next one each
		// evening.
		"configuration", run.Get("configuration"), "nightly", run.Get("nightly"),
	)
	// A rule that WATA does not trade by, what its result rests on that nobody recorded, and the run it is the twin of.
	for _, key := range []string{"own_rules", "assumed", "switched_of"} {
		if value := run.Get(key); pyjson.Truthy(value) {
			line.Set(key, value)
		}
	}
	return line
}

func figuresLine(figures any) any {
	found, is := figures.(*pyjson.Object)
	if !is || found.Len() == 0 {
		return nil
	}
	line := picked(found, headlineFigures)
	return line.Set("sharpe", objectOf(found.Get("risk")).Get("sharpe"))
}

// withoutCurves is a summary without its long daily curves: the days tool reads them.
func withoutCurves(value any) any {
	switch value := value.(type) {
	case *pyjson.Object:
		if value == nil {
			return nil
		}
		left := &pyjson.Object{}
		for key, item := range value.All() {
			if key != "curve" && key != "cells_curves" {
				left.Set(key, withoutCurves(item))
			}
		}
		return left
	case []any:
		list := make([]any, len(value))
		for i, item := range value {
			list[i] = withoutCurves(item)
		}
		return list
	}
	return value
}

func summaryPart(run *pyjson.Object) *pyjson.Object {
	request, settings, summary := objectOf(run.Get("request")), objectOf(run.Get("settings")), objectOf(run.Get("summary"))
	var result, curve any
	if summary.Len() > 0 {
		result = withoutCurves(summary)
	}
	points := []any{}
	for _, point := range objectsOf(summary.Get("curve")) {
		points = append(points, []any{point.Get("day"), point.Get("percent"), point.Get("cumulative")})
	}
	if len(points) > 0 {
		curve = points
	}
	answer := runLine(run).
		Set("asked", pyjson.Obj("indice", request.Get("indice"), "source", sourceLine(objectOf(request.Get("source"))),
			"chart", request.Get("chart"), "changes", or(request.Get("changes"), &pyjson.Object{}),
			"baseline", request.Get("baseline"), "sweep", request.Get("sweep"), "lockbox", request.Get("lockbox"))).
		Set("settings_changed", settings.Get("changed")).Set("live_before", settings.Get("live_before")).
		Set("result", result).
		// Each day's result and the running total, in %: the shape of the run.
		Set("curve", curve)
	if progress := run.Get("progress"); pyjson.Truthy(progress) {
		answer.Set("progress", progress)
	}
	if lines := run.List("lines"); len(lines) > 0 {
		answer.Set("log", lines[max(0, len(lines)-20):])
	} else if said, _ := run.Get("lines").([]string); len(said) > 0 {
		answer.Set("log", said[max(0, len(said)-20):])
	}
	return answer
}

func quantiles(values []any) any {
	if len(values) == 0 {
		return nil
	}
	number := func(v any) float64 { n, _ := pyjson.Real(v); return n }
	ordered := slices.Clone(values)
	slices.SortStableFunc(ordered, func(a, b any) int { return cmp.Compare(number(a), number(b)) })
	n := len(ordered)
	pick := func(share float64) any {
		return ordered[min(n-1, max(0, int(math.RoundToEven(share*float64(n-1)))))]
	}
	return pyjson.Obj("min", ordered[0], "p5", pick(0.05), "p25", pick(0.25), "median", pick(0.5), "p75", pick(0.75),
		"p95", pick(0.95), "max", ordered[n-1], "count", n)
}

func tradeLine(trade *pyjson.Object, candidates bool) *pyjson.Object {
	entry, exit, turbo := objectOf(trade.Get("entry")), objectOf(trade.Get("exit")), objectOf(trade.Get("turbo"))
	named := &pyjson.Object{}
	for _, key := range []string{"description", "issuer", "barrier", "uic"} {
		if value := turbo.Get(key); value != nil {
			named.Set(key, value)
		}
	}
	line := pyjson.Obj("id", trade.Get("id"), "day", trade.Get("day"), "direction", trade.Get("direction"), "turbo", named,
		"decided_at", entry.Get("decided_at"), "filled_at", entry.Get("filled_at"), "entry_price", entry.Get("price"),
		"entry_asset_price", entry.Get("asset_price"))
	// The turbos it could have bought, 20 of them: only when asked.
	if candidates {
		line.Set("candidates", entry.Get("candidates"))
	}
	// Only of a run with a rule of its own: the limit it was bought with, and its two sales.
	if limit := entry.In("limit"); limit != nil {
		line.Set("limit", limit)
	}
	if parts := trade.List("parts"); len(parts) > 0 {
		line.Set("parts", parts)
	}
	return extend(line, pyjson.Obj("exit_at", exit.Get("filled_at"), "exit_bid", exit.Get("bid"), "exit_reason", exit.Get("reason"),
		"exit_group", exit.Get("group"), "exit_asset_price", exit.Get("asset_price"),
		"performance", trade.Get("performance_percent"), "max_performance", trade.Get("max_performance_percent"),
		"min_performance", trade.Get("min_performance_percent"), "holding_seconds", trade.Get("holding_seconds"),
		"profit_loss", trade.Get("profit_loss"), "confidence", trade.Get("confidence"),
		"session_part", trade.Get("session_part"), "minutes_after_open", trade.Get("minutes_after_open"),
		"signal_id", trade.Get("signal_id"), "notes", or(trade.Get("notes"), nil)))
}

// A day's figures as the run writes them, by the names said: in percent but its efficiency (0 to 1). day_type is a run's
// of before v0.110.0, which typed its days itself.
var regimeSaid = [][2]string{{"gap", "gap_percent"}, {"range", "range_percent"}, {"volatility", "volatility_percent"},
	{"efficiency", "efficiency"}, {"day_type", "day_type"}, {"us_open", "us_open_move_percent"}, {"news", "news"}}

func nothing(value any) bool {
	list, is := value.([]any)
	return value == nil || value == "" || (is && len(list) == 0)
}

// dayLine is a run's day in a line, held small enough for a run of 92 days in one answer.
func dayLine(day *pyjson.Object, risk any) *pyjson.Object {
	regime, recorded := objectOf(day.Get("regime")), objectOf(day.Get("recorded"))
	figures, labels, signals := &pyjson.Object{}, &pyjson.Object{}, &pyjson.Object{}
	for _, one := range regimeSaid {
		if value := regime.Get(one[1]); !nothing(value) {
			figures.Set(one[0], value)
		}
	}
	for key, value := range objectOf(regime.Get("labels")).All() {
		if value != nil && key != "day_type" && key != "news" {
			labels.Set(key, value)
		}
	}
	for fate, count := range objectOf(day.Get("signals")).All() {
		if pyjson.Truthy(count) {
			signals.Set(fate, count)
		}
	}
	filled := func(object *pyjson.Object) any {
		if object.Len() == 0 {
			return nil
		}
		return object
	}
	line := pyjson.Obj("day", day.Get("day"), "status", day.Get("status"), "entries", day.Get("entries"), "trades", day.Get("trades"),
		"day_percent", day.Get("day_percent"), "profit_loss", day.Get("profit_loss"), "signals", filled(signals),
		"recorded_minutes", recorded.Get("minutes"), "turbos", pyjson.Obj("long", recorded.Get("long"), "short", recorded.Get("short")),
		"regime", filled(figures), "labels", filled(labels), "risk", risk)
	said := &pyjson.Object{}
	for key, value := range line.All() {
		if value != nil {
			said.Set(key, value)
		}
	}
	return said
}

// flat is a row of nested fields as columns (turbo.issuer...): for a CSV.
func flat(row, into *pyjson.Object, prefix string) *pyjson.Object {
	for key, value := range row.All() {
		name := prefix + key
		switch value := value.(type) {
		case *pyjson.Object:
			flat(value, into, name+".")
		case []any:
			items := make([]string, len(value))
			for i, item := range value {
				items[i] = pytext.Str(item)
			}
			into.Set(name, strings.Join(items, ";"))
		default:
			into.Set(name, value)
		}
	}
	return into
}

// table is rows of nested fields, compacted already, as CSV.
func table(rows []any) string {
	flats := make([]any, len(rows))
	columns, seen := []string{}, map[string]bool{}
	for i, row := range rows {
		one := flat(row.(*pyjson.Object), &pyjson.Object{}, "")
		flats[i] = one
		for column := range one.Keys() {
			if !seen[column] {
				seen[column] = true
				columns = append(columns, column)
			}
		}
	}
	header := columns
	if len(header) == 0 {
		header = []string{"id"}
	}
	return csvText(header, cells(columns, flats))
}

func (r *Research) runs() (Backtests, error) {
	if r.Backtests == nil {
		return nil, errNoBacktests
	}
	return r.Backtests, nil
}

func (r *Research) backtestTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "backtest_options", Run: r.backtestOptions},
		{Name: "backtest_list", Run: r.backtestList},
		{Name: "backtest_result", Run: r.backtestResult},
		{Name: "backtest_trades", Export: true, Run: r.backtestTrades},
		{Name: "backtest_days", Export: true, Run: r.backtestDays},
		{Name: "backtest_signals", Export: true, Run: r.backtestSignals},
		{Name: "backtest_compare", Run: r.backtestCompare},
		{Name: "turbo_model", Run: r.turboModel},
		{Name: "backtest_start", Run: r.backtestStart},
		{Name: "backtest_derive", Run: r.backtestDerive},
		{Name: "backtest_wait", Run: r.backtestWait},
		{Name: "backtest_remove", Run: r.backtestRemove},
		{Name: "turbo_model_measure", Run: r.turboModelMeasure},
	}
}

func (r *Research) backtestOptions(ctx context.Context, _ *pyjson.Object) (any, error) {
	balance, err := r.Requests.Balance(ctx)
	if err != nil {
		return nil, err
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	offered, err := runs.Offered(balance)
	if err != nil {
		return nil, err
	}
	return compacted(offered), nil
}

// within is a whole number held to what an int holds.
func within(n int64) int { return int(max(math.MinInt32, min(n, math.MaxInt32))) }

func (r *Research) backtestList(_ context.Context, a *pyjson.Object) (any, error) {
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	chosen := backtests.Filter{Maker: a.Text("made_by"), Experiment: a.Text("experiment")}
	offset, limit := whole(a, "offset"), whole(a, "limit")
	listed, err := pageOf(runs.IDs(chosen), offset, limit)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, run := range runs.List(chosen, within(offset), within(limit)) {
		items = append(items, runLine(run))
	}
	return compacted(listed.Set("items", items)), nil
}

// found is what a run has, nil when it has none.
func found(value any) *pyjson.Object {
	object, _ := value.(*pyjson.Object)
	if object == nil || object.Len() == 0 {
		return nil
	}
	return object
}

func (r *Research) backtestResult(ctx context.Context, a *pyjson.Object) (any, error) {
	id, part, group := a.Text("run_id"), a.Text("part"), a.Text("group")
	if !slices.Contains(parts, part) {
		return nil, refuse.NotPossiblef("part is one of %s", strings.Join(parts, ", "))
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	answer, err := r.resultPart(ctx, runs, id, part, group)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	return answer, nil
}

func note(said string) *pyjson.Object { return pyjson.Obj("note", said) }

func (r *Research) resultPart(ctx context.Context, runs Backtests, id, part, group string) (any, error) {
	switch part {
	case "summary":
		run, err := runs.Get(id)
		if err != nil {
			return nil, err
		}
		answer := summaryPart(run)
		// Whether it can be believed, check by check, as its page says, and what the experiment journal adds to a run
		// of one of its experiments.
		judged, err := runs.Judged(id)
		if err != nil {
			return nil, err
		}
		if judged != nil {
			checks := []any{}
			for _, check := range judged.Checks {
				checks = append(checks, pyjson.Obj("id", check.ID, "state", check.State, "detail", check.Detail))
			}
			said := objectOf(judged.Object().Get("verdict")).Clone().Set("checks", checks)
			answer.Set("verdict", said)
		}
		if pyjson.Truthy(run.Get("experiment")) && run.Get("kind") == "run" {
			added, err := runs.Research(id)
			if err != nil {
				return nil, err
			}
			answer.Set("research", orNothing(added))
		}
		return compacted(answer), nil
	case "edge":
		edge, err := runs.Edge(id)
		if err != nil {
			return nil, err
		}
		return compacted(cmp.Or(found(edge), note("This run has no edge: a sweep, or a run made before it was measured"))), nil
	case "breakdowns":
		broken, err := runs.Breakdowns(id)
		if err != nil {
			return nil, err
		}
		all := objectOf(broken.Get("groups"))
		groups := &pyjson.Object{}
		for name, rows := range all.All() {
			if group != "" && name != group {
				continue
			}
			kept := []any{}
			switch rows := rows.(type) {
			case []any:
				for _, row := range rows {
					if pyjson.Truthy(objectOf(row).Get("trade_count")) {
						kept = append(kept, row)
					}
				}
			case []*pyjson.Object:
				for _, row := range rows {
					if pyjson.Truthy(row.Get("trade_count")) {
						kept = append(kept, row)
					}
				}
			}
			groups.Set(name, kept)
		}
		if group != "" && groups.Len() == 0 {
			return nil, refuse.NotPossiblef("group is one of %s", strings.Join(slices.Collect(all.Keys()), ", "))
		}
		return compacted(pyjson.Obj("trades", broken.Get("trades"), "given_back", broken.Get("given_back"), "groups", groups)), nil
	case "baseline":
		baseline, err := runs.Baseline(id)
		if err != nil {
			return nil, err
		}
		random := found(baseline)
		if random == nil {
			return note("This run has no random entries"), nil
		}
		return compacted(picked(random, []string{"repetitions", "seed", "entries", "hours", "histogram"}).
			Set("totals", quantiles(random.List("totals"))).Set("trades", quantiles(random.List("trades")))), nil
	case "sweep":
		swept, err := runs.Sweep(id)
		if err != nil {
			return nil, err
		}
		run, err := runs.Get(id)
		if err != nil {
			return nil, err
		}
		summary := objectOf(run.Get("summary"))
		cellsSaid := []any{}
		for number, cell := range objectsOf(swept.Get("cells")) {
			cellsSaid = append(cellsSaid, pyjson.Obj("cell", number, "values", cell.Get("values"), "tuning", figuresLine(cell.Get("tuning")),
				"held_out", figuresLine(cell.Get("held_out")), "whole", figuresLine(cell.Get("whole"))))
		}
		return compacted(pyjson.Obj("axes", swept.Get("axes"), "held_out", swept.Get("held_out"), "held_out_from", swept.Get("held_out_from"),
			"cells", cellsSaid, "walk_forward", withoutCurves(summary.Get("walk_forward")), "pbo", summary.Get("pbo"),
			"deflated_sharpe", summary.Get("deflated_sharpe"),
			// Plateaus instead of peaks: each cell's neighbourhood, the robust pick, a knife edge.
			"plateau", orNothing(verdict.PlateauOf(swept, summary.Get("walk_forward"))))), nil
	case "autopsy":
		read, err := runs.Autopsy(ctx, id, r.Bars)
		if err != nil {
			return nil, err
		}
		return compacted(read), nil
	case "decomposition":
		made, err := runs.Decomposition(id)
		if err != nil {
			return nil, err
		}
		return compacted(cmp.Or(found(made), note("No twin without the day's caps yet: backtest_derive kind caps_off makes one"))), nil
	case "sizes":
		return r.sizesOf(ctx, id)
	case "twin":
		return r.twinOf(id)
	case "reconciliation":
		reconciled, err := runs.Reconciliation(id)
		if err != nil {
			return nil, err
		}
		set := found(reconciled)
		if set == nil {
			return note("Only a replay of the journal is set beside WATA's real trades"), nil
		}
		first := func(key string, most int) []any {
			list := listOf(set.Get(key))
			return list[:min(most, len(list))]
		}
		return compacted(pyjson.Obj("summary", set.Get("summary"), "pairs", first("pairs", 50),
			"backtest_only", first("backtest_only", 25), "live_only", first("live_only", 25))), nil
	case "r_series":
		trades, err := runs.Trades(id)
		if err != nil {
			return nil, err
		}
		days, err := runs.Days(id)
		if err != nil {
			return nil, err
		}
		made, err := runs.SettingsOf(id)
		if err != nil {
			return nil, err
		}
		figures, err := propfirm.Of(trades, days, made)
		if err != nil {
			return nil, err
		}
		return compacted(figures.Object()), nil
	case "model_check":
		checked, err := runs.Checked(id)
		if err != nil {
			return nil, err
		}
		set := found(checked)
		if set == nil {
			return note("Only a model check (backtest_derive kind model_check) sets made-up turbos beside recorded ones"), nil
		}
		return compacted(set), nil
	}
	run, err := runs.Get(id)
	if err != nil {
		return nil, err
	}
	return compacted(or(run.Get("settings"), &pyjson.Object{})), nil
}

// orNothing is an object, or null where there is none.
func orNothing(object *pyjson.Object) any {
	if object == nil {
		return nil
	}
	return object
}

func (r *Research) backtestTrades(_ context.Context, a *pyjson.Object) (any, error) {
	id, format, order := a.Text("run_id"), a.Text("format"), a.Text("order")
	if err := checkFormat(format); err != nil {
		return nil, err
	}
	if !slices.Contains(tradeOrders, order) {
		return nil, refuse.NotPossiblef("order is one of %s", strings.Join(tradeOrders, ", "))
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	trades, err := runs.Trades(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	candidates, _ := a.Get("candidates").(bool)
	wanted := map[string]string{"day": a.Text("day"), "direction": a.Text("direction"), "exit_group": a.Text("exit_group")}
	rows := []*pyjson.Object{}
	for _, trade := range trades {
		row := tradeLine(trade, candidates)
		kept := true
		for key := range maps.Keys(wanted) {
			kept = kept && (wanted[key] == "" || row.Get(key) == wanted[key])
		}
		if kept {
			rows = append(rows, row)
		}
	}
	if order != "time" {
		way := 1
		if order == "best" {
			way = -1
		}
		result := func(row *pyjson.Object) float64 { n, _ := pyjson.Real(row.Get("performance")); return n }
		slices.SortStableFunc(rows, func(a, b *pyjson.Object) int { return way * cmp.Compare(result(a), result(b)) })
	}
	if format == "csv" {
		return table(compactedList(rows)), nil
	}
	page, err := pageOf(rows, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	return compacted(page), nil
}

func (r *Research) backtestDays(_ context.Context, a *pyjson.Object) (any, error) {
	id, format, only := a.Text("run_id"), a.Text("format"), a.Text("day")
	if err := checkFormat(format); err != nil {
		return nil, err
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	risks, err := runs.Risks(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	risk := map[string]any{}
	for day, one := range risks {
		risk[day] = one.Short()
	}
	days, err := runs.Days(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	rows := []*pyjson.Object{}
	for _, line := range days {
		if only == "" || line.Get("day") == only {
			rows = append(rows, dayLine(line, risk[pytext.Str(line.Get("day"))]))
		}
	}
	if format == "csv" {
		return table(compactedList(rows)), nil
	}
	page, err := pageOf(rows, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	return compacted(page), nil
}

func (r *Research) backtestSignals(_ context.Context, a *pyjson.Object) (any, error) {
	id, format, only, fate := a.Text("run_id"), a.Text("format"), a.Text("day"), a.Text("fate")
	if err := checkFormat(format); err != nil {
		return nil, err
	}
	if fate != "" && !slices.Contains(fates, fate) {
		return nil, refuse.NotPossiblef("fate is one of %s", strings.Join(fates, ", "))
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	signals, err := runs.Signals(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	rows := []*pyjson.Object{}
	for _, row := range signals {
		if (fate == "" || row.Get("fate") == fate) && (only == "" || row.Get("day") == only) {
			rows = append(rows, row)
		}
	}
	if format == "csv" {
		return table(compactedList(rows)), nil
	}
	page, err := pageOf(rows, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	return compacted(page), nil
}

func (r *Research) backtestCompare(_ context.Context, a *pyjson.Object) (any, error) {
	ids := []string{}
	for _, one := range listOf(a.Get("run_ids")) {
		ids = append(ids, pytext.Str(one))
	}
	distinct := map[string]bool{}
	for _, id := range ids {
		distinct[id] = true
	}
	if len(ids) < 2 || len(ids) > mostCompared || len(distinct) != len(ids) {
		return nil, refuse.NotPossiblef("Compare 2 to %d different runs", mostCompared)
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	compared, days, order := []any{}, map[string]*pyjson.Object{}, []string{}
	for _, id := range ids {
		run, err := runs.Get(id)
		if err != nil {
			return nil, unknownRun(err, id)
		}
		summary := objectOf(run.Get("summary"))
		compared = append(compared, extend(runLine(run), pyjson.Obj("figures", figuresLine(summary.Get("figures")),
			"risk", objectOf(summary.Get("figures")).Get("risk"), "against_random", summary.Get("against_random"),
			"edge", summary.Get("edge"), "money", summary.Get("money"))))
		for _, point := range objectsOf(summary.Get("curve")) {
			day := pytext.Str(point.Get("day"))
			if days[day] == nil {
				days[day] = pyjson.Obj("day", point.Get("day"))
				order = append(order, day)
			}
			days[day].Set(id, point.Get("percent"))
		}
	}
	slices.Sort(order)
	daily := []any{}
	for _, day := range order {
		daily = append(daily, days[day])
	}
	return compacted(pyjson.Obj("runs", compared, "days", daily)), nil
}

func (r *Research) turboModel(context.Context, *pyjson.Object) (any, error) {
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	return compacted(runs.TurboModel()), nil
}

// ── Claude's runs: asked for, made from another, waited for, removed ──

func madeVia(ctx context.Context) string {
	caller, _ := endpoint.CallerOf(ctx)
	return caller.Name
}

// started writes a run down in its experiment, and in the research task it was asked for, and answers it.
func (r *Research) started(made *pyjson.Object, experiment string, trials int64, lockbox *pyjson.Object,
	counted func(string) (*pyjson.Object, error), said string,
) (any, error) {
	left, err := r.journaled(made, experiment, trials, lockbox != nil && lockbox.Len() > 0, counted, said)
	if err != nil {
		return nil, err
	}
	answer, err := r.withTrials(runLine(made), experiment, trials, left)
	if err != nil {
		return nil, err
	}
	return compacted(answer.Set("next", "backtest_wait")), nil
}

// journaled writes a run down in its experiment and counts it for its task: what is left of that.
func (r *Research) journaled(made *pyjson.Object, experiment string, trials int64, lockbox bool,
	counted func(string) (*pyjson.Object, error), said string,
) (*pyjson.Object, error) {
	id := made.Text("id")
	if _, err := r.Journal.RecordRun(experiment, id, made.Text("kind"), trials, lockbox, said); err != nil {
		return nil, err
	}
	// A research task's run (task_id): counted in its backtests, what is left said with it.
	return counted(id)
}

func (r *Research) withTrials(answer *pyjson.Object, experiment string, trials int64, left *pyjson.Object) (*pyjson.Object, error) {
	held, err := r.Journal.Get(experiment)
	if err != nil {
		return nil, err
	}
	family, err := r.Journal.FamilyTrials(held.Family)
	if err != nil {
		return nil, err
	}
	answer.Set("trials_recorded", trials).Set("family_trials", family)
	if left != nil && left.Len() > 0 {
		answer.Set("task", left)
	}
	return answer, nil
}

func (r *Research) askedBefore(key string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, held := r.asked[key]
	return id, held
}

func (r *Research) remember(key, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked == nil {
		r.asked = map[string]string{}
	}
	r.asked[key] = id
}

// withRuleHistory: a run made from a rule replays it as the engine runs it, on the rule's own history_days unless the
// request says.
func (r *Research) withRuleHistory(body *pyjson.Object) (*pyjson.Object, error) {
	from, _ := objectOf(body.Get("source")).Get("from_rule").(*pyjson.Object)
	changes := objectOf(body.Get("changes"))
	if pyjson.Truthy(body.Get("changes")) {
		if _, is := body.Get("changes").(*pyjson.Object); !is {
			return body, nil
		}
	}
	if from == nil || changes.Has("history_days") {
		return body, nil
	}
	rule, err := r.Rules.Rule(from.Text("id"))
	if err != nil {
		return nil, err
	}
	if rule.HistoryDays == nil {
		return body, nil
	}
	return body.Set("changes", changes.Clone().Set("history_days", *rule.HistoryDays)), nil
}

func (r *Research) backtestStart(ctx context.Context, a *pyjson.Object) (any, error) {
	id, key := a.Text("experiment_id"), a.Text("idempotency_key")
	experiment, err := r.openExperiment(id)
	if err != nil {
		return nil, err
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	if before, held := r.askedBefore(key); key != "" && held {
		run, err := runs.Get(before)
		if err != nil {
			return nil, unknownRun(err, before)
		}
		return compacted(runLine(run)), nil
	}
	body := objectOf(a.Get("request")).Clone()
	if err := r.checkSource(body); err != nil {
		return nil, err
	}
	if body, err = r.withRuleHistory(body); err != nil {
		return nil, err
	}
	first, last, err := periodOfBody(body)
	if err != nil {
		return nil, err
	}
	counted, done, err := r.runFor(ctx, a.Text("task_id"), "backtest_start", 1)
	if err != nil {
		return nil, err
	}
	defer done()
	days, err := r.tradingDays(first, last)
	if err != nil {
		return nil, err
	}
	if err := r.checkRoom(costOf(body, days)); err != nil {
		return nil, err
	}
	final, _ := a.Get("lockbox_final").(bool)
	lockbox, err := r.lockBoxOf(first, last, final)
	if err != nil {
		return nil, err
	}
	if sweep, is := body.Get("sweep").(*pyjson.Object); is {
		before, err := r.Journal.FamilyTrials(experiment.Family)
		if err != nil {
			return nil, err
		}
		body.Set("sweep", sweep.Clone().Set("trials_before", before))
	}
	made, err := r.Requests.Ask(ctx, body, backtests.By{Maker: claude, Through: madeVia(ctx), Experiment: id, LockBox: lockbox})
	if err != nil {
		return nil, err
	}
	if key != "" {
		r.remember(key, made.Text("id"))
	}
	return r.started(made, id, int64(requests.Trials(body)), lockbox, counted, "")
}

func (r *Research) backtestDerive(ctx context.Context, a *pyjson.Object) (any, error) {
	kind := a.Text("kind")
	if !slices.Contains(derivedRuns, kind) {
		return nil, refuse.NotPossiblef("kind is one of %s", strings.Join(derivedRuns, ", "))
	}
	runs := 1
	if kind == barSizes {
		if runs = len(listOf(a.Get("sizes"))); runs == 0 {
			return nil, refuse.NotPossiblef("Name the sizes to try, as sizes: R30 for a range of 30 ticks, 45S or 5 for a length of time " +
				"(backtest_result part sizes offers some, with what each would cost)")
		}
	}
	counted, done, err := r.runFor(ctx, a.Text("task_id"), "backtest_derive", runs)
	if err != nil {
		return nil, err
	}
	defer done()
	answer, err := r.derive(ctx, a, kind, counted)
	if err != nil {
		return nil, unknownRun(err, a.Text("run_id"))
	}
	return answer, nil
}

func (r *Research) derive(ctx context.Context, a *pyjson.Object, kind string, counted func(string) (*pyjson.Object, error)) (any, error) {
	id, experimentID := a.Text("run_id"), a.Text("experiment_id")
	experiment, err := r.openExperiment(experimentID)
	if err != nil {
		return nil, err
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	run, err := runs.Get(id)
	if err != nil {
		return nil, err
	}
	first, last, err := periodOfBody(objectOf(run.Get("request")))
	if err != nil {
		return nil, err
	}
	days, err := r.tradingDays(first, last)
	if err != nil {
		return nil, err
	}
	final, _ := a.Get("lockbox_final").(bool)
	lockbox, err := r.lockBoxOf(first, last, final)
	if err != nil {
		return nil, err
	}
	by := backtests.By{Maker: claude, Through: madeVia(ctx), Experiment: experimentID, LockBox: lockbox}
	// another asks for a run made from this one, once there is room for what it simulates.
	another := func(cost, trials int64, said string, ask func() (*pyjson.Object, error)) (any, error) {
		if err := r.checkRoom(cost); err != nil {
			return nil, err
		}
		made, err := ask()
		if err != nil {
			return nil, err
		}
		return r.started(made, experimentID, trials, lockbox, counted, said)
	}
	repetitions, _ := pyjson.Real(objectOf(objectOf(run.Get("request")).Get("baseline")).Get("repetitions"))
	withDraws := times(days, 1+int64(repetitions))
	switch kind {
	case barSizes:
		return r.otherSizes(ctx, a, withDraws, by, counted)
	case string(backtests.TwoParts), string(backtests.Limit):
		return r.twinned(a, backtests.OwnRule(kind), runs, by, withDraws, counted)
	case "stress":
		return another(times(days, 16), 0, "stress of "+id, func() (*pyjson.Object, error) { return runs.Stress(id, backtests.Fills, by) })
	case "noise_stress":
		return another(times(days, 12), 0, "fill-noise stress of "+id, func() (*pyjson.Object, error) { return runs.Stress(id, backtests.Noise, by) })
	case "model_check":
		return another(days, 0, "model check of "+id, func() (*pyjson.Object, error) { return runs.ModelCheck(id, by) })
	case "caps_off":
		return another(withDraws, 1, "without the day's caps: "+id,
			func() (*pyjson.Object, error) { return runs.WithoutCaps(id, by) })
	case "cell":
		cell := whole(a, "cell")
		return another(times(days, 101), 0, fmt.Sprintf("cell %d of %s", cell, id),
			func() (*pyjson.Object, error) { return runs.RunCell(id, within(cell), nil, by) })
	}
	parameter := a.Text("parameter")
	if run.Get("kind") != "run" || objectOf(run.Get("status")).Get("state") != "done" {
		return nil, refuse.NotPossiblef("Neighbours are swept around a finished run")
	}
	if parameter == "" {
		return nil, refuse.NotPossiblef("Name the parameter: a setting (stoploss_percent...) or a script input (in_0...)")
	}
	chosen := listOf(a.Get("values"))
	if len(chosen) == 0 {
		value, err := requests.Value(run, parameter)
		if err != nil {
			return nil, refuse.NotPossiblef("%s", err.Error())
		}
		around := requests.Around{Count: within(whole(a, "count"))}
		if step := a.Get("step"); pyjson.Truthy(step) {
			around.Step = step
		}
		if chosen, err = requests.Neighbours(value, around); err != nil {
			return nil, refuse.NotPossiblef("%s", err.Error())
		}
	}
	body, err := requests.Body(run)
	if err != nil {
		return nil, err
	}
	// Claude's own runs replay a script or the journal: the neighbours of another run are refused plainly.
	if err := r.checkSource(body); err != nil {
		return nil, err
	}
	name := run.Get("name")
	if !pyjson.Truthy(name) {
		name = id
	}
	body.Set("name", pytext.Head("Neighbours of "+parameter+": "+pytext.Str(name), 120))
	before, err := r.Journal.FamilyTrials(experiment.Family)
	if err != nil {
		return nil, err
	}
	axis := "setting"
	if strings.HasPrefix(parameter, "in_") {
		axis = "input"
	}
	body.Set("sweep", pyjson.Obj("axes", []any{pyjson.Obj("kind", axis, "name", parameter, "values", chosen)}, "trials_before", before))
	body.Delete("baseline")
	return another(costOf(body, days), int64(len(chosen)-1), "neighbours of "+parameter+" in "+id,
		func() (*pyjson.Object, error) { return r.Requests.Ask(ctx, body, by) })
}

func unfinished(state *pyjson.Object) bool {
	return state.Get("state") == "queued" || state.Get("state") == "running"
}

func (r *Research) backtestWait(ctx context.Context, a *pyjson.Object) (any, error) {
	ids := listOf(a.Get("run_ids"))
	if len(ids) < 1 || len(ids) > mostWaitedRuns {
		return nil, refuse.NotPossiblef("Wait for 1 to %s runs", strconv.Itoa(mostWaitedRuns))
	}
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	deadline := r.Now().Add(time.Duration(min(max(whole(a, "seconds"), 0), mostWait)) * time.Second)
	for {
		states, waiting := []any{}, 0
		for _, one := range ids {
			id := pytext.Str(one)
			state, err := runs.StateOf(id)
			if err != nil {
				return nil, unknownRun(err, id)
			}
			if unfinished(state) {
				waiting++
			}
			states = append(states, state)
		}
		if waiting == 0 || !r.Now().Before(deadline) {
			return compacted(pyjson.Obj("runs", states, "unfinished", waiting)), nil
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (r *Research) backtestRemove(_ context.Context, a *pyjson.Object) (any, error) {
	id := a.Text("run_id")
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	request, err := runs.RequestOf(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	if request.Get("made_by") != claude {
		return nil, refuse.NotPossiblef("Claude removes only its own runs")
	}
	state, err := runs.StateOf(id)
	if err != nil {
		return nil, unknownRun(err, id)
	}
	if unfinished(state) {
		stopped, err := runs.Cancel(id)
		if err != nil {
			return nil, unknownRun(err, id)
		}
		return compacted(pyjson.Obj("stopped", stopped.Get("id"))), nil
	}
	if err := runs.Delete(id); err != nil {
		return nil, unknownRun(err, id)
	}
	return pyjson.Obj("removed", id), nil
}

func (r *Research) turboModelMeasure(_ context.Context, a *pyjson.Object) (any, error) {
	runs, err := r.runs()
	if err != nil {
		return nil, err
	}
	if made := objectOf(runs.TurboModel().Get("measure")).Text("made_at"); made != "" {
		at, _, err := pytime.Parse(made)
		if err != nil {
			return nil, err
		}
		if age := r.Now().Sub(at); age < modelFresh {
			return nil, refuse.NotPossiblef("The turbos were measured %s days ago: the operator measures them again within a week "+
				"(Backtests page)", strconv.FormatFloat(age.Seconds()/86_400, 'f', 1, 64))
		}
	}
	asked, err := runs.MeasureTurbos(*day(a, "start_day"), *day(a, "end_day"))
	if err != nil {
		return nil, err
	}
	return compacted(asked), nil
}
