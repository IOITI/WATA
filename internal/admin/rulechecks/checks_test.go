package rulechecks

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

// said is a checker that answers what it is told to.
type said struct {
	read *rulecheck.Read
	err  error
	asks int
}

func (s *said) RuleCheck(context.Context, string, []rulecheck.Library, bool) (*rulecheck.Read, error) {
	s.asks++
	return s.read, s.err
}

func (s *said) Versions() *pyjson.Object { return pyjson.Obj("rule_check", int64(1)) }
func (s *said) Stop()                    {}

// aRule is a rule in shadow, with its script, in a folder of its own.
func aRule(t *testing.T) (folder string, scripts *pine.Scripts, rules *pine.Rules, rule pine.Rule) {
	t.Helper()
	folder = t.TempDir()
	scripts = pine.NewScripts(folder)
	script, err := scripts.Create(pine.Draft{Name: "Cross", Source: "//@version=6\nindicator(\"Cross\")\nalertcondition(close > open, title = \"Enter\")\n"})
	if err != nil {
		t.Fatal(err)
	}
	rules = pine.NewRules(scripts)
	loaded, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	err = rules.Write(func(w *pine.Writer) error {
		saved, err := w.Create(pyjson.Obj("name", "one", "asset", pyjson.Obj("provider", "capital", "key", "US100"),
			"bars", pyjson.Obj("type", "time", "timeframe", "1"), "script", pyjson.Obj("id", script.ID, "version", int64(1)),
			"alerts", []any{pyjson.Obj("title", "Enter", "action", "long")}, "indice", "us100"), loaded.Revision, pine.Shadow, "")
		rule = saved.Rule
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return folder, scripts, rules, rule
}

// Going live reads a rule's check: where there is none to read, nothing is held against the rule, as in Python; where the
// checker ended as it read the script, the switch fails.
func TestACheckerThatEndsHoldsARuleBack(t *testing.T) {
	folder, scripts, rules, rule := aRule(t)
	for name, one := range map[string]struct {
		checker *said
		memory  process.Usage
		fails   bool
		verdict any
		asks    int
	}{
		"it reads the script":         {&said{read: &rulecheck.Read{Check: pyjson.Obj("version", int64(1), "findings", []any{pyjson.Obj("id", "barstate", "level", "repaints")}), TradingView: []any{}}}, process.Usage{Limit: 1 << 30}, false, "repaints", 1},
		"it is not built here":        {&said{err: rulecheck.ErrNoChecker}, process.Usage{Limit: 1 << 30}, false, nil, 1},
		"it refuses the script":       {&said{err: &runner.Failed{}}, process.Usage{Limit: 1 << 30}, false, nil, 1},
		"it ended":                    {&said{err: &runner.Down{Why: "The Pine runner ended (exit code -9)"}}, process.Usage{Limit: 1 << 30}, true, nil, 1},
		"the memory is short":         {&said{}, process.Usage{Limit: 1 << 30, Used: 1<<30 - checkerFree<<20 + 1}, false, nil, 0},
		"the memory is short, nearly": {&said{err: errors.New("no")}, process.Usage{Limit: 1 << 30, Used: 1<<30 - checkerFree<<20}, false, nil, 1},
	} {
		t.Run(name, func(t *testing.T) {
			checks := New(Settings{Folder: folder + "/" + t.Name(), Scripts: scripts, Rules: rules, Checker: one.checker,
				Memory: func() (process.Usage, bool) { return one.memory, true }, Log: slog.New(slog.DiscardHandler)})
			found, err := checks.ForReadiness(t.Context(), &rule)
			if (err != nil) != one.fails || found.Get("verdict") != one.verdict || one.checker.asks != one.asks {
				t.Errorf("%v, %v, asked %d times", found, err, one.checker.asks)
			}
		})
	}
}
