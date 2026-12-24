package tools

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

const crossSource = `//@version=6
indicator("Cross", overlay = true)
fast = input.int(9, "Fast")
plot(ta.sma(close, fast), "Mid")
alertcondition(ta.crossover(close, ta.sma(close, fast)), title = "Enter Long", message = "long")
alertcondition(ta.crossunder(close, ta.sma(close, fast)), title = "Exit", message = "exit")
`

// bench is the rules' tools over a real store of scripts and rules, with the feed, the study child and the engine
// made up: Monday 19 October 2026, US100 recorded an hour ago.
type bench struct {
	t        *testing.T
	research *Research
	server   *Server
	scripts  *pine.Scripts
	cross    string

	// What the study child finds of the one engine day, and what happens while it runs.
	ok          bool
	bars, spent int64
	during      func()
	studied     []*pyjson.Object
	recordedAt  float64
	indices     []any
}

func (b *bench) Study(_ context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error) {
	b.studied = append(b.studied, request.Clone().Set("mode", mode))
	if b.during != nil {
		b.during()
	}
	found := pyjson.Obj("ok", b.ok, "warnings", []any{}, "signals", []any{pyjson.Obj("action", "long")},
		"days", []any{pyjson.Obj("bars", b.bars, "milliseconds", b.spent, "signals", int64(2))})
	if !b.ok {
		found.Set("error", pyjson.Obj("message", "Undeclared identifier"))
	}
	return found, nil
}

func (b *bench) CapitalAssets(context.Context) ([]*pyjson.Object, error) {
	if b.recordedAt == 0 {
		return nil, nil
	}
	return []*pyjson.Object{pyjson.Obj("epic", "US100", "last_t", b.recordedAt)}, nil
}

type engineStub struct {
	Engine
}

func (engineStub) State(context.Context) (*pyjson.Object, error) {
	return pyjson.Obj("state", "running", "detail", "1 rule(s) on"), nil
}

type assetsStub struct {
	Assets
	b *bench
}

func (a assetsStub) CapitalAssets(ctx context.Context) ([]*pyjson.Object, error) {
	return a.b.CapitalAssets(ctx)
}

func newBench(t *testing.T) *bench {
	t.Helper()
	folder := t.TempDir()
	quiet := slog.New(slog.DiscardHandler)
	scripts := pine.NewScripts(folder)
	script, err := scripts.Create(pine.Draft{Name: "Cross", Source: crossSource})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, scripts: scripts, cross: script.ID, ok: true, bars: 2880, spent: 180,
		recordedAt: float64(now.Unix() - 3600), indices: []any{"us100"}}
	b.research = &Research{
		Zone: paris, Now: func() time.Time { return now },
		Scripts: scripts, Rules: &rulehistory.Store{Rules: pine.NewRules(scripts), History: rulehistory.New(folder, quiet)},
		Studies: b, Assets: assetsStub{b: b}, Signals: engineStub{},
		Config: func() (*pyjson.Object, error) {
			ids := &pyjson.Object{}
			for _, name := range b.indices {
				ids.Set(name.(string), int64(1))
			}
			return pyjson.Obj("trade", pyjson.Obj("rules", []any{pyjson.Obj("rule_type", "allowed_indices",
				"rule_config", pyjson.Obj("indice_ids", ids))})), nil
		},
		Limits: endpoint.Limits{ShadowAllowed: true, ShadowRules: 3, ShadowDay: 2000},
	}
	b.server = NewServer(b.research, &endpoint.Runner{
		Calls: endpoint.NewCalls(filepath.Join(folder, "mcp.jsonl"), quiet), Jobs: &endpoint.Jobs{}, Log: quiet})
	return b
}

// call gives what a tool answered, and whether it refused.
func (b *bench) call(tool string, given *pyjson.Object) (said string, refused bool) {
	b.t.Helper()
	answer := b.server.Call(endpoint.WithCaller(b.t.Context(), endpoint.Caller{Name: "claude-mac", ID: "0123abcd"}), tool, given)
	return answer.Content[0].Text, answer.IsError
}

func (b *bench) answer(tool string, given *pyjson.Object) *pyjson.Object {
	b.t.Helper()
	said, refused := b.call(tool, given)
	if refused {
		b.t.Fatalf("%s refused: %s", tool, said)
	}
	return readObject(b.t, said)
}

