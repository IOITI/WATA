// Package architecture holds the layout of WATA's Go: which package may import which (docs/go-port/README.md).
package architecture

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/IOITI/wata/"

// What each layer is made of. A package is named here, or the test fails: where it stands is decided as it is made.
var (
	// What Python's standard library answers. It knows nothing of WATA.
	python = []string{"pynum", "pyrand", "pyjson", "pytext", "pytime"}
	// WATA's own knowledge: computed from what it is given, with no network, no database, no process.
	domain = []string{"market", "rules", "disk", "bars", "turbo", "trades", "message", "deploy", "cluster"}
	// How a program is set up, and the outside it talks to.
	ground = []string{"config", "logging", "vault", "postgres", "rabbit", "schema", "process", "saxo", "capital", "telegram", "web", "ask", "jsonfile", "program", "fault", "pause", "lease", "plain"}
	// What several programs do with both: a Pine script run, an order sent and followed, a backtest.
	work = []string{"history", "pine", "broker", "finder", "backtest", "research", "elsewhere"}
	// One per container, and what the admin alone is made of. None knows another, and nothing but a program knows one.
	services = []string{
		"webserver", "trader", "monitor", "watchlist", "scheduler", "notifier", "recorder", "feed", "engine", "control",
		"admin", "release",
		"disk/sampling",                                                                      // the host's own: under disk by its subject, a program's by what it does
		"cluster/vote", "cluster/link", "cluster/agent", "cluster/replica", "cluster/mirror", // and so is what an agent of the cluster is made of
	}
	// For tests alone, and what builds the programs: in none of them.
	apart = []string{
		"reference", "market/markettest", "postgres/postgrestest", "backtest/recorded/recordedtest", "broker/brokertest", "cluster/clustertest", "admin/backtests/runstest", "admin/skill",
		"architecture",
		"tools/programs",
	}
)

// outside says which packages alone may import a library, so that changing one is their business.
var outside = map[string]string{
	"github.com/jackc/pgx/v5":        "postgres cluster/replica",
	"github.com/rabbitmq/amqp091-go": "rabbit",
	"github.com/coder/websocket":     "saxo capital",
	"github.com/anthropics/":         "admin/agent",
	"golang.org/x/image":             "research/picture",
	"github.com/hashicorp/":          "cluster/vote",
}

// What a computation has no use for.
var impure = []string{"net", "net/http", "database/sql", "os/exec"}

// Names that say nothing of what a package is about.
var vague = []string{"util", "utils", "common", "helper", "helpers", "misc", "shared", "base", "lib", "types", "models"}

type listed struct {
	ImportPath   string
	Name         string
	Standard     bool
	Imports      []string
	TestImports  []string
	XTestImports []string
}

func packages(t *testing.T) []listed {
	t.Helper()
	output, err := exec.Command("go", "list", "-json=ImportPath,Name,Standard,Imports,TestImports,XTestImports", module+"...").Output()
	if err != nil {
		t.Fatal(err)
	}
	var found []listed
	for decoder := json.NewDecoder(bytes.NewReader(output)); ; {
		var one listed
		if err := decoder.Decode(&one); errors.Is(err, io.EOF) {
			return found
		} else if err != nil {
			t.Fatal(err)
		}
		found = append(found, one)
	}
}

// inside is a package's name under internal/, "" for any other.
func inside(importPath string) string {
	name, is := strings.CutPrefix(importPath, module+"internal/")
	if !is {
		return ""
	}
	return name
}

// of says whether a package is one of those named, or under one.
func of(name string, names []string) bool {
	return slices.ContainsFunc(names, func(one string) bool { return name == one || strings.HasPrefix(name, one+"/") })
}

func TestEachPackageKnowsOnlyWhatStandsUnderIt(t *testing.T) {
	for _, one := range packages(t) {
		name := inside(one.ImportPath)
		program := strings.HasPrefix(one.ImportPath, module+"cmd/")
		if name != "" && !of(name, slices.Concat(python, domain, ground, work, services, apart)) {
			t.Errorf("internal/%s is in no layer: name it in the one it belongs to", name)
		}
		if slices.Contains(vague, path.Base(one.ImportPath)) || slices.Contains(vague, one.Name) {
			t.Errorf("%s: a package is named by what it is about", one.ImportPath)
		}
		for _, imported := range one.Imports {
			known := inside(imported)
			if known == "" {
				continue
			}
			switch {
			case of(name, apart):
			case of(known, apart):
				t.Errorf("%s imports internal/%s, which is for tests alone", one.ImportPath, known)
			case of(name, python) && !of(known, python):
				t.Errorf("internal/%s imports internal/%s: it knows nothing of WATA", name, known)
			case of(name, domain) && !of(name, services) && !of(known, slices.Concat(python, domain)):
				t.Errorf("internal/%s imports internal/%s: it computes from what it is given", name, known)
			case of(name, ground) && of(known, work):
				t.Errorf("internal/%s imports internal/%s, which stands on it", name, known)
			case of(known, services) && !program && strings.Split(name, "/")[0] != strings.Split(known, "/")[0]:
				t.Errorf("%s imports internal/%s: a service is known by its program alone", one.ImportPath, known)
			}
		}
		if of(name, slices.Concat(python, domain)) && !of(name, slices.Concat(services, apart)) {
			for _, imported := range one.Imports {
				if slices.Contains(impure, imported) {
					t.Errorf("internal/%s imports %s: it computes from what it is given", name, imported)
				}
			}
		}
	}
}

func TestALibraryIsKnownByOnePackage(t *testing.T) {
	for _, one := range packages(t) {
		for _, imported := range slices.Concat(one.Imports, one.TestImports, one.XTestImports) {
			if strings.HasPrefix(imported, module) || !strings.Contains(strings.Split(imported, "/")[0], ".") {
				continue
			}
			found := false
			for library, owner := range outside {
				if strings.HasPrefix(imported, library) {
					found = true
					if name := inside(one.ImportPath); !of(name, strings.Fields(owner)) {
						t.Errorf("%s imports %s, which internal/%s alone knows", one.ImportPath, imported, owner)
					}
				}
			}
			if !found && !strings.HasPrefix(imported, "golang.org/x/") {
				t.Errorf("%s imports %s: a library is named here with the package that uses it", one.ImportPath, imported)
			}
		}
	}
}

// A name, an id or a day with a line break after it is none: Python's $ lets one through, and it then went into a path, a
// message or a line of a log. Only what is looked for in a text of others may end so.
func TestNoPatternTakesALineBreakAfterAName(t *testing.T) {
	allowed := map[string]string{
		"internal/message/turbo.go":           "a turbo's description, as Saxo writes it",
		"internal/admin/editor/merge.go":      "keys that are held back from an edit, all the more",
		"internal/schema/pattern/writer.go":   "Python's patterns, written as Go's",
		"internal/schema/pattern/pattern.go":  "Python's patterns, written as Go's",
		"internal/admin/endpoint/pydantic.go": "Python's patterns, written as Go's",
	}
	root := filepath.Join("..", "..")
	looked := 0
	for _, folder := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, folder), func(at string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(at, ".go") || strings.HasSuffix(at, "_test.go") {
				return err
			}
			name, err := filepath.Rel(root, at)
			if err != nil {
				return err
			}
			text, err := os.ReadFile(at)
			looked++
			if strings.Contains(string(text), `\n?$`) && allowed[filepath.ToSlash(name)] == "" {
				t.Errorf("%s: a pattern takes a line break after what it describes", name)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if looked < 500 {
		t.Errorf("only %d files were looked at", looked)
	}
}
