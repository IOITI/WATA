package architecture

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

// What the operator makes on their own machine: git leaves it out.
var operators = []string{"deploy/.env", "deploy/tools/ansible/inventory/inventory.ini", "etc/config.json"}

// AGENTS.md is read at the start of every session, and README.md by whoever installs WATA: a file that they name is there.
func TestTheFilesThatTheDocumentsNameAreThere(t *testing.T) {
	named := regexp.MustCompile("(?:^|[\\s(`\"])((?:cmd|conformance|deploy|docs/go-port|etc|internal|lab|skills|tests|\\.github|admin_ui)/[\\w./*-]*[\\w*])(-?<)?")
	root := reference.Root(t)
	for _, document := range []string{"AGENTS.md", "README.md"} {
		text, found := reference.File(t, document), 0
		text, _, _ = strings.Cut(text, "ioiti-ui:guide start") // what ioiti-ui says of its own files
		for _, one := range named.FindAllStringSubmatch(text, -1) {
			path := strings.TrimSuffix(one[1], ".")
			if one[2] != "" || slices.Contains(operators, path) { // a name with a part of it left open: cmd/wata-<service>
				continue
			}
			found++
			if there, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(path))); err != nil || len(there) == 0 {
				t.Errorf("%s names %s, which is not there", document, path)
			}
		}
		if found < 20 {
			t.Errorf("%s: %d files named, which is not how it was", document, found)
		}
	}
}

// A table that exists is never altered: what a release adds goes in a table of its own, which the services make as they
// start. A service of the release before then goes on writing in the tables it knows.
func TestNoTableThatExistsIsAltered(t *testing.T) {
	altered := regexp.MustCompile(`(?im)^\s*(ALTER|DROP|TRUNCATE|RENAME)\b.*`)
	made := regexp.MustCompile(`(?im)^\s*CREATE\s+(UNIQUE\s+)?(TABLE|INDEX|SEQUENCE)\s+(IF NOT EXISTS\s+)?`)
	files := 0
	folder := filepath.Join(reference.Root(t), "internal", "postgres", "schema")
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files++
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, line := range altered.FindAllString(string(content), -1) {
			t.Errorf("%s: %s", entry.Name(), strings.TrimSpace(line))
		}
		for _, one := range made.FindAllStringSubmatch(string(content), -1) {
			if one[3] == "" {
				t.Errorf("%s: %q fails on a database that has it", entry.Name(), strings.TrimSpace(one[0]))
			}
		}
		return nil
	})
	if err != nil || files < 5 {
		t.Fatal(files, err)
	}
}
