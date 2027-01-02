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

// AGENTS.md is read at the start of every session, a note (docs/notes) with the files it is about, README.md and the guide
// (docs/guide) by whoever installs WATA, CONTRIBUTING.md and SECURITY.md by who has something to say of it: a file that they
// name is there, and so is the note that another sends to.
func TestTheFilesThatTheDocumentsNameAreThere(t *testing.T) {
	named := regexp.MustCompile("(?:^|[\\s(`\"])((?:cmd|conformance|deploy|docs/(?:brand|go-port|guide|notes)|etc|internal|lab|skills|tests|\\.github|admin_ui)/[\\w./*-]*[\\w*])(-?<)?")
	sentTo := regexp.MustCompile("`([a-z][a-z-]*\\.md)`")
	root := reference.Root(t)
	least := map[string]int{"AGENTS.md": 20, "README.md": 20, "CONTRIBUTING.md": 3, "SECURITY.md": 3}
	for _, one := range notes(t) {
		least["docs/notes/"+one.name] = 1
	}
	for _, depth := range []string{"*.md", "*/*.md"} {
		pages, err := filepath.Glob(filepath.Join(root, "docs", "guide", filepath.FromSlash(depth)))
		if err != nil || len(pages) == 0 {
			t.Fatal("no page of the guide:", err)
		}
		for _, page := range pages {
			name, err := filepath.Rel(root, page)
			if err != nil {
				t.Fatal(err)
			}
			least[filepath.ToSlash(name)] = 0
		}
	}
	for document, atLeast := range least {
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
		if found < atLeast {
			t.Errorf("%s: %d files named, which is not how it was", document, found)
		}
		for _, one := range sentTo.FindAllStringSubmatch(text, -1) {
			if _, is := least["docs/notes/"+one[1]]; !is {
				t.Errorf("%s sends to %s, which is no note", document, one[1])
			}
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