func (b *bench) refuses(with, tool string, given *pyjson.Object) {
	b.t.Helper()
	if said, refused := b.call(tool, given); !refused || !strings.Contains(said, with) {
		b.t.Errorf("%s %s: refused %v with %q, not %q", tool, pyjson.MustMarshal(given, pyjson.Style{}), refused, said, with)
	}
}

func (b *bench) newRule(changes ...any) *pyjson.Object {
	given := pyjson.Obj("name", "cross", "script_id", b.cross, "asset", "capital/US100", "indice", "us100",
		"alerts", pyjson.Obj("Enter Long", "long", "Exit", "close-position"), "inputs", pyjson.Obj("in_0", int64(12)))
	for i := 0; i < len(changes); i += 2 {
		given.Set(changes[i].(string), changes[i+1])
	}
	return given
}

func (b *bench) rules() []pine.Rule {
	b.t.Helper()
	loaded, err := b.research.Rules.Load()
	if err != nil {
		b.t.Fatal(err)
	}
	return loaded.Rules
}

func (b *bench) rule(id string) pine.Rule {
	b.t.Helper()
	rule, err := b.research.Rules.Rule(id)
	if err != nil {
		b.t.Fatal(err)
	}
	return rule
}

func (b *bench) setMode(id string, mode pine.Mode) {
	b.t.Helper()
	loaded, err := b.research.Rules.Load()
	if err == nil {
		_, err = b.research.Rules.SetMode(id, mode, loaded.Revision)
	}
	if err != nil {
		b.t.Fatal(err)
	}
}

func TestUntilTheOperatorSwitchesThemOnNoShadowRuleIsWritten(t *testing.T) {
	b := newBench(t)
	b.research.Limits.ShadowAllowed = false
	b.refuses("switched off", "rule_shadow_save", b.newRule())
	b.refuses("switched off", "rule_shadow_remove", pyjson.Obj("rule_id", "0123456789ab"))
	b.refuses("switched off", "rule_set_reference", pyjson.Obj("run_id", "20261019-200000-abcdef"))
	if len(b.rules()) != 0 || len(b.studied) != 0 {
		t.Error("written or studied", b.rules(), b.studied)
	}
}

// A rule is run first on the last finished day of its epic, then saved in shadow, under Claude's mark once.
func TestAShadowRuleIsRunFirstThenSaved(t *testing.T) {
	b := newBench(t)
	saved := b.answer("rule_shadow_save", b.newRule("name", "Claude · cross"))
	if len(b.studied) != 1 {
		t.Fatal(b.studied)
	}
	// Monday, recorded today: the day traded before it is Friday.
	for key, want := range map[string]any{"mode": "signals", "from": "2026-10-16", "to": "2026-10-16", "asset": "capital/US100", "bars": "1"} {
		if got := b.studied[0].Get(key); got != want {
			t.Errorf("studied %s %v, not %v", key, got, want)
		}
	}
	if saved.Get("saved") != true || saved.Get("name") != "Claude · cross" || saved.Get("mode") != "shadow" ||
		saved.In("measured").Get("day") != "2026-10-16" || saved.In("measured").Has("signals") {
		t.Error(string(pyjson.MustMarshal(saved, pyjson.Style{})))
	}
	if rules := b.rules(); len(rules) != 1 || rules[0].MadeBy != claude || rules[0].Mode != pine.Shadow {
		t.Error(rules)
	}
}

func TestAShadowRuleThatFailsIsSlowOrTooLongIsNotSaved(t *testing.T) {
	for why, set := range map[string]func(*bench){
		"does not run as the engine would": func(b *bench) { b.ok = false },
		"takes it 3500 ms":                 func(b *bench) { b.spent = 3500 },
		"25000 of its bars":                func(b *bench) { b.bars = 25_000 },
		"no bar on 2026-10-16":             func(b *bench) { b.bars = 0 },
	} {
		b := newBench(t)
		set(b)
		found := b.answer("rule_shadow_save", b.newRule())
		if found.Get("saved") != false || !strings.Contains(found.Text("why"), why) || len(b.rules()) != 0 {
			t.Errorf("%s: %s %v", why, pyjson.MustMarshal(found, pyjson.Style{}), b.rules())
		}
	}
	// The time a day may take is the operator's to raise.
	b := newBench(t)
	b.spent, b.research.Limits.ShadowDay = 3500, 4000
	if saved := b.answer("rule_shadow_save", b.newRule()); saved.Get("saved") != true {
		t.Error(string(pyjson.MustMarshal(saved, pyjson.Style{})))
	}
}

