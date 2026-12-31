package catalog

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

const root = "../../.."

func example(t *testing.T) *pyjson.Object {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	return parsed(t, string(content)).(*pyjson.Object)
}

// textsOf are the texts written in a file of Go, but for the paths of its imports.
func textsOf(t *testing.T, path string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				text, err := strconv.Unquote(node.Value)
				if err != nil {
					t.Fatal(err)
				}
				found = append(found, text)
			}
		}
		return true
	})
	return found
}

// textsWritten are the texts of every program, by file, but for those of this package.
func textsWritten(t *testing.T) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	for _, folder := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, folder), func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") &&
				!strings.Contains(path, "/admin/catalog/") {
				found[strings.TrimPrefix(path, root+"/")] = textsOf(t, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return found
}

func TestEveryKeyOfTheExampleIsDescribed(t *testing.T) {
	for _, one := range Unknown(example(t)) {
		t.Errorf("etc/config_example.json has %v, which catalog.json does not describe", one.Get("path"))
	}
}

// A path the code names is described, or is the start of some that are: a section read whole.
func TestEveryPathTheCodeNamesIsDescribed(t *testing.T) {
	path := regexp.MustCompile(`^(admin|authentication|duckdb|logging|postgresql|rabbitmq|reporting|telegram|trade|webserver)(\.[A-Za-z_]+)+$`)
	others := []string{
		"telegram.bot", "webserver.token", "postgresql.password", // what a secret is called
		"postgresql.conf", // PostgreSQL's own file
	}
	for file, texts := range textsWritten(t) {
		for _, text := range texts {
			if path.MatchString(text) && !slices.Contains(others, text) && !isDescribed(text) &&
				!isDescribed(strings.TrimSuffix(PathOf(text), ".rule_config.")) {
				t.Errorf("%s names %s, which catalog.json does not describe", file, text)
			}
		}
	}
}

func isDescribed(path string) bool {
	return Lookup(path) != nil || slices.ContainsFunc(Params(), func(param *Param) bool {
		return strings.HasPrefix(param.Path, path+".") || strings.HasPrefix(param.Path, path+"[")
	})
}

// The files that read a section key by key. Each word there that could be a key's is one described, or one named here as
// something else: a setting is not added in silence.
var sectionsRead = []struct{ file, sections, others string }{
	{"internal/admin/settings.go", "admin admin.persistant", "admin traefik"},
	{"internal/admin/agent/settings.go", "admin.ai_agent", "anthropic low medium high xhigh max"},
	{"internal/admin/endpoint/limits.go", "admin.mcp", ""},
	{"internal/capital/settings.go", "trade.config.capital_feed admin.persistant", "admin persistant epic label"},
	{"internal/history/recorder.go", "trade.config.price_recorder trade.rules[market_hours].rule_config", "label uic asset_type market_hours market_closed_dates"},
	{"internal/market/news.go", "trade.rules[macro_news].rule_config", "date time_new_york event covers"},
	{"internal/pine/settings.go", "trade.config.ta_engine trade.config.signal_polling", "node"},
}

func TestEveryKeyASectionReadsIsDescribed(t *testing.T) {
	key := regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	for _, one := range sectionsRead {
		others := strings.Fields(one.others)
		for _, text := range textsOf(t, filepath.Join(root, one.file)) {
			described := slices.ContainsFunc(strings.Fields(one.sections), func(section string) bool { return isDescribed(section + "." + text) })
			if key.MatchString(text) && !described && !slices.Contains(others, text) {
				t.Errorf("%s: %q is no key described of %s", one.file, text, one.sections)
			}
		}
	}
}

// What nothing reads any more is said to be, or goes.
func TestEachEntryIsInTheExampleOrReadByTheCode(t *testing.T) {
	inExample, texts := Flatten(example(t)), map[string]bool{}
	for _, some := range textsWritten(t) {
		for _, text := range some {
			texts[text[strings.LastIndex(text, ".")+1:]] = true
		}
	}
	for _, param := range Object().Objects("params") {
		path := param.Text("path")
		if inExample.Has(path) || param.Text("kind") == "rule" || strings.Contains(path, "[*]") {
			continue
		}
		// Absent from the example: the code reads it, and does without it.
		if key := path[strings.LastIndexAny(path, ".]")+1:]; !texts[key] || param.Get("optional") != true {
			t.Errorf("%s is neither in the example nor read by the code, or is not said to be optional", path)
		}
	}
}

func TestTheEntriesAreWellFormed(t *testing.T) {
	kinds := strings.Fields("int number bool text enum time timezone dates map rows strings numbers rule json secret")
	ids := func(list string) (all []string) {
		for _, one := range Object().Objects(list) {
			all = append(all, one.Text("id"))
		}
		return all
	}
	services, consumers, groups := ids("services"), ids("consumers"), ids("groups")
	seen, grouped, reading := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, param := range Object().Objects("params") {
		path := param.Text("path")
		wrong := func(what string) { t.Errorf("%s: %s", path, what) }
		if seen[path] {
			wrong("is described twice")
		}
		seen[path], grouped[param.Text("group")] = true, true
		if !slices.Contains(kinds, param.Text("kind")) || !slices.Contains([]string{Editable, Server, Credential, Unused}, param.Text("access")) ||
			!slices.Contains([]string{Trading, Service, Nothing}, param.Text("risk")) || !slices.Contains(groups, param.Text("group")) {
			wrong("is of a kind, an access, a risk or a group that is none")
		}
		if param.Text("label") == "" || param.Text("help") == "" {
			wrong("lacks its label or what it does")
		}
		for _, reader := range texts(param, "readers") {
			reading[reader] = true
			if !slices.Contains(services, reader) {
				wrong("is read by " + reader + ", no service")
			}
		}
		for _, consumer := range texts(param, "consumers") {
			if !slices.Contains(consumers, consumer) {
				wrong("is read by " + consumer + ", which is nothing")
			}
		}
		for _, related := range texts(param, "related") {
			if Lookup(related) == nil {
				wrong("works with " + related + ", which is not described")
			}
		}
		needs := func(when bool, fields ...string) {
			for _, field := range fields {
				if value := param.Get(field); when && (value == nil || !pyjson.Truthy(value)) {
					wrong("lacks its " + field)
				}
			}
		}
		access, kind := param.Text("access"), param.Text("kind")
		needs(access != Editable, "reason")
		needs(access == Server || access == Credential, "how")
		needs(kind == "rows", "columns")
		needs(kind == "enum", "choices")
		needs(kind == "map", "key_label", "value_label")
		if kind == "rule" && param.Get("optional") == true && param.Get("rule_default") == nil {
			wrong("lacks what the rule is when it is added")
		}
		if least, most, both := Lookup(path).Bounds(); both && least > most {
			wrong("is bounded the wrong way round")
		}
	}
	for _, one := range groups {
		if !grouped[one] {
			t.Errorf("the group %s holds nothing", one)
		}
	}
	for _, one := range services {
		if !reading[one] {
			t.Errorf("nothing is read by the service %s", one)
		}
	}
}

// The groups of a section follow each other, in the order of the menu: the page lists them as the menu does.
func TestEachGroupIsUnderASectionOfTheMenuInItsOrder(t *testing.T) {
	navigation, err := os.ReadFile(filepath.Join(root, "admin_ui", "src", "components", "navigation.ts"))
	if err != nil {
		t.Fatal(err)
	}
	var menu []string
	list := regexp.MustCompile(`MENU_SECTIONS: MenuSection\[\] = \[([^\]]*)\]`).FindSubmatch(navigation)
	for _, one := range regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(list[1], -1) {
		// The documentation has nothing to set.
		if section := string(one[1]); section != "Documentation" {
			menu = append(menu, section)
		}
	}
	if sections := texts(Object(), "sections"); !slices.Equal(sections, menu) {
		t.Errorf("the sections are %q, those of the menu %q", sections, menu)
	}
	var order []int
	for _, group := range Object().Objects("groups") {
		order = append(order, slices.Index(menu, group.Text("section")))
	}
	if !slices.IsSorted(order) || order[0] != 0 || len(slices.Compact(slices.Clone(order))) != len(menu) {
		t.Errorf("the groups are of the sections %v", order)
	}
}

func TestEachParameterIsUnderOneBlockOfItsGroupAndEachBlockHoldsSome(t *testing.T) {
	used := map[[2]string]bool{}
	for _, param := range Params() {
		if param.Block == "" || (param.Access == Unused) != (param.Block == unusedBlock) {
			t.Errorf("%s is under the block %q", param.Path, param.Block)
		}
		used[[2]string{param.Group, param.Block}] = true
	}
	for _, block := range Object().Objects("blocks") {
		of := [2]string{block.Text("group"), block.Text("id")}
		if !used[of] || block.Text("title") == "" {
			t.Errorf("the block %v holds nothing, has no title or is there twice", of)
		}
		delete(used, of)
	}
	for of := range used {
		t.Errorf("no block %v is described", of)
	}
}
