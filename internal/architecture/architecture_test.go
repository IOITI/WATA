// Package architecture holds the layout of WATA's Go: which package may import which (docs/go-port/README.md).
package architecture

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path"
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
	domain = []string{"market", "rules", "disk"}
	// How a program is set up, and the outside it talks to.
	ground = []string{"config", "logging", "vault", "postgres", "rabbit"}
	// One per container. None knows another, and nothing but a program knows one.
	services = []string{}
	// For tests alone, and what builds the programs: in none of them.
	apart = []string{"reference", "postgres/postgrestest", "architecture", "tools/programs"}
)

// outside says which package alone may import a library, so that changing one is that package's business.
var outside = map[string]string{
	"github.com/jackc/pgx/v5":         "postgres",
	"github.com/rabbitmq/amqp091-go":  "rabbit",
	"github.com/santhosh-tekuri/":     "schema",
	"github.com/coder/websocket":      "stream",
	"github.com/anthropics/":          "agent",
	"github.com/modelcontextprotocol": "mcpserver",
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
		if name != "" && !of(name, slices.Concat(python, domain, ground, services, apart)) {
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
			case of(name, domain) && !of(known, slices.Concat(python, domain)):
				t.Errorf("internal/%s imports internal/%s: it computes from what it is given", name, known)
			case of(known, services) && !program && strings.Split(name, "/")[0] != strings.Split(known, "/")[0]:
				t.Errorf("%s imports internal/%s: a service is known by its program alone", one.ImportPath, known)
			}
		}
		if of(name, slices.Concat(python, domain)) {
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
					if name := inside(one.ImportPath); !of(name, []string{owner}) {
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
