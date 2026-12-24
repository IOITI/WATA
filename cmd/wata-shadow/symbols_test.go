package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/IOITI/wata/internal/"

// forbidden are the functions that order, change the session, renew the login, take a code, publish or take a message,
// speak to the operator or restart a container: none of them may be in the program that is shipped.
var forbidden = []string{
	`saxo\.\(\*Client\)\.(Place|Cancel|TakeFullTrading)(-fm)?$`,
	`saxo/login\.New$`,
	`saxo/login\.\(\*Login\)\.`,
	`saxo/login\.\(\*server\)\.`,
	`saxo/login\.(SealCode|seal)$`,
	`saxo/access\.`,
	`rabbit\.\(\*Publisher\)\.Publish`,
	`rabbit\.Server\.(Consume|Publisher)`,
	`telegram\.\(\*Sender\)\.`,
	`postgres\.\(\*DB\)\.(CreateTables|RenewSaxoTokens|ClaimSaxoCode|HandOverSaxoCode|SaxoLoginLapsed|SealCredential|RecordCheck)$`,
	`internal/control\.(\(\*docker\)\.restart|\(\*desk\)\.(restart|carryOut|handler|mayRestart)|Run)`,
	`capital\.(\(\*Client\)|\(\*Stream\)|NewClient|NewStream)`, // a session of Capital.com could end the feed's
	`internal/feed\.`,
	`internal/(notifier|admin|release)\.`,
	`internal/scheduler\.(toWebServer|toQueue|newService|Run)`,
}

// symbols are the functions linked into a program built for the server, none inlined so that each that is there is named.
func symbols(t *testing.T, program string) []string {
	t.Helper()
	built := filepath.Join(t.TempDir(), "program")
	build := exec.Command("go", "build", "-gcflags=all=-l", "-o", built, "github.com/IOITI/wata/cmd/"+program)
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if said, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%s: %s", err, said)
	}
	listed, err := exec.Command("go", "tool", "nm", built).Output()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for line := range strings.Lines(string(listed)) {
		if fields := strings.Fields(line); len(fields) >= 3 && strings.HasPrefix(fields[2], module) {
			names = append(names, strings.TrimPrefix(strings.Join(fields[2:], " "), module))
		}
	}
	return names
}

func found(names []string, pattern string) []string {
	of := regexp.MustCompile("^(?:" + pattern + ")")
	var all []string
	for _, name := range names {
		if of.MatchString(name) {
			all = append(all, name)
		}
	}
	return all
}

func TestTheProgramCannotOrderRenewNorSpeak(t *testing.T) {
	names := symbols(t, "wata-shadow")
	for _, pattern := range forbidden {
		if in := found(names, pattern); len(in) > 0 {
			t.Errorf("wata-shadow holds %v", in)
		}
	}
	// The same reading finds what it must: without this a change of the toolchain could leave the test seeing nothing.
	for _, there := range []string{`saxo\.\(\*Client\)\.Positions`, `trader\.Serve$`, `monitor\.Serve$`, `engine\.Serve$`, `webserver\.Service$`, `watchlist\.Serve$`, `recorder\.Serve$`, `scheduler\.Serve$`, `shadow\.AfterClose$`, `control\.States$`, `saxo/login\.Borrowed$`} {
		if len(found(names, there)) == 0 {
			t.Errorf("%s is not among the symbols: the test reads them wrong", there)
		}
	}
	trading := symbols(t, "wata-trader")
	for _, there := range []string{`saxo\.\(\*Client\)\.Place`, `saxo/login\.\(\*Login\)\.`, `rabbit\.\(\*Publisher\)\.Publish`} {
		if len(found(trading, there)) == 0 {
			t.Errorf("%s is not among the trader's symbols: the pattern finds nothing anywhere", there)
		}
	}
}

// The shadow's own files name nothing that trades, renews or speaks: the symbols say what is linked, this says it was not
// even written.
func TestTheShadowsFilesNameNothingThatActs(t *testing.T) {
	never := map[string][]string{
		"access": {"Open"}, "login": {"New", "SealCode"}, "telegram": {"NewSender"}, "rabbit": {"Telegram", "Ops"},
		"saxo": {"Stop"}, "engine": {"Run"}, "postgres": {"FromConfig", "Occasional"}, "program": {"Run"}, "trader": {"Run"}, "monitor": {"Run"},
	}
	acting := map[string]bool{"Publisher": true, "Consume": true, "Publish": true, "CreateTables": true, "Protect": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	more, err := filepath.Glob("../../internal/shadow/*.go")
	if err != nil || len(more) == 0 {
		t.Fatal("the package's files are not found")
	}
	for _, path := range append(files, more...) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			selected, is := node.(*ast.SelectorExpr)
			if !is {
				return true
			}
			of, _ := selected.X.(*ast.Ident)
			if acting[selected.Sel.Name] || of != nil && slices.Contains(never[of.Name], selected.Sel.Name) {
				t.Errorf("%s names %v.%s", path, of, selected.Sel.Name)
			}
			return true
		})
	}
}
