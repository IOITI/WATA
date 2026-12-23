package backtests

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// decides is the code of WATA that a run's result rests on, a folder for all that is in it. While the Python is there, it
// is WATA's reference: a run is known by it whichever language made it.
var decides = []string{
	"src/backtest", "src/ta_engine/replay.py", "src/ta_engine/rules.py", "src/ta_engine/runner.py", "src/ta_engine/tickers.py",
	"src/ta_engine/signals.py", "src/ta_engine/settings.py", "src/ta_engine/bars.py", "src/ta_engine/source.py",
	"src/price_recorder/bars.py", "src/price_recorder/range_bars.py", "src/trade/async_services.py", "src/trade/fresh_quote.py",
	"src/trade/funds_retry.py", "src/trade/index_estimate.py", "src/trade/refused_entry.py", "src/trade/macro_calendar.py",
	"src/trade/market_calendar.py", "src/trade/account_guard.py", "src/trade/day_breakers.py", "src/trade/close_intents.py",
	"src/admin/analysis.py", "src/admin/prices.py", "src/admin/ta_rules.py", "src/price_history/files.py",
	"src/ta_engine/runner/runner.mjs", // PineTS and WATA's runner around it, built: counted when it is there
}

// Digest is the one of the code that decides a run's result, from the folder WATA is installed in.
func Digest(root string) string {
	digest := sha256.New()
	for _, part := range decides {
		if info, err := os.Stat(filepath.Join(root, part)); err == nil && info.IsDir() {
			for _, name := range modules(root, part) {
				add(digest, root, name)
			}
			continue
		}
		add(digest, root, part)
	}
	return hex.EncodeToString(digest.Sum(nil))[:16]
}

func add(digest hash.Hash, root, name string) {
	content, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		return
	}
	digest.Write([]byte(name))
	digest.Write(content)
}

// modules are the Python files under a folder, in the order of their paths.
func modules(root, part string) (names []string) {
	_ = filepath.WalkDir(filepath.Join(root, part), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".py") {
			name, _ := filepath.Rel(root, path)
			names = append(names, name)
		}
		return nil
	})
	slices.Sort(names)
	return names
}
