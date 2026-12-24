package signalrules

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/compared"
	"github.com/IOITI/wata/internal/admin/dayindicator"
	"github.com/IOITI/wata/internal/admin/enginemonitor"
	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/rulechecks"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

const (
	// auditLookedAt are the entries of the audit trail a rule's history is looked for in: the newest.
	auditLookedAt = 1000
	// raisedLookedAt are the signals of a rule that a day of its page is drawn with: those of a day either side of it.
	raisedLookedAt = 2000
)

// Pages are the Signal rules pages and what stands behind them.
type Pages struct {
	Rules   *rulehistory.Store
	Scripts *pine.Scripts
	Origins *indicators.Origins
	Checks  *rulechecks.Checks // nil when the admin has none
	Records enginemonitor.Records
	Config  *config.Config
	Indices func() []string // those the trader takes

	Desk     *operator.Desk
	Proposed *proposed.Actions
	// Webhook is where the web server says which signals each index takes; nil when it has no such page.
	Webhook func(ctx context.Context) (*pyjson.Object, error)
	// Edge is a rule's Edge Watch on paper, nil without a reference; no Edge at all without Edge Watch or the backtests.
	Edge func(ctx context.Context, rule string) (Edge, error)
	// Prices are where the bars the runs read are.
	Prices replay.Prices
	Days   dayindicator.Source
	// DB is where the Capital.com feed's bars are counted from.
	DB   *postgres.DB
	Zone *time.Location
	Log  *slog.Logger
	Now  func() time.Time
}

// Routes gives the pages their paths. Creating and deleting a rule only asks for the session: what takes a rule live, or
// changes a live one, asks the operator's actions on.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/ta/rules", p.list)
	in.Post("/api/ta/rules", p.create, http.StatusCreated)
	in.Get("/api/ta/rules/{rule_id}", p.get)
	in.Put("/api/ta/rules/{rule_id}", p.update)
	in.Delete("/api/ta/rules/{rule_id}", p.delete, http.StatusNoContent)
	in.Post("/api/ta/rules/{rule_id}/mode", p.setMode)
	in.Get("/api/ta/rules/{rule_id}/comparison", p.comparison)
	in.Get("/api/ta/rules/{rule_id}/rule-check", p.ruleCheck)
	in.Post("/api/ta/rules/{rule_id}/rule-check", p.testAsRule, http.StatusAccepted)
	in.Get("/api/ta/rules/{rule_id}/history", p.history)
	in.Get("/api/ta/rules/{rule_id}/days/{day}/indicator", p.day)
	in.Get("/api/ta/history", p.historyBars)
}

func (p *Pages) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return pytime.Now().UTC()
}

type assetRef struct {
	Provider string `json:"provider" max_length:"16"`
	Key      string `json:"key" max_length:"64"`
}

type barsAsked struct {
	Type      string  `json:"type" max_length:"8"`
	Timeframe *string `json:"timeframe" max_length:"4"`
	Ticks     *int64  `json:"ticks"`
}

type scriptPin struct {
	ID      string `json:"id" max_length:"12"`
	Version int64  `json:"version" ge:"1"`
}

type ruleInput struct {
	ID    string  `json:"id" max_length:"8"`
	Var   *string `json:"var" max_length:"80"`
	Title *string `json:"title" max_length:"240"`
	Value any     `json:"value"`
}

type alertMapping struct {
	Title  string `json:"title" max_length:"120"`
	Action string `json:"action" max_length:"16"`
}

type ruleFields struct {
	// Revision is that of the rules the change was made on: a change made meanwhile is not overwritten.
	Revision       string         `json:"revision" max_length:"64"`
	Name           string         `json:"name" max_length:"160"`
	Asset          assetRef       `json:"asset"`
	Side           string         `json:"side" default:"bid" max_length:"4"`
	Bars           barsAsked      `json:"bars"`
	Script         scriptPin      `json:"script"`
	Inputs         []ruleInput    `json:"inputs" max_length:"200" empty:""`
	Alerts         []alertMapping `json:"alerts" max_length:"100" empty:""`
	AlertCalls     string         `json:"alert_calls" default:"ignore" max_length:"16"`
	ConfidencePlot *string        `json:"confidence_plot" max_length:"120"`
	Indice         string         `json:"indice" max_length:"32"`
	// HistoryDays are the rule's own days of bars before each engine day; none: the engine's history_days.
	HistoryDays *int64 `json:"history_days" ge:"0" le:"30"`
}

