package architecture

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

// How much is read without being asked for: AGENTS.md at the start of every session, a note with each file it is about.
const (
	mostLines   = 200
	mostOfAll   = 16_000
	mostOfANote = 40_000
)

var (
	// The notes that are about a whole language: a file that they alone are about has no topic's note.
	general = []string{"go.md", "admin-ui.md", "ioiti-ui.md"}
	// The packages that no topic's note is about: all the others are written with them (docs/notes/go.md).
	everyones = slices.Concat(python, []string{"architecture", "ask", "fault", "jsonfile", "pause", "reference"})
)

type note struct {
	name  string   // "trading.md"
	about []string // the files it is read with: "internal/trader/**", "internal/admin/*.go", "etc/config_example.json"
	text  string
}

// notes are those of docs/notes, each with the paths that its first lines give.
func notes(t *testing.T) (found []note) {
	t.Helper()
	first := regexp.MustCompile(`\A---\npaths:\n((?:  - "[^"\n]+"\n)+)---\n\n# `)
	entries, err := os.ReadDir(filepath.Join(reference.Root(t), "docs", "notes"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		one := note{name: entry.Name(), text: reference.File(t, "docs/notes/"+entry.Name())}
		paths := first.FindStringSubmatch(one.text)
		if paths == nil {
			t.Fatalf("docs/notes/%s does not begin with the paths it is about, then its title", one.name)
		}
		for _, line := range regexp.MustCompile(`"(.+)"`).FindAllStringSubmatch(paths[1], -1) {
			one.about = append(one.about, line[1])
		}
		found = append(found, one)
	}
	return found
}

// AGENTS.md is read whole by every session, whatever its work: what one topic alone needs is in that topic's note, and
// the list of the notes is how a session that has opened no file yet finds its own.
func TestWhatEverySessionReadsIsShort(t *testing.T) {
	text := reference.File(t, "AGENTS.md")
	if lines := strings.Count(text, "\n"); lines > mostLines || len(text) > mostOfAll {
		t.Errorf("AGENTS.md is %d lines and %d bytes long, for %d and %d at most: what a topic alone needs goes in its note (docs/notes)",
			lines, len(text), mostLines, mostOfAll)
	}
	for _, one := range notes(t) {
		if len(one.text) > mostOfANote {
			t.Errorf("docs/notes/%s is %d bytes long, for %d at most: make two of it, each with its own paths", one.name, len(one.text), mostOfANote)
		}
		if !strings.Contains(text, "\n| `docs/notes/"+one.name+"` | ") {
			t.Errorf("docs/notes/%s is not on the list of AGENTS.md", one.name)
		}
	}
}

// Claude Code reads a note by itself once a file it is about is opened: .claude/rules leads there, and the paths are
// those of files that are there. A folder is written folder/**.
func TestEachNoteIsReadWithTheFilesItIsAbout(t *testing.T) {
	root := reference.Root(t)
	if to, err := os.Readlink(filepath.Join(root, ".claude", "rules", "notes")); err != nil || filepath.ToSlash(to) != "../../docs/notes" {
		t.Error(".claude/rules/notes does not lead to docs/notes:", to, err)
	}
	for _, one := range notes(t) {
		for _, about := range one.about {
			name, folder := strings.CutSuffix(about, "/**")
			there, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(name)))
			if err != nil || len(there) == 0 || strings.Contains(name, "**") {
				t.Errorf("docs/notes/%s is about %s, which is not there", one.name, about)
			} else if what, err := os.Stat(there[0]); err != nil || what.IsDir() != folder {
				t.Errorf("docs/notes/%s is about %s: a folder is written folder/**, a file by its name", one.name, about)
			}
		}
	}
}

// What is known of a package, or of a part of the pages, comes with it: each is in the paths of a topic's note.
func TestEachPackageHasItsNote(t *testing.T) {
	var topics []string
	for _, one := range notes(t) {
		if !slices.Contains(general, one.name) {
			topics = append(topics, one.about...)
		}
	}
	hasOne := func(folder string) bool {
		return slices.ContainsFunc(topics, func(about string) bool {
			under, whole := strings.CutSuffix(about, "/**")
			return whole && (folder == under || strings.HasPrefix(folder, under+"/")) || about == folder+"/*.go"
		})
	}
	var folders []string
	for _, one := range packages(t) {
		if !of(inside(one.ImportPath), everyones) {
			folders = append(folders, strings.TrimPrefix(one.ImportPath, module))
		}
	}
	const pages = "admin_ui/src/features"
	features, err := os.ReadDir(filepath.Join(reference.Root(t), filepath.FromSlash(pages)))
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range features {
		if one.IsDir() {
			folders = append(folders, path.Join(pages, one.Name()))
		}
	}
	for _, folder := range folders {
		if !hasOne(folder) {
			t.Errorf("%s is in the paths of no topic's note: add it to the one that says what is known of it (docs/notes)", folder)
		}
	}
}