func TestAShadowRuleRunsOnAnEpicRecordedNowAndIsCheckedBeforeItIsRun(t *testing.T) {
	for said, ago := range map[string]time.Duration{"has not recorded": 0, "on an epic it records now": 6 * 24 * time.Hour} {
		b := newBench(t)
		if ago == 0 {
			b.recordedAt = 0
		} else {
			b.recordedAt -= ago.Seconds()
		}
		b.refuses(said, "rule_shadow_save", b.newRule())
		if len(b.studied) != 0 || len(b.rules()) != 0 {
			t.Error(said, "studied or written")
		}
	}
	for said, changes := range map[string][]any{
		"A new rule needs":   {"alerts", pyjson.Obj()},
		"capital/<EPIC>":     {"asset", "dukascopy/us100"},
		"one WATA trades":    {"indice", "de40"},
		"history is 0 to 30": {"history_days", int64(31)},
	} {
		b := newBench(t)
		b.refuses(said, "rule_shadow_save", b.newRule(changes...))
		if len(b.studied) != 0 || len(b.rules()) != 0 {
			t.Error(said, "studied or written")
		}
	}
}

func TestClaudeKeepsABoundedNumberOfShadowRules(t *testing.T) {
	b := newBench(t)
	b.research.Limits.ShadowRules = 1
	b.answer("rule_shadow_save", b.newRule())
	b.refuses("rules at most", "rule_shadow_save", b.newRule("name", "another"))
	if len(b.rules()) != 1 || len(b.studied) != 1 {
		t.Error("a study spent on one too many", len(b.studied))
	}
}

// A change sets only what is given, and only what runs differently is run first.
func TestAChangeOfAShadowRule(t *testing.T) {
	b := newBench(t)
	id := b.answer("rule_shadow_save", b.newRule()).Text("id")
	renamed := b.answer("rule_shadow_save", pyjson.Obj("rule_id", id, "name", "cross fast"))
	if renamed.Get("name") != "Claude · cross fast" || renamed.Get("measured") != nil || len(b.studied) != 1 {
		t.Error("renamed", len(b.studied), string(pyjson.MustMarshal(renamed, pyjson.Style{})))
	}
	b.answer("rule_shadow_save", pyjson.Obj("rule_id", id, "inputs", pyjson.Obj("in_1", int64(30)), "alerts", pyjson.Obj("Exit", "ignore")))
	kept := string(pyjson.MustMarshal(b.rule(id).Kept, pyjson.Style{}))
	for _, want := range []string{`"id": "in_0"`, `"value": 12`, `"id": "in_1"`, `"value": 30`, `"title": "Enter Long", "action": "long"`,
		`"title": "Exit", "action": "ignore"`} {
		if !strings.Contains(kept, want) {
			t.Errorf("%s not in %s", want, kept)
		}
	}
	if len(b.studied) != 2 {
		t.Error("studies", len(b.studied))
	}

	// Switched off without a run, run first when it comes back.
	off := b.answer("rule_shadow_save", pyjson.Obj("rule_id", id, "mode", "off"))
	if off.Get("mode") != "off" || off.Get("measured") != nil || len(b.studied) != 2 {
		t.Error("off", len(b.studied))
	}
	if back := b.answer("rule_shadow_save", pyjson.Obj("rule_id", id, "mode", "shadow")); back.Get("mode") != "shadow" || len(b.studied) != 3 {
		t.Error("back", len(b.studied))
	}

	// Another script brings none of the former inputs and alerts.
	other, err := b.scripts.Create(pine.Draft{Name: "Cross two", Source: strings.Replace(crossSource, `"Cross"`, `"Cross two"`, 1)})
	if err != nil {
		t.Fatal(err)
	}
	b.answer("rule_shadow_save", pyjson.Obj("rule_id", id, "script_id", other.ID, "alerts", pyjson.Obj("Exit", "close-position")))
	kept = string(pyjson.MustMarshal(b.rule(id).Kept, pyjson.Style{}))
	if strings.Contains(kept, "in_0") || strings.Contains(kept, "Enter Long") || !strings.Contains(kept, other.ID) {
		t.Error("the former script's inputs or alerts kept", kept)
	}

	// Switched off as it is, whatever WATA trades now; a change of the indice is refused.
	b.indices = []any{"de40"}
	if off := b.answer("rule_shadow_save", pyjson.Obj("rule_id", id, "mode", "off")); off.Get("mode") != "off" {
		t.Error("not off")
	}
	b.refuses("one WATA trades", "rule_shadow_save", pyjson.Obj("rule_id", id, "indice", "us100"))
}