// fields are the rule's, as the store takes them: every field, in its order, null for what was not given.
func (f ruleFields) fields() *pyjson.Object {
	inputs := []any{}
	for _, one := range f.Inputs {
		inputs = append(inputs, pyjson.Obj("id", one.ID, "var", pyjson.OrNull(one.Var), "title", pyjson.OrNull(one.Title), "value", one.Value))
	}
	alerts := []any{}
	for _, one := range f.Alerts {
		alerts = append(alerts, pyjson.Obj("title", one.Title, "action", one.Action))
	}
	return pyjson.Obj("name", f.Name, "asset", pyjson.Obj("provider", f.Asset.Provider, "key", f.Asset.Key), "side", f.Side,
		"bars", pyjson.Obj("type", f.Bars.Type, "timeframe", pyjson.OrNull(f.Bars.Timeframe), "ticks", pyjson.OrNull(f.Bars.Ticks)),
		"script", pyjson.Obj("id", f.Script.ID, "version", f.Script.Version), "inputs", inputs, "alerts", alerts,
		"alert_calls", f.AlertCalls, "confidence_plot", pyjson.OrNull(f.ConfidencePlot), "indice", f.Indice,
		"history_days", pyjson.OrNull(f.HistoryDays))
}

// RuleFields are a rule's fields as a page sends them, for another page that reads them (the AI agent's review).
type RuleFields = ruleFields

// Object is them as the store takes them.
func (f ruleFields) Object() *pyjson.Object { return f.fields() }

type ruleCreate struct {
	ruleFields
	Mode string `json:"mode" default:"shadow" oneof:"off shadow"`
}

type ruleUpdate struct {
	ruleFields
	// RefreshLibraries has the rule run the current versions of the libraries its script imports.
	RefreshLibraries bool `json:"refresh_libraries" default:"false"`
}

type byRule struct {
	ID string `path:"rule_id"`
}

// scripts are the scripts by their ids, as they are now.
func (p *Pages) scripts() map[string]pine.Script {
	found := map[string]pine.Script{}
	for _, script := range p.Scripts.All() {
		found[script.ID] = script
	}
	return found
}

// described is a rule with the name of its script, and the versions it could be updated to.
func described(rule *pyjson.Object, scripts map[string]pine.Script) *pyjson.Object {
	var name, version any
	if script, there := scripts[rule.In("script").Text("id")]; there {
		name, version = script.Name, script.Version
	}
	libraries := &pyjson.Object{}
	for _, entry := range rule.Objects("libraries") {
		var latest any
		if script, there := scripts[entry.Text("id")]; there {
			latest = script.Version
		}
		libraries.Set(entry.Text("name"), latest)
	}
	shown := rule.Clone()
	return shown.Set("script_name", name).Set("latest", pyjson.Obj("script", version, "libraries", libraries))
}

// ruleLine is a rule as the audit trail says it.
func ruleLine(rule *pyjson.Object, script any) string {
	asset := rule.In("asset")
	return "rule " + pytext.Repr(pytext.Str(rule.Get("name"))) + " (" + pytext.Str(rule.Get("id")) + "): indice=" +
		pytext.Str(rule.Get("indice")) + " asset=" + pytext.Str(asset.Get("provider")) + "/" + pytext.Str(asset.Get("key")) +
		" " + pytext.Str(rule.Get("side")) + " bars=" + barsLabel(rule.In("bars")) + " script=" + repr(script) +
		" v" + pytext.Str(rule.In("script").Get("version"))
}

func repr(value any) string {
	if text, is := value.(string); is {
		return pytext.Repr(text)
	}
	return pytext.Str(value)
}

