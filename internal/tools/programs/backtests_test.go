package main

import (
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
)

const (
	// The fingerprint of the runs that are up to date, and the runner that is built of today's sources.
	ofToday       = "c4722d13d251cc35"
	runnerOfToday = "dd567c330923c9f1"
)

// tree is what the programs of this folder are made of.
func tree(t *testing.T) (map[string]listed, manifest) {
	t.Helper()
	t.Chdir("../../..")
	packages, err := list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	made, err := describe(packages)
	if err != nil {
		t.Fatal(err)
	}
	return packages, made
}

func TestTheRunsMadeBeforeAreStillOfToday(t *testing.T) {
	_, made := tree(t)
	if found := backtestsMadeWith(made.Files, runnerOfToday); found != ofToday {
		t.Errorf(`the code that decides a backtest's result has changed: its fingerprint is %s, and no longer %s.
Every run made until now will be marked outdated in the console.
- When the results change, and that is meant: write %[1]s in this test, and say it in the changelog.
- When they are the same: add "%[1]s": "%[2]s" to sameAs, with how you know it.`, found, ofToday)
	}
}

// The runner is no Go: what is built of it elsewhere is known here by its fingerprint alone.
func TestTheRunnerThatIsBuiltIsTheOneKnown(t *testing.T) {
	t.Chdir("../../..")
	built, err := runnerDigest(runnerFile)
	if err != nil {
		t.Fatal(err)
	}
	if built == "" {
		t.Skip("no runner is built here")
	}
	if built != runnerOfToday {
		t.Errorf(`the Pine runner built here is %s, and the one known is %s: build it again (npm run build:runner in admin_ui).
Still another, it has changed: write %[1]s in this test, and see what the test of the runs made before says.`, built, runnerOfToday)
	}
}

func TestEachPackageOfABacktestIsKnownToDecideOrToServe(t *testing.T) {
	packages, _ := tree(t)
	const module = "github.com/IOITI/wata/"
	needed := map[string]bool{}
	for _, program := range []string{"cmd/wata-backtest", "cmd/wata-turbo-model"} {
		for _, name := range append([]string{module + program}, packages[module+program].Deps...) {
			if name, ours := strings.CutPrefix(name, module); ours {
				needed[name] = true
			}
		}
	}
	if len(needed) < len(serves) {
		t.Fatal("go list tells nothing of the programs")
	}
	known := slices.Sorted(slices.Values(append(slices.Clone(decides), serves...)))
	if found := slices.Sorted(maps.Keys(needed)); !slices.Equal(found, known) {
		t.Errorf("a backtest is made of\n%s\nand backtests.go knows\n%s", strings.Join(found, "\n"), strings.Join(known, "\n"))
	}
}

func TestWhatDecidesChangesTheFingerprintAndNothingElseDoes(t *testing.T) {
	files := map[string]string{
		"internal/rules/entry.go": "1", "internal/rules/exit.go": "2", "internal/config/config.go": "3",
		"internal/market/data/macro_calendar.csv": "4", "internal/trader/trader.go": "5",
	}
	before := backtestsMadeWith(files, "runner")
	with := func(file, digest string) string {
		changed := maps.Clone(files)
		changed[file] = digest
		return backtestsMadeWith(changed, "runner")
	}
	for _, file := range []string{"internal/config/config.go", "internal/market/data/macro_calendar.csv", "internal/trader/trader.go"} {
		if with(file, "other") != before {
			t.Errorf("%s changes the fingerprint", file)
		}
	}
	if with("internal/rules/exit.go", "other") == before || with("internal/pynum/sum.go", "new") == before || backtestsMadeWith(files, "") == before {
		t.Error("a rule, a new file or the runner changed is not seen")
	}
	renamed := maps.Clone(files)
	renamed["internal/rules/sales.go"] = renamed["internal/rules/exit.go"]
	delete(renamed, "internal/rules/exit.go")
	if backtestsMadeWith(renamed, "runner") != before {
		t.Error("a file's name changes the fingerprint")
	}
}

func TestSameResultsLeadBackToTheRunsMadeBefore(t *testing.T) {
	files := map[string]string{"internal/rules/entry.go": "1"}
	second := backtestsMadeWith(files, "second")
	third := backtestsMadeWith(files, "third")
	defer func(kept map[string]string) { sameAs = kept }(sameAs)
	sameAs = map[string]string{second: "first", third: second}
	if a, b := backtestsMadeWith(files, "second"), backtestsMadeWith(files, "third"); a != "first" || b != "first" {
		t.Error("a chain of same results leads to", a, b)
	}
}

func TestEverySameResultIsSaidOfAFingerprint(t *testing.T) {
	for made, before := range sameAs {
		if len(made) != 16 || len(before) != 16 || strings.Trim(made+before, "0123456789abcdef") != "" {
			t.Errorf("%q is said to be the same as %q", made, before)
		}
	}
	for _, name := range slices.Concat(decides, serves) {
		if name != path.Clean(name) {
			t.Error(name, "is no package's path")
		}
	}
}
