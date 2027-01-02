package counted

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestACountIsWrittenWithItsNoun(t *testing.T) {
	for _, one := range []struct{ said, want string }{
		{Of(0, "trade"), "0 trades"}, {Of(1, "trade"), "1 trade"}, {Of(int64(3), "other rule"), "3 other rules"},
		{Of(1, "process", "processes"), "1 process"}, {Of(2, "process", "processes"), "2 processes"},
	} {
		if one.said != one.want {
			t.Errorf("%q, not %q", one.said, one.want)
		}
	}
}

// What the operator reads says "3 trades" or "1 trade". Left out: what names no number, what goes to a log, and what the AI
// agent alone is told.
func TestNoPageSaysAPluralBetweenBrackets(t *testing.T) {
	left := map[string]bool{
		"section/section.go": true, "endpoint/protocol/protocol.go": true,
		"agent/conversations/agent.go": true, "mcptokens/tokens.go": true,
		"agent/prompts/subjects.go": true,
	}
	between, files, looked := regexp.MustCompile(`[a-z]\((s|es)\)`), token.NewFileSet(), 0
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		if name, _ := filepath.Rel("..", path); left[filepath.ToSlash(name)] {
			return nil
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if text, is := node.(*ast.BasicLit); is && text.Kind == token.STRING {
				if looked++; between.MatchString(text.Value) {
					t.Errorf("%s: %s: counted.Of writes a count with its noun", files.Position(text.Pos()), text.Value)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if looked < 5_000 {
		t.Errorf("%d texts looked at: far fewer than there are", looked)
	}
}