// barsLabel is the bars of a rule in one word: 5 (minutes), 45S (seconds) or R60 (range of 60 ticks).
func barsLabel(chart *pyjson.Object) string {
	if chart.Get("type") == "time" {
		return pytext.Str(chart.Get("timeframe"))
	}
	return "R" + pytext.Str(chart.Get("ticks"))
}

func (p *Pages) answer(rule *pyjson.Object, revision string) *pyjson.Object {
	return pyjson.Obj("rule", described(rule, p.scripts()), "revision", revision)
}

// feed are the instruments the Capital.com feed records, as configured: what a rule can run on.
func (p *Pages) feed() []any {
	found := []any{}
	settings, err := capital.ReadSettings(p.Config)
	if err != nil {
		return found
	}
	for _, instrument := range settings.Instruments {
		found = append(found, pyjson.Obj("epic", instrument.Epic, "label", instrument.Label))
	}
	return found
}

// engineSettings are the engine's, its defaults while they are invalid (the System page says why).
func (p *Pages) engineSettings() pine.EngineSettings {
	settings, _ := pine.ReadEngineSettings(p.Config)
	return settings
}

// list are the rules, with what a rule can be made of: the indices the trader accepts, the instruments the Capital.com feed
// records, and the engine's history_days and restart time.
func (p *Pages) list(r *http.Request, _ *struct{}) (any, error) {
	loaded, err := p.Rules.Load()
	if err != nil {
		return nil, indicators.Refused(err)
	}
	scripts := p.scripts()
	listed := []any{}
	for i := range loaded.Rules {
		listed = append(listed, described(loaded.Rules[i].Kept, scripts))
	}
	engine := p.engineSettings()
	indices := slices.Sorted(slices.Values(p.Indices()))
	if indices == nil {
		indices = []string{}
	}
	return pyjson.Obj("revision", loaded.Revision, "rules", listed, "indices", indices, "instruments", p.feed(),
		"engine_history_days", engine.HistoryDays, "engine_restart_time", engine.RestartTime), nil
}

type createAsked struct {
	Body ruleCreate `body:"json"`
}

func (p *Pages) create(_ *http.Request, in *createAsked) (any, error) {
	saved, err := p.Rules.Create(in.Body.fields(), in.Body.Revision, pine.Mode(in.Body.Mode), "")
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return p.answer(saved.Rule.Kept, saved.Revision), nil
}

func (p *Pages) rule(id string) (pine.Rule, error) {
	rule, err := p.Rules.Rule(id)
	return rule, indicators.Refused(err)
}

func (p *Pages) get(_ *http.Request, in *byRule) (any, error) {
	loaded, err := p.Rules.Load()
	if err != nil {
		return nil, indicators.Refused(err)
	}
	rule, err := loaded.Find(in.ID)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return p.answer(rule.Kept, loaded.Revision), nil
}

// ruleChanged is what the audit trail says changed in a live rule.
var ruleChanged = []string{
	"name", "asset", "side", "bars", "script", "libraries", "inputs", "alerts", "alert_calls", "confidence_plot", "indice",
	"history_days",
}

type updateAsked struct {
	byRule
	Body ruleUpdate `body:"json"`
}

// update changes a rule and keeps its mode. A live rule's change is an operator action.
func (p *Pages) update(r *http.Request, in *updateAsked) (any, error) {
	current, err := p.rule(in.ID)
	if err != nil {
		return nil, err
	}
	if current.Mode == pine.Live {
		if err := p.Desk.MayAct(r); err != nil {
			return nil, err
		}
	}
	saved, err := p.Rules.Update(in.ID, in.Body.fields(), in.Body.Revision, in.Body.RefreshLibraries)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	rule, before := saved.Rule.Kept, saved.Before.Kept
	scripts := p.scripts()
	answer := pyjson.Obj("rule", described(rule, scripts), "revision", saved.Revision)
	if rule.Get("mode") == "live" && !pyjson.Equal(rule, before) {
		changed := ""
		for _, name := range ruleChanged {
			if !pyjson.Equal(rule.Get(name), before.Get(name)) {
				if changed != "" {
					changed += ","
				}
				changed += name
			}
		}
		p.Desk.Record(r, rulehistory.ChangedLive, ruleLine(rule, answer.In("rule").Get("script_name"))+rulehistory.Changed+changed)
	}
	return answer, nil
}

