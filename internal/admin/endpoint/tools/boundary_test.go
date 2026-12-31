package tools

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What the endpoint can never reach: nothing that trades, speaks for the operator or holds a
// credential. What its code may import of WATA's own is listed here: a package added is a decision.
var allowed = []string{
	// The endpoint itself.
	"admin/endpoint", "admin/endpoint/protocol", "admin/endpoint/pydantic", "admin/endpoint/tools", "admin/toolbox",
	// Text, numbers, moments and refusals.
	"pyjson", "pynum", "pytext", "pytime", "jsonfile", "fault", "admin/refuse", "web", "program", "postgres",
	// What the tools read and the little they write: scripts and rules, the journal, the recorded data, the runs.
	"pine", "admin/rulehistory", "admin/indicators", "research/experiments", "research/rulecheck", "research/requests",
	"admin/book", "admin/datapages", "admin/providers", "admin/downloads", "admin/studies", "admin/compared",
	"admin/dayindicator", "admin/enginemonitor", "admin/ledger", "admin/signalrules", "admin/backtests",
	"admin/autopsy", "admin/propfirm", "admin/verdict", "admin/record", "admin/memory", "admin/marketdays",
	"admin/daynotes", "admin/edgeguard", "admin/livechecks", "admin/mcptokens", "admin/section", "admin/hours",
	"admin/dayrisk", "admin/portfolios", "admin/docs", "bars", "research/study",
	"backtest/settings", "backtest/edge", "backtest/regimes",
	// The throttle of refused tokens, the sign-in's own.
	"admin/operator",
}

// Who may set a rule's mode, start an order, restart a service or write the configuration is never named.
var forbidden = []string{"SetRuleMode", "PauseEntries", "ResumeEntries", "ClosePosition", "SendSignal", "Publish("}

func sources(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		content, err := os.ReadFile(path)
		found[path] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheEndpointImportsOnlyWhatItMay(t *testing.T) {
	for path := range sources(t) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imported := range file.Imports {
			name, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			inside, ours := strings.CutPrefix(name, "github.com/IOITI/wata/internal/")
			if ours && !slices.Contains(allowed, inside) {
				t.Errorf("%s imports internal/%s, which the endpoint may not", path, inside)
			}
		}
	}
}

func TestNothingOfTheEndpointActsOnWATA(t *testing.T) {
	modes := 0
	for path, content := range sources(t) {
		for _, word := range forbidden {
			if strings.Contains(content, word) {
				t.Errorf("%s names %s", path, word)
			}
		}
		// The one change of a rule's mode: Claude's own, between shadow and off (shadow.go).
		set := strings.Count(content, ".SetMode(")
		if modes += set; set > 0 && filepath.Base(path) != "shadow.go" {
			t.Errorf("%s sets a rule's mode", path)
		}
	}
	if modes != 1 {
		t.Errorf("a rule's mode is set %d times, not once", modes)
	}
}

// The research method the tools' studies run (internal/research) is held to the same: recorded prices, scripts and
// text, nothing that trades, speaks or holds a credential.
func TestTheResearchImportsOnlyWhatItNeeds(t *testing.T) {
	needed := []string{"backtest/edge", "backtest/recorded", "backtest/regimes", "bars", "config", "history", "jsonfile",
		"market", "pine", "pine/replay", "pine/runner", "program", "pyjson", "pynum", "pytext", "pytime", "turbo"}
	read := 0
	err := filepath.WalkDir("../../../research", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		read++
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imported := range file.Imports {
			inside, ours := strings.CutPrefix(strings.Trim(imported.Path.Value, `"`), "github.com/IOITI/wata/internal/")
			if ours && !strings.HasPrefix(inside, "research/") && !slices.Contains(needed, inside) {
				t.Errorf("%s imports internal/%s, which the research may not", path, inside)
			}
		}
		return nil
	})
	if err != nil || read == 0 {
		t.Fatal("not read", err)
	}
}
