package architecture

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// The console writes "95%" and "€5" on its pages (admin_ui/src/components/words.test.ts, the formats of ioiti-ui), and so do the
// sentences that its server makes. Those of the packages that the trading services share (internal/disk, internal/rules) still have a
// space: a change there makes their programs others.
func TestTheConsolesSentencesWriteAFigureAsItsPagesDo(t *testing.T) {
	refused := map[string]*regexp.Regexp{
		// A space, the sign (doubled for what formats it), and nothing after it that makes it a place to fill: " %s", " %.2f".
		"a percentage with a space": regexp.MustCompile(`[ \x{a0}\x{202f}]%(?:%|$|[\s,;:)"'”]|\.(?:\D|$))`),
		"an amount before its sign": regexp.MustCompile(`(?:^|\d|%[\d.]*[a-z])[ \x{a0}\x{202f}]€`),
	}
	allowed := map[string]string{
		filepath.Join("internal", "admin", "paper", "paper.go"): "the name of a day on paper, kept with the runs made before",
	}
	looked := 0
	for _, folder := range []string{filepath.Join("internal", "admin"), filepath.Join("cmd", "wata-admin")} {
		root := filepath.Join("..", "..")
		for path, file := range parsedIn(t, filepath.Join(root, folder), true) {
			name, err := filepath.Rel(root, path)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(node ast.Node) bool {
				text, is := node.(*ast.BasicLit)
				if !is || text.Kind != token.STRING {
					return true
				}
				looked++
				said, err := strconv.Unquote(text.Value)
				if err != nil {
					t.Fatal(name, err)
				}
				for what, form := range refused {
					if form.MatchString(said) && allowed[name] == "" {
						t.Errorf("%s writes %s: %.120q", name, what, said)
					}
				}
				return true
			})
		}
	}
	if looked < 10_000 {
		t.Errorf("only %d texts were looked at", looked)
	}
}