type deleteAsked struct {
	byRule
	Revision string `query:"revision" max_length:"64"`
}

func (p *Pages) delete(_ *http.Request, in *deleteAsked) (any, error) {
	if _, err := p.Rules.Delete(in.ID, in.Revision); err != nil {
		return nil, indicators.Refused(err)
	}
	return &web.Content{Status: http.StatusNoContent}, nil
}

type comparisonAsked struct {
	byRule
	Day       pytime.Date `query:"day"`
	Tolerance *int64      `query:"tolerance" ge:"1" le:"3600"`
}

// comparison is the rule's signals of a day beside those the trader received for its index from elsewhere (TradingView's),
// paired by action within tolerance seconds.
func (p *Pages) comparison(r *http.Request, in *comparisonAsked) (any, error) {
	rule, err := p.rule(in.ID)
	if err != nil {
		return nil, err
	}
	wata, err := p.Records.Signals(r.Context(), enginemonitor.Which{From: &in.Day, To: &in.Day, Rule: &in.ID}, 2000)
	if err != nil {
		return nil, err
	}
	others, err := p.Records.OtherSignals(r.Context(), rule.Indice, in.Day)
	if err != nil {
		return nil, err
	}
	tolerance := compared.DefaultTolerance(rule.Kept.In("bars"))
	if in.Tolerance != nil {
		tolerance = int(*in.Tolerance)
	}
	answer := pyjson.Obj("day", in.Day.String(), "indice", rule.Indice)
	for key, value := range compared.Compare(wata, others, tolerance).Object().All() {
		answer.Set(key, value)
	}
	return answer, nil
}

func (p *Pages) checks() (*rulechecks.Checks, error) {
	if p.Checks == nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The rule check is not available")
	}
	return p.Checks, nil
}

// ruleCheck is a rule's script as a rule: its pins' report, with the newest run test made as the rule runs.
func (p *Pages) ruleCheck(r *http.Request, in *byRule) (any, error) {
	checks, err := p.checks()
	if err != nil {
		return nil, err
	}
	rule, err := p.rule(in.ID)
	if err != nil {
		return nil, err
	}
	report, err := checks.OfRule(r.Context(), &rule)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return pyjson.Obj("report", report, "state", checks.State()), nil
}

// testAsRule asks a run test of a rule's script as the rule runs it: its pins, asset, bars, inputs and history.
func (p *Pages) testAsRule(_ *http.Request, in *byRule) (any, error) {
	checks, err := p.checks()
	if err != nil {
		return nil, err
	}
	rule, err := p.rule(in.ID)
	if err != nil {
		return nil, err
	}
	inputs := &pyjson.Object{}
	for _, entry := range rule.Kept.Objects("inputs") {
		inputs.Set(pytext.Str(entry.Get("id")), entry.Get("value"))
	}
	var history *int64
	if days, is := pyjson.Whole(rule.Kept.Get("history_days")); is {
		history = &days
	}
	asset := rule.Kept.In("asset")
	settings := rulechecks.SettingsOf(rule.Kept.Get("bars"), pytext.Str(asset.Get("provider"))+"/"+pytext.Str(asset.Get("key")),
		pytext.Str(rule.Kept.Get("side")), inputs, history, rule.ID)
	return checks.Ask(pyjson.Obj("rule", rule.ID), settings, "")
}

// history is what a rule ran over time, newest first: its making, each change of what it runs, and its switches into and
// out of live with the changes made to it while live, as the audit trail recorded them, without anyone's address.
func (p *Pages) history(_ *http.Request, in *byRule) (any, error) {
	rule, err := p.rule(in.ID)
	if err != nil {
		return nil, err
	}
	lines, err := p.Rules.History.Lines()
	if err != nil {
		return nil, err
	}
	var audit []*pyjson.Object
	if p.Desk.Trail != nil {
		if audit, err = p.Desk.Trail.Read(auditLookedAt); err != nil {
			return nil, err
		}
	}
	names := map[string]string{}
	for _, script := range p.Scripts.All() {
		names[script.ID] = script.Name
	}
	return pyjson.Obj("rule_id", in.ID, "mode", rule.Kept.Get("mode"), "mode_since", rule.Kept.Get("mode_changed_at"),
		"events", rulehistory.Timeline(lines, audit, rule.Kept, names)), nil
}

