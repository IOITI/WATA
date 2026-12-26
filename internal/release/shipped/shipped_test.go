package shipped

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// release is a made-up one in a folder: each of its programs is made of a file of its own and of a library.
func release(t *testing.T, changes map[string]string) string {
	t.Helper()
	root := t.TempDir()
	made := built{Go: "go1.27.5", Programs: map[string]program{}, Files: map[string]string{}, Backtests: "c4722d13d251cc35"}
	files := map[string]string{
		"VERSION":                         "1.2.0\n",
		"src/admin/static/index.html":     "<html>",
		"src/admin/static/assets/app.js":  "app",
		"src/admin/static/.DS_Store":      "nobody's",
		"src/ta_engine/runner/runner.mjs": "run",
		"src/ta_engine/checker/check.mjs": "check",
	}
	for _, s := range Services {
		for _, name := range append([]string{s.Program()}, s.Children...) {
			made.Programs[name] = program{Files: []string{"cmd/" + name + "/main.go"}, Modules: map[string]string{"example.org/" + name: "v1.0.0"}}
			made.Files["cmd/"+name+"/main.go"] = "digest of " + name
			files["bin/"+name] = "a program"
		}
	}
	for name, value := range changes {
		if _, is := made.Files[name]; is {
			made.Files[name] = value
		} else {
			files[name] = value
		}
	}
	written, err := json.Marshal(made)
	if err != nil {
		t.Fatal(err)
	}
	files["bin/manifest.json"] = string(written)
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func manifestOf(t *testing.T, root string) *pyjson.Object {
	t.Helper()
	found, err := Manifest(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAServiceRunsItsProgramItsChildrenAndWhatTheyRead(t *testing.T) {
	found := manifestOf(t, release(t, nil))
	if found.Text("version") != "1.2.0" || found.In("containers").Len() != len(Services) || found.In("platform").Text("go") != "go1.27.5" {
		t.Errorf("%v", found)
	}
	for container, want := range map[string][]string{
		"trader1":    {"cmd/wata-trader/main.go"},
		"ta_engine1": {"cmd/wata-ta-engine/main.go", "src/ta_engine/runner/runner.mjs"},
		"admin1": {
			"cmd/wata-admin/main.go", "cmd/wata-away/main.go", "cmd/wata-backtest/main.go", "cmd/wata-dukascopy/main.go", "cmd/wata-study/main.go",
			"cmd/wata-turbo-model/main.go", "src/admin/static/assets/app.js", "src/admin/static/index.html",
			"src/ta_engine/checker/check.mjs", "src/ta_engine/runner/runner.mjs",
		},
	} {
		runs := found.In("containers").In(container).In("go")
		if files, _ := runs.Get("files").([]string); !slices.Equal(files, want) {
			t.Errorf("%s runs %v", container, files)
		}
		for _, file := range want {
			if found.In("files").Text(file) == "" {
				t.Errorf("%s has no digest", file)
			}
		}
	}
	if libraries := found.In("containers").In("admin1").In("go").In("distributions"); libraries.Len() != 6 || libraries.Text("example.org/wata-study") != "v1.0.0" {
		t.Errorf("%v", libraries)
	}
}

func TestAChangeIsOfTheServicesThatRunIt(t *testing.T) {
	before := manifestOf(t, release(t, nil))
	for changed, want := range map[string][]string{
		"cmd/wata-trader/main.go":         {"trader1"},
		"cmd/wata-backtest/main.go":       {"admin1"},
		"src/admin/static/index.html":     {"admin1"},
		"src/ta_engine/checker/check.mjs": {"admin1"},
		"src/ta_engine/runner/runner.mjs": {"admin1", "ta_engine1"},
		"VERSION":                         nil,
		"README.md":                       nil,
	} {
		after := manifestOf(t, release(t, map[string]string{changed: "another"}))
		var found []string
		for _, s := range Services {
			was, is := before.In("containers").In(s.Container).In("go"), after.In("containers").In(s.Container).In("go")
			if was.Text("code") != is.Text("code") {
				found = append(found, s.Container)
			}
			if was.Text("libraries") != is.Text("libraries") {
				t.Errorf("%s: the libraries of %s", changed, s.Container)
			}
		}
		if !slices.Equal(found, want) {
			t.Errorf("%s changes %v", changed, found)
		}
	}
}

// A release whose build made no program of a service has nothing of it, and one that was not built says so.
func TestAReleaseThatHoldsNoProgramOfAServiceHasNothingOfIt(t *testing.T) {
	root := release(t, nil)
	path := filepath.Join(root, "bin", "manifest.json")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.ReplaceAll(content, []byte(`"wata-trader":`), []byte(`"wata-other":`)), 0o600); err != nil {
		t.Fatal(err)
	}
	if containers := manifestOf(t, root).In("containers"); containers.In("trader1").Has("go") || !containers.In("scheduler1").Has("go") {
		t.Errorf("%v", containers)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if found, err := Manifest(t.Context(), root); err == nil {
		t.Errorf("%v", found)
	}
}

type listed struct {
	ImportPath string
	Dir        string
	Name       string
	GoFiles    []string
	Deps       []string
}

var startedByName = regexp.MustCompile(`"(wata-[a-z-]+)"`)

// Services says what each starts and reads. It is held to the code: a program or a folder that a service comes to use, and
// that is not said there, would be changed by a release without the service being made again.
func TestWhatAServiceRunsIsWhatItsCodeNames(t *testing.T) {
	printed, err := exec.Command("go", "list", "-deps", "-json=ImportPath,Dir,Name,GoFiles,Deps", "github.com/IOITI/wata/cmd/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	packages := map[string]listed{}
	for decoder := json.NewDecoder(bytes.NewReader(printed)); ; {
		var one listed
		if err := decoder.Decode(&one); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		packages[one.ImportPath] = one
	}
	named := func(program string) string {
		main := "github.com/IOITI/wata/cmd/" + program
		if packages[main].Name != "main" {
			t.Fatalf("cmd/%s is no program", program)
		}
		var all strings.Builder
		for _, path := range append(packages[main].Deps, main) {
			if !strings.HasPrefix(path, "github.com/IOITI/wata/") {
				continue
			}
			for _, file := range packages[path].GoFiles {
				text, err := os.ReadFile(filepath.Join(packages[path].Dir, file))
				if err != nil {
					t.Fatal(err)
				}
				all.Write(text)
			}
		}
		return all.String()
	}
	own := map[string]bool{}
	for _, s := range Services {
		own[s.Program()] = true
	}
	for _, s := range Services {
		text := named(s.Program())
		var starts []string
		for _, found := range startedByName.FindAllStringSubmatch(text, -1) {
			if _, is := packages["github.com/IOITI/wata/cmd/"+found[1]]; is && !own[found[1]] {
				starts = append(starts, found[1])
			}
		}
		slices.Sort(starts)
		if starts = slices.Compact(starts); !slices.Equal(starts, s.Children) {
			t.Errorf("%s starts %v, and Services says %v", s.Container, starts, s.Children)
		}
		for _, child := range s.Children {
			text += named(child)
		}
		for folder, words := range map[string]string{pages: `"src", "admin", "static"`, runner: `"runner.mjs"`, checker: `"check.mjs"`} {
			if strings.Contains(text, words) != slices.Contains(s.Reads, folder) {
				t.Errorf("%s and %s: Services says the contrary of the code", s.Container, folder)
			}
		}
	}
}

func looked(t *testing.T, checks []Check) (string, bool) {
	t.Helper()
	var out bytes.Buffer
	passed := Say(t.Context(), checks, &out)
	return out.String(), passed
}

func TestAReleaseIsCheckedWhole(t *testing.T) {
	root := release(t, nil)
	said, passed := looked(t, Checks(root))
	if !passed || !strings.HasPrefix(said, "ok      the release and its Node: WATA 1.2.0, Node v") ||
		!strings.Contains(said, "\nok      the programs: 16, built by go1.27.5\n") ||
		!strings.Contains(said, "\nok      what a backtest is made with: c4722d13d251cc35\n") || !strings.HasSuffix(said, "\nEvery check passed\n") {
		t.Errorf("%s", said)
	}
	for _, gone := range []string{"bin/wata-trader", "src/admin/static/index.html"} {
		if err := os.Remove(filepath.Join(root, gone)); err != nil {
			t.Fatal(err)
		}
	}
	// One that nobody may run is as one that is not there.
	if err := os.Chmod(filepath.Join(root, "bin", "wata-study"), 0o644); err != nil {
		t.Fatal(err)
	}
	said, passed = looked(t, Checks(root))
	if passed || !strings.Contains(said, "FAILED  the programs: missing: wata-study, wata-trader\n") ||
		!strings.Contains(said, "FAILED  the console's pages, the Pine runner and its checker: missing: src/admin/static/index.html\n") ||
		!strings.HasSuffix(said, "\n2 check(s) failed\n") {
		t.Errorf("%s", said)
	}
	if said, passed = looked(t, Checks(t.TempDir())); passed || strings.Count(said, "FAILED  ") != 4 {
		t.Errorf("%s", said)
	}
}

// What a check says goes to whoever installs, and into the output of a playbook.
func TestWhatIsWrongIsSaidOnALineWithoutItsSecrets(t *testing.T) {
	said, passed := looked(t, []Check{{"a file", func(context.Context) (string, error) {
		return "", errors.New("postgresql://wata:a-made-up-one@postgres1/wata\ncannot be read")
	}}})
	if passed || strings.Contains(said, "a-made-up-one") || strings.Count(said, "\n") != 2 || !strings.Contains(said, "cannot be read") {
		t.Errorf("%s", said)
	}
}
