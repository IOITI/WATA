package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
)

// A backtest keeps the fingerprint of the code it was made with. The console says that a run is outdated when its own is
// another, and offers to make it again. It is made here, where the code is, and read beside the programs.

// decides are the packages whose code a run's result rests on.
var decides = []string{
	"cmd/wata-backtest", "cmd/wata-turbo-model",
	"internal/backtest", "internal/backtest/edge", "internal/backtest/figures", "internal/backtest/modelled",
	"internal/backtest/reconciliation", "internal/backtest/recorded", "internal/backtest/regimes", "internal/backtest/robustness",
	"internal/backtest/settings", "internal/backtest/simulated", "internal/backtest/sweep",
	"internal/bars", "internal/history", "internal/market", "internal/rules", "internal/rules/entrylimit", "internal/rules/twoparts",
	"internal/trades", "internal/turbo",
	"internal/pine", "internal/pine/replay", "internal/pine/runner",
	"internal/pynum", "internal/pyrand", "internal/pytime",
}

// serves are the others that the same programs are made of: how a run is started, read, logged and written down.
var serves = []string{
	"internal/config", "internal/disk", "internal/fault", "internal/jsonfile", "internal/lease", "internal/logging", "internal/pause",
	"internal/plain", "internal/postgres", "internal/process", "internal/program", "internal/pyjson", "internal/pytext", "internal/vault",
}

// runnerFile is PineTS and WATA's runner around it, built by admin_ui: it decides too.
const runnerFile = "src/ta_engine/runner/runner.mjs"

// sameAs gives, for a fingerprint, the one before it whose results are the same: the runs made with that one are not
// outdated. Each says how that is known.
var sameAs = map[string]string{
	// The Go in the Python's place: the same files for every run made by both (docs/go-port/README.md). Changed since then:
	// what Upkeep says when a calendar nears its end, which no run asks.
	"09445c9196deeabb": "c4722d13d251cc35",
	// v1.5.0: orders may be sized to the day's loss, and the Pine runner does the same with less work. Without the first, which
	// none of the runs made before has, 300 runs made up of every kind (conformance/backtests.py, seed 2026) by v1.4.0's program
	// and by this one left the same 3,340 files. With v1.4.0's runner and with this one, 300 made up of scripts, half of them of
	// one long enough to be cut in pieces, left the same 2,697; and each answered the same, letter for letter, of the live
	// script on fifteen recorded days.
	"17c5f7eaf872c543": "c4722d13d251cc35",
	// v1.8.0: a run may sell in two parts and buy with a limit. Without either, which none of the runs made before has, 600
	// runs made up of every kind (conformance/backtests.py, 300 of seed 2026 and 300 of seed 1229) by v1.7.0's program and by
	// this one left the same 5,984 files, byte for byte.
	"2b5f49d2189dac76": "c4722d13d251cc35",
}

// backtestsMadeWith is the fingerprint, from those of every file of the programs and from the runner's.
func backtestsMadeWith(files map[string]string, runner string) string {
	var parts []string
	for file, digest := range files {
		// Not the days of the calendars, which a run notes apart, nor the name of a file.
		if strings.HasSuffix(file, ".go") && slices.Contains(decides, path.Dir(file)) {
			parts = append(parts, path.Dir(file)+" "+digest)
		}
	}
	slices.Sort(parts)
	sum := sha256.Sum256([]byte(strings.Join(append(parts, "runner "+runner), "\n")))
	made := hex.EncodeToString(sum[:])[:16]
	for before, same := sameAs[made]; same; before, same = sameAs[made] {
		made = before
	}
	return made
}

// runnerDigest is the fingerprint of the runner that is built, empty when none is.
func runnerDigest(name string) (string, error) {
	content, err := os.ReadFile(name)
	if os.IsNotExist(err) {
		return "", nil
	}
	return fmt.Sprintf("%x", sha256.Sum256(content))[:16], err
}