type dayAsked struct {
	byRule
	Day pytime.Date `path:"day"`
}

// day is a day of the rule with its script, as the engine ran it, and the signals it raised that engine day.
func (p *Pages) day(r *http.Request, in *dayAsked) (any, error) {
	rule, err := p.rule(in.ID)
	if err != nil {
		return nil, err
	}
	engine := p.engineSettings()
	// The engine day holding the day's noon began the evening before: its signals are read a day either side.
	from, to := in.Day.Add(-1), in.Day.Add(1)
	raised, err := p.Records.Signals(r.Context(), enginemonitor.Which{From: &from, To: &to, Rule: &in.ID}, raisedLookedAt)
	if err != nil {
		return nil, err
	}
	answer, err := p.Days.RuleDay(r.Context(), in.Day, &rule, raised, p.Prices, p.Zone.String(), engine.RestartTime, engine.HistoryDays)
	return answer, indicators.Refused(err)
}

type barsCounted struct {
	Epic      string  `query:"epic" max_length:"64"`
	Side      string  `query:"side" default:"bid" max_length:"4"`
	Timeframe *string `query:"timeframe" max_length:"8"`
	Ticks     *int64  `query:"ticks"`
	Days      *int64  `query:"days"`
}

// historyBars is how many bars the TA engine would run a rule's script on, given its asset, side and bars and its own days
// of history: those it was loaded with at the last restart, those it would run on now, and those of each of the last engine
// days. Made by the engine's own builders on the Capital.com feed's rows.
func (p *Pages) historyBars(r *http.Request, in *barsCounted) (any, error) {
	ctx := r.Context()
	settings := p.engineSettings()
	asset, err := pine.CheckAsset(pyjson.Obj("provider", "capital", "key", in.Epic))
	if err != nil {
		return nil, indicators.Refused(err)
	}
	given := pyjson.Obj("type", "time", "timeframe", pyjson.OrNull(in.Timeframe))
	if in.Ticks != nil {
		given = pyjson.Obj("type", "range", "ticks", *in.Ticks)
	}
	chart, err := pine.CheckBars(given)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	if in.Side != "bid" && in.Side != "ask" {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "The side is one of bid, ask")
	}
	var days any
	if in.Days != nil {
		days = *in.Days
	}
	own, err := pine.CheckHistoryDays(days)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	historyDays := settings.HistoryDays
	if own != nil {
		historyDays = *own
	}
	instrument, there, err := p.DB.CapitalAsset(ctx, asset.Key)
	if err == nil && there {
		_, there, err = p.DB.FirstCapitalBar(ctx, instrument.ID)
	}
	if err != nil && !postgres.NotMade(err) {
		return nil, err
	}
	if err != nil || !there {
		return nil, web.Refuse(http.StatusNotFound, "The Capital.com feed has not recorded "+asset.Key)
	}

	now := pytime.Timestamp(p.now())
	restartMinute, err := pine.RestartMinute(settings.RestartTime)
	if err != nil {
		return nil, err
	}
	restart := lastRestart(now, restartMinute)
	count := &historyCount{start: restart - int64(historyDays)*daySeconds, restart: restart, now: now}
	rows, err := p.DB.CapitalBars(ctx, instrument.ID, time.Unix(count.first(), 0).UTC(), pytime.FromTimestamp(now, time.UTC))
	if err != nil && !postgres.NotMade(err) {
		return nil, err
	}
	side := bars.Side(in.Side)
	if err := count.count(chart, side, instrument.Decimals, rows); err != nil {
		return nil, err
	}
	return pyjson.Obj("asset", asset.Object(), "side", in.Side, "bars", chart.Object(), "history_days", historyDays,
		"restart_time", settings.RestartTime, "restarted_at", moment(float64(restart)), "starts_at", moment(float64(count.start)),
		"at_restart", count.atRestart, "now", count.loaded, "engine_days", count.engineDays()), nil
}
