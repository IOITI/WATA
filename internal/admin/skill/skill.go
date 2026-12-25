// Package skill reads the Claude Desktop skill "WATA backtest optimizer" (skills/wata-backtest-optimizer), for the tests
// that hold it to WATA's code: Claude reads it far from this repository, with the tools of the MCP endpoint alone, so that a
// tool renamed, a setting gone or a check moved would leave it wrong in silence.
package skill

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

const (
	// Folder is the skill's, from the repository's root.
	Folder = "skills/wata-backtest-optimizer"
	// Main is what Claude reads first; the others stand beside it in references/, and are read when it says so.
	Main = "SKILL.md"
)

// Texts are its files, by the path each link of them names.
func Texts(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	root := filepath.Join(reference.Root(t), filepath.FromSlash(Folder))
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() == ".DS_Store" {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		found[filepath.ToSlash(name)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Text is one of its files.
func Text(t *testing.T, name string) string {
	t.Helper()
	text, there := Texts(t)[name]
	if !there {
		t.Fatalf("%s/%s is not there", Folder, name)
	}
	return text
}

// Table are the rows of the first table under a heading, without its header: each cell stripped.
func Table(t *testing.T, text, heading string) (rows [][]string) {
	t.Helper()
	_, under, there := strings.Cut(text, heading)
	if !there {
		t.Fatalf("%q is no heading of it", heading)
	}
	for line := range strings.Lines(under) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			if rows != nil {
				break
			}
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	if len(rows) < 3 {
		t.Fatalf("no table under %q", heading)
	}
	return rows[2:]
}

var (
	example = regexp.MustCompile("(?s)```json\n(.*?)```")
	quoted  = regexp.MustCompile("`([a-z_]+)`")
)

// Examples are the blocks of JSON of a text.
func Examples(t *testing.T, text string) (found []any) {
	t.Helper()
	for _, block := range example.FindAllStringSubmatch(text, -1) {
		read, err := pyjson.Unmarshal([]byte(block[1]))
		if err != nil {
			t.Fatalf("%v in:\n%s", err, block[1])
		}
		found = append(found, read)
	}
	return found
}

// Example is the first of them that is an object with this field.
func Example(t *testing.T, text, field string) *pyjson.Object {
	t.Helper()
	for _, one := range Examples(t, text) {
		if object, ok := one.(*pyjson.Object); ok && object.Has(field) {
			return object
		}
	}
	t.Fatalf("no example has %s", field)
	return nil
}

// Names are those that a text writes as code: `trades`.
func Names(text string) (found []string) {
	for _, name := range quoted.FindAllStringSubmatch(text, -1) {
		found = append(found, name[1])
	}
	return found
}
