package edgeguard

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// A live rule whose real trades lose, against a reference that won, on forty weekdays: what the guard would pause on.
func losing(t *testing.T, rule string) (*Watch, *made) {
	t.Helper()
	const run, ran = "20261001-100000-000001", `"asset": "capital/US100", "side": "bid", "bars": "R60", "script": {"id": "s", "version": 1, "sha256": "one"},
		"libraries": [], "inputs": [{"id": "in_0", "value": 12}], "alerts": [{"title": "Enter Long", "action": "long"}]`
	var days, trades []string
	for day := time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC); len(days) < 40; day = day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		days = append(days, fmt.Sprintf(`{"day": %q, "status": "tested", "day_percent": 1.0}`, day.Format(time.DateOnly)))
		for i, result := range []float64{4, -1} {
			trades = append(trades, fmt.Sprintf(`{"day": %q, "performance_percent": %v, "exit": {"filled_at": "%sT1%d:00:00+00:00"}}`,
				day.Format(time.DateOnly), result, day.Format(time.DateOnly), i))
		}
	}
	folder := t.TempDir()
	root, config := filepath.Join(folder, "backtests"), filepath.Join(folder, "config.json")
	for name, content := range map[string]string{
		"request.json":  `{"kind": "run", "name": "Reference", "source": {"kind": "pine", "rule": {` + ran + `}, "from_rule": {"id": "a1b2c3d4e5f6"}}}`,
		"status.json":   `{"state": "done"}`,
		"days.json":     "[" + strings.Join(days, ",") + "]",
		"trades.json":   "[" + strings.Join(trades, ",") + "]",
		"summary.json":  `{"made_with": {"code": "c", "version": "0"}}`,
		"settings.json": `{"settings": {"history_days": 1}}`,
	} {
		put(t, root, "runs/"+run+"/"+name, content)
	}
	put(t, root, "paper/references.json", `{"a1b2c3d4e5f6": "`+run+`"}`)
	put(t, folder, "ta/rules.json", `{"rules": [{"id": "a1b2c3d4e5f6", "name": "Mine", "mode": "live", "mode_changed_at": "2026-10-05T08:00:00+00:00", `+
		`"run_changed_at": "2026-10-05T08:00:00+00:00", `+strings.NewReplacer(strings.Split(rule, "=>")[0], strings.Split(rule, "=>")[1]).Replace(ran)+`}]}`)
	put(t, folder, "config.json", `{"trade": {"rules": [{"rule_type": "risk_management", "rule_config": {"pause_when_edge_broken": true}}]}}`)
	database := &made{}
	for i := range 25 {
		id := "a1b2c3d4e5f6"
		database.rows = append(database.rows, row{&id, fmt.Sprintf("2026-10-06T%02d:%02d:00+00:00", 9+i/6, i%6*10), -4})
	}
	return &Watch{
		Runs:    backtests.New(backtests.Options{Folder: root, Config: config, Code: "c", Log: slog.New(slog.DiscardHandler)}),
		Records: database, Rules: pine.NewRules(pine.NewScripts(filepath.Join(folder, "ta"))), ConfigPath: config,
		Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return time.Date(2026, 10, 6, 15, 0, 0, 0, time.UTC) },
	}, database
}

func TestARuleChangedSinceItsReferenceIsNotJudgedAgainstItInSilence(t *testing.T) {
	for _, c := range []struct{ changed, parts, said string }{
		{`"one"=>"one"`, "null", ""},
		{`"value": 12=>"value": 12.0`, "null", ""},
		{`"one"=>"two"`, `["script"]`, "(script)"},
		{`"value": 12=>"value": 13`, `["inputs"]`, "(inputs)"},
		{`"R60"=>"R80"`, `["chart"]`, "(asset, side or bars)"},
	} {
		t.Run(c.changed, func(t *testing.T) {
			watch, database := losing(t, c.changed)
			var told []string
			watch.Notify = func(_ context.Context, text string) error { told = append(told, text); return nil }
			if err := watch.Tick(t.Context()); err != nil {
				t.Fatal(err)
			}
			judged, _ := watch.State()
			entry := judged.Rule("a1b2c3d4e5f6")
			for name, shown := range map[string]*pyjson.Object{"whole": entry.Object(), "short": entry.Short()} {
				for _, track := range []string{Paper, Real} {
					if got := written(shown.In("tracks").In(track).Get("rule_differs")); got != c.parts {
						t.Errorf("%s, %s: the rule differs by %s, want %s", name, track, got, c.parts)
					}
				}
			}
			if verdict := entry.Real.Judgement.Verdict; verdict != "broken" {
				t.Fatalf("judged %s", verdict)
			}
			alike := c.parts == "null"
			if database.paused != alike {
				t.Errorf("paused: %v", database.paused)
			}
			health, _ := watch.Health(t.Context())
			if !strings.HasPrefix(health.Detail, "The real trades of rule 'Mine': broken after 25 trades: ") {
				t.Errorf("health says %q", health.Detail)
			}
			for _, said := range []string{strings.Join(told, "\n"), health.Detail} {
				if strings.Contains(said, "the rule no longer runs what its reference was made with "+c.said) == alike {
					t.Errorf("said %q", said)
				}
			}
		})
	}
}
