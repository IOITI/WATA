package tools_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What the AI agent may never do, held by reading its code (tests/test_agent_boundary.py): it never changes a rule's
// mode, never reaches what trades or speaks for the operator, and never imports the configuration's editor.

const module = "github.com/IOITI/wata/internal/"

// never is what the agent's code may not import: what trades, the operator's credentials and sessions, the
// configuration's editor, the pause, the restarts and the deploy, and the queues behind them.
var never = []string{
	"trader", "monitor", "broker", "saxo", "rabbit", "telegram", "notifier", "vault", "control", "release",
	"admin/actions", "admin/operator", "admin/editor", "admin/services", "admin/system", "admin/saxologin",
	"admin/credentials", "admin/trading", "admin/downloads", "admin/liveprices",
}

// code is every Go file of the agent and of what reads the admin for it, tests left out. The agent's routes (pages.go,
// Python's src/admin/routers/agent.py) are not the agent: the operator's click saves a proposal of settings there.
func code(t *testing.T) map[string]*ast.File {
	files := map[string]*ast.File{}
	for _, root := range []string{"..", "../../agentreads"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
				entry.Name() == "pages.go" {
				return err
			}
			files[path], err = parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) < 8 {
		t.Fatalf("only %d files read", len(files))
	}
	return files
}

func TestTheAgentImportsNothingThatTradesOrSpeaksForTheOperator(t *testing.T) {
	for path, file := range code(t) {
		for _, imported := range file.Imports {
			name, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			inside, ours := strings.CutPrefix(name, module)
			if ours && slices.ContainsFunc(never, func(one string) bool {
				return inside == one || strings.HasPrefix(inside, one+"/")
			}) {
				t.Errorf("%s imports %s", path, inside)
			}
		}
	}
}

func TestTheAgentNeverSetsARulesMode(t *testing.T) {
	for path, file := range code(t) {
		ast.Inspect(file, func(node ast.Node) bool {
			if selected, is := node.(*ast.SelectorExpr); is && selected.Sel.Name == "SetMode" {
				t.Errorf("%s reaches SetMode", path)
			}
			return true
		})
	}
}
