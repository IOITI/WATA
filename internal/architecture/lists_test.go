package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/control"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/disk/sampling"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/release/shipped"
	"github.com/IOITI/wata/internal/vault"
)

// parsedIn is every file of a folder, and of those under it when asked, but for the tests'.
func parsedIn(t *testing.T, folder string, under bool) map[string]*ast.File {
	t.Helper()
	found := map[string]*ast.File{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && path != folder && !under:
			return fs.SkipDir
		case !entry.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go"):
			found[path], err = parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		}
		return err
	})
	if err != nil || len(found) == 0 {
		t.Fatal(folder, len(found), err)
	}
	return found
}

var aWrite = regexp.MustCompile(`\b(?:INSERT\s+INTO|UPDATE|DELETE\s+FROM|TRUNCATE|MERGE\s+INTO)\s+([a-z_.]+)`)

// tablesWritten are those that the texts of a part of a file write.
func tablesWritten(node ast.Node) map[string]bool {
	tables := map[string]bool{}
	ast.Inspect(node, func(node ast.Node) bool {
		if literal, is := node.(*ast.BasicLit); is && literal.Kind == token.STRING {
			for _, found := range aWrite.FindAllStringSubmatch(literal.Value, -1) {
				tables[found[1]] = true
			}
		}
		return true
	})
	return tables
}

// The console reads the database through connections that cannot write. It has one that can, for these tables alone: the pause
// of new entries, the credentials that the operator sets, Claude's tokens and a Saxo login's code.
func TestTheConsoleWritesFiveTablesAndNoOther(t *testing.T) {
	const root = "../"
	writers := map[string]map[string]bool{} // by the name of the method, the tables that it writes
	for _, file := range parsedIn(t, root+"postgres", false) {
		for _, one := range file.Decls {
			if method, is := one.(*ast.FuncDecl); is && method.Recv != nil {
				if tables := tablesWritten(method); len(tables) > 0 {
					writers[method.Name.Name] = tables
				}
			}
		}
	}
	if len(writers) < 40 {
		t.Fatalf("only %d methods of the database write", len(writers))
	}
	may := []string{"credential", "credential_check", "mcp_token", "saxo_auth_code", "trade_risk_state"}
	written := map[string]bool{}
	for path, file := range parsedIn(t, root+"admin", true) {
		if tables := tablesWritten(file); len(tables) > 0 {
			t.Errorf("%s writes %v itself: that is internal/postgres's to do", path, slices.Sorted(maps.Keys(tables)))
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if called, is := node.(*ast.CallExpr); is {
				if selector, is := called.Fun.(*ast.SelectorExpr); is {
					for table := range writers[selector.Sel.Name] {
						written[table] = true
						if !slices.Contains(may, table) {
							t.Errorf("%s calls %s, which writes %s", path, selector.Sel.Name, table)
						}
					}
				}
			}
			return true
		})
	}
	if found := slices.Sorted(maps.Keys(written)); !slices.Equal(found, may) {
		t.Errorf("the console writes %v", found)
	}
}

// composed is what the compose file says of each of WATA's services: those of its image, by container, but for the tool that is
// run by hand, which no start brings up.
func composed(t *testing.T) map[string]string {
	t.Helper()
	compose, err := os.ReadFile(filepath.Join("..", "..", "deploy", "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	_, services, _ := strings.Cut("\n"+string(compose), "\nservices:\n")
	found := map[string]string{}
	for _, one := range regexp.MustCompile(`(?m)^  ([a-z0-9_]+):\n(?:    .*\n|\s*#.*\n|\n)*`).FindAllStringSubmatch("\n"+services, -1) {
		if strings.Contains(one[0], "wata-base") && !strings.Contains(one[0], `profiles: ["tools"]`) {
			found[one[1]] = one[0]
		}
	}
	return found
}

// A deploy compares and moves the services of the compose file, each started by its own program, and each that reads a
// credential is given the key that opens it.
func TestADeployKnowsTheServicesOfTheComposeFile(t *testing.T) {
	services := composed(t)
	for _, s := range shipped.Services {
		said := services[s.Container]
		for _, line := range []string{`    command: ["/app/bin/` + s.Program() + `"]`, "      - WATA_APP_ROLE=" + s.Role} {
			if !strings.Contains(said, line+"\n") {
				t.Errorf("%s: %q is not in the compose file", s.Container, line)
			}
		}
		if key := "../../keys/" + s.Role + ":/app/keys/own:ro"; strings.Contains(said, key) != slices.Contains(vault.Roles, s.Role) {
			t.Errorf("%s: reads credentials: %t, is given its key: %t", s.Container, slices.Contains(vault.Roles, s.Role), strings.Contains(said, key))
		}
		// Where WATA has several servers, each but the one that restarts them waits for its own to lead.
		for _, line := range []string{"      - " + lease.Variable + "=${" + lease.Variable + ":-}\n", "- " + lease.Folder + ":" + lease.Folder + ":ro\n"} {
			if strings.Contains(said, line) != (s.Role != "service_control") {
				t.Errorf("%s: %q is in the compose file: %t", s.Container, line, strings.Contains(said, line))
			}
		}
		delete(services, s.Container)
	}
	if len(services) > 0 {
		t.Errorf("a deploy knows nothing of %v", slices.Sorted(maps.Keys(services)))
	}
	// The samples of the disk, where the collector writes them on the server and where the console reads them.
	if mounted := "../../" + sampling.Folder + ":/app/" + sampling.Folder + ":ro"; !strings.Contains(composed(t)["admin1"], mounted) {
		t.Errorf("admin1 does not mount %s", mounted)
	}
}

// The services of the compose file, those that may be restarted, their order, and those that the Configuration page names are the
// same ones.
func TestTheServicesAreTheSameEverywhere(t *testing.T) {
	services := composed(t)
	delete(services, "service_control1") // it restarts the others, and not itself
	containers := slices.Sorted(maps.Keys(services))
	may := control.Containers()
	if held := slices.Sorted(maps.Values(may)); !slices.Equal(held, containers) {
		t.Errorf("the control service may restart %v, and the compose file has %v", held, containers)
	}
	if order := slices.Sorted(slices.Values(deploy.Order)); !slices.Equal(order, slices.Sorted(maps.Keys(may))) || deploy.Order[len(deploy.Order)-1] != "admin" {
		t.Errorf("services are restarted in the order %v", deploy.Order)
	}
	named := map[string]string{}
	for _, one := range catalog.Object().Objects("services") {
		named[one.Text("id")] = one.Text("container")
	}
	if !maps.Equal(named, may) {
		t.Errorf("the Configuration page names %v", named)
	}
	for id := range may {
		if deploy.Trades(id) != control.Trades(id) {
			t.Errorf("%s trades for one of the two and not for the other", id)
		}
	}
}
