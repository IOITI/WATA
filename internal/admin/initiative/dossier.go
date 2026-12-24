package initiative

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/downloads"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// Dossiers asks a go-live dossier of each of the operator's rules in shadow that is ready, once for what it runs.
type Dossiers struct {
	Jobs
	Log    *slog.Logger // under src.admin.agent_dossier
	Prompt string
	Rules  func() ([]pine.Rule, error)
	// Unmet is what keeps a rule from being ready to go live, as the Signal rules page reads it.
	Unmet func(ctx context.Context, rule *pine.Rule) ([]string, error)
	file  jobFile
}

// NewDossiers are the dossiers of an agent's folder.
func NewDossiers(jobs Jobs, prompt string, rules func() ([]pine.Rule, error),
	unmet func(context.Context, *pine.Rule) ([]string, error), log *slog.Logger) *Dossiers {
	return &Dossiers{Jobs: jobs, Log: log, Prompt: prompt, Rules: rules, Unmet: unmet,
		file: jobFile{path: filepath.Join(jobs.Folder, "dossiers.json"), key: "rules", kept: 200}}
}

// judgedAs is what a dossier is about: the rule as it runs now (a change of what it runs makes another).
func judgedAs(rule *pyjson.Object) string {
	changed := rule.Get("run_changed_at")
	if !pyjson.Truthy(changed) {
		changed = rule.Get("mode_changed_at")
	}
	text := ""
	if pyjson.Truthy(changed) {
		text = fmt.Sprint(changed)
	}
	return fmt.Sprintf("%s:%s", rule.Text("id"), text)
}

// Keep looks every quarter of an hour, until ctx is done.
func (d *Dossiers) Keep(ctx context.Context) {
	keep(ctx, d.Agent, 15*time.Minute, d.Log, "go-live dossiers", func(ctx context.Context) error {
		_, err := d.CatchUp(ctx)
		return err
	})
}

// CatchUp asks one ready rule's dossier, the market closed: the conversation asked, "" when none was.
func (d *Dossiers) CatchUp(ctx context.Context) (string, error) {
	if !d.Settings.Dossier {
		return "", nil
	}
	now := d.Now()
	config, err := d.config()
	if err != nil {
		return "", err
	}
	if downloads.MarketOpen(config, now) {
		return "", nil
	}
	rules, err := d.Rules()
	if err != nil {
		return "", err
	}
	asked := d.file.read()
	for i := range rules {
		rule := &rules[i]
		if rule.Kept.Get("mode") != "shadow" || rule.Kept.Get("made_by") == "claude" || asked.Has(judgedAs(rule.Kept)) {
			continue
		}
		unmet, err := d.Unmet(ctx, rule)
		if err != nil {
			return "", err
		}
		if len(unmet) > 0 {
			continue
		}
		name := rule.Kept.Text("name")
		conversation, err := d.Agent.Create(ctx, Ask{
			Subject: pyjson.Obj("kind", "rule", "id", rule.Kept.Get("id")), Prompt: d.Prompt, By: "dossier",
			Job: pyjson.Obj("kind", "dossier", "rule", rule.Kept.Get("id"), "max_usd", d.Settings.Dollars,
				"backtests", d.Settings.Backtests, "title", "Go-live dossier of "+name),
		})
		if refuse.Is(err, refuse.NotPossible) {
			d.Log.Info(fmt.Sprintf("The go-live dossier of %s waits: %v", name, err))
			return "", nil
		}
		if refuse.Is(err, refuse.Invalid) {
			d.Log.Info(fmt.Sprintf("The go-live dossier of %s was not asked: %v", name, err))
			continue
		}
		if err != nil {
			return "", err
		}
		if err := d.file.put(judgedAs(rule.Kept), pyjson.Obj("at", stamp(now), "conversation", conversation)); err != nil {
			return "", err
		}
		// One a look: each is a study of its own.
		return conversation, d.tell(teller.Note{Conversation: conversation, Kind: teller.Dossier, Request: new(int), Label: name})
	}
	return "", nil
}
