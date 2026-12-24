package proposals

import (
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

func act(t *testing.T, p *Proposals, action, rule string) (*pyjson.Object, error) {
	t.Helper()
	return p.ForAction(conversation, 1, pyjson.Obj("action", action, "rule_id", rule, "title", "Now", "rationale", "Read."), nil)
}

// A rule goes live through a proposal from shadow alone, and Claude's never does.
func TestWhichRuleAProposalTakesLive(t *testing.T) {
	folder := t.TempDir()
	scripts := pine.NewScripts(filepath.Join(folder, "ta"))
	rules := &rulehistory.Store{Rules: pine.NewRules(scripts),
		History: rulehistory.New(scripts.Folder(), slog.New(slog.NewTextHandler(io.Discard, nil)))}
	script, err := scripts.Create(pine.Draft{Name: "Cross",
		Source: "//@version=6\nindicator(\"Cross\")\nalertcondition(close > open, \"Long\", \"Long\")\n"})
	if err != nil {
		t.Fatal(err)
	}
	made := func(name string, mode pine.Mode, by string) string {
		fields, _ := pyjson.UnmarshalString(`{"name": "` + name + `", "asset": {"provider": "capital", "key": "US100"},
			"side": "bid", "bars": {"type": "time", "timeframe": "1"}, "script": {"id": "` + script.ID + `", "version": 1},
			"inputs": [], "alerts": [{"title": "Long", "action": "long"}], "alert_calls": "ignore", "indice": "us100"}`)
		loaded, err := rules.Load()
		if err != nil {
			t.Fatal(err)
		}
		saved, err := rules.Create(fields.(*pyjson.Object), loaded.Revision, mode, by)
		if err != nil {
			t.Fatal(err)
		}
		return saved.Rule.ID
	}
	live, claudes := made("Mine", pine.Shadow, ""), made("Claude's", pine.Shadow, "claude")
	loaded, err := rules.Load()
	if err == nil {
		_, err = rules.SetMode(live, pine.Live, loaded.Revision)
	}
	if err != nil {
		t.Fatal(err)
	}
	p := &Proposals{Store: &memory{}, Scripts: scripts, Rules: rules, Now: time.Now}

	for rule, said := range map[string]string{live: "only a rule in shadow", claudes: "your own rules"} {
		if _, err := act(t, p, "rule_live", rule); err == nil || !strings.Contains(err.Error(), said) {
			t.Errorf("rule_live: %v, not %q", err, said)
		}
	}
	if _, err := act(t, p, "rule_out_of_live", live); err != nil {
		t.Error(err)
	}
}

// An action is applied while it is fresh, and once.
func TestAnActionIsAppliedFreshAndOnce(t *testing.T) {
	now := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	p := &Proposals{Store: &memory{}, Now: func() time.Time { return now }}
	proposal, err := act(t, p, "pause_entries", "")
	if err != nil {
		t.Fatal(err)
	}
	id := proposal.Text("id")

	now = now.Add(FreshMinutes * time.Minute)
	action, err := p.PendingAction(conversation, id, "pause_entries")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	if _, err := p.PendingAction(conversation, id, "pause_entries"); err == nil || !strings.Contains(err.Error(), "over 30 minutes ago") {
		t.Error("a stale action: ", err)
	}
	now = now.Add(-time.Second)
	if err := p.SettleAction(action, "10.8.0.2", pyjson.Obj("entries_paused_since", now)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.PendingAction(conversation, id, "pause_entries"); err == nil {
		t.Error("applied twice")
	}
}

// Only a script of Claude's becomes a version or a script of the operator's, and never a library.
func TestWhatOfAScriptMayBecomeTheOperators(t *testing.T) {
	scripts := pine.NewScripts(t.TempDir())
	made := func(name, source, by string) string {
		script, err := scripts.Create(pine.Draft{Name: name, Source: source, MadeBy: by})
		if err != nil {
			t.Fatal(err)
		}
		return script.ID
	}
	mine := made("Mine", "//@version=6\nindicator(\"Mine\")\nplot(close)\n", "")
	other := made("Other", "//@version=6\nindicator(\"Other\")\nplot(open)\n", "")
	library := made("Helpers", "//@version=6\nlibrary(\"Helpers\")\nexport f(float x) =>\n    x\n", "claude")
	p := &Proposals{Store: &memory{}, Scripts: scripts, Now: time.Now}
	asked := func(more ...any) *pyjson.Object {
		return pyjson.Obj(append(more, "from_version", 1, "name", "New", "title", "Now", "rationale", "Read.")...)
	}

	for _, one := range []struct {
		said string
		make func() (*pyjson.Object, error)
	}{
		{"saved with pine_save", func() (*pyjson.Object, error) {
			return p.ForScript(conversation, 1, asked("script_id", mine, "from_script_id", other))
		}},
		{"saved with pine_save", func() (*pyjson.Object, error) {
			return p.ForNewScript(conversation, 1, asked("from_script_id", mine))
		}},
		{"A library is", func() (*pyjson.Object, error) {
			return p.ForNewScript(conversation, 1, asked("from_script_id", library))
		}},
	} {
		if _, err := one.make(); err == nil || !strings.Contains(err.Error(), one.said) {
			t.Errorf("%v, not %q", err, one.said)
		}
	}
}