func TestARuleChangedWhileItWasRunFirstIsNotOverwritten(t *testing.T) {
	b := newBench(t)
	id := b.answer("rule_shadow_save", b.newRule()).Text("id")
	b.during = func() {
		loaded, err := b.research.Rules.Load()
		if err != nil {
			t.Fatal(err)
		}
		fields := picked(b.rule(id).Kept, storedFields).Set("name", "Claude · edited")
		err = b.research.Rules.Recorded(func(w rulehistory.Writer) error {
			_, err := w.Update(id, fields, loaded.Revision, false)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	b.refuses("changed meanwhile", "rule_shadow_save", pyjson.Obj("rule_id", id, "inputs", pyjson.Obj("in_0", int64(3))))
	kept := string(pyjson.MustMarshal(b.rule(id).Kept, pyjson.Style{}))
	if !strings.Contains(kept, `"value": 12`) || b.rule(id).Name != "Claude · edited" {
		t.Error(kept)
	}
}

// The operator's rules, and one of Claude's the operator took live, are never changed nor removed; nothing makes a rule
// live.
func TestOnlyClaudesShadowRulesAreClaudes(t *testing.T) {
	b := newBench(t)
	mine := b.answer("rule_shadow_save", b.newRule()).Text("id")
	loaded, err := b.research.Rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := b.research.Rules.Create(picked(b.rule(mine).Kept, storedFields).Set("name", "Cross on US100"), loaded.Revision, pine.Shadow, "")
	if err != nil {
		t.Fatal(err)
	}
	refusedAll := func(id, with string) {
		t.Helper()
		before := string(pyjson.MustMarshal(b.rule(id).Kept, pyjson.Style{}))
		b.refuses(with, "rule_shadow_save", pyjson.Obj("rule_id", id, "name", "mine now"))
		b.refuses(with, "rule_shadow_save", pyjson.Obj("rule_id", id, "inputs", pyjson.Obj("in_0", int64(3))))
		b.refuses(with, "rule_shadow_save", pyjson.Obj("rule_id", id, "mode", "off"))
		b.refuses(with, "rule_shadow_remove", pyjson.Obj("rule_id", id))
		if after := string(pyjson.MustMarshal(b.rule(id).Kept, pyjson.Style{})); after != before {
			t.Error("changed", after)
		}
	}
	refusedAll(theirs.Rule.ID, "the operator's rule")
	for _, mode := range []string{"live", "Live", "LIVE", " live"} {
		if said, refused := b.call("rule_shadow_save", pyjson.Obj("rule_id", mine, "mode", mode)); !refused {
			t.Error(mode, said)
		}
		if said, refused := b.call("rule_shadow_save", b.newRule("name", "new", "mode", mode)); !refused {
			t.Error(mode, said)
		}
	}
	if slices.ContainsFunc(b.rules(), func(rule pine.Rule) bool { return rule.Mode == pine.Live }) {
		t.Fatal("a rule is live")
	}
	b.setMode(mine, pine.Live)
	refusedAll(mine, "is live")

	b.setMode(mine, pine.Shadow)
	if removed := b.answer("rule_shadow_remove", pyjson.Obj("rule_id", mine)); removed.Get("removed") != mine || len(b.rules()) != 1 {
		t.Error(string(pyjson.MustMarshal(removed, pyjson.Style{})), b.rules())
	}
}

// Taken live while its change was being run first, a rule is the operator's: the refusal says so.
func TestARuleTakenLiveWhileItWasRunFirstIsNotChanged(t *testing.T) {
	b := newBench(t)
	id := b.answer("rule_shadow_save", b.newRule()).Text("id")
	b.during = func() { b.setMode(id, pine.Live) }
	b.refuses("is live", "rule_shadow_save", pyjson.Obj("rule_id", id, "inputs", pyjson.Obj("in_0", int64(3))))
	if rule := b.rule(id); rule.Mode != pine.Live || !strings.Contains(string(pyjson.MustMarshal(rule.Kept, pyjson.Style{})), `"value": 12`) {
		t.Error(rule)
	}
}
