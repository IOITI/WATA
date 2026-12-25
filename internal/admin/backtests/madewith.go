package backtests

import (
	"path/filepath"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/program"
)

// MadeWith is the fingerprint of the code that decides a run's result, which each run keeps: a run made with another is
// outdated. The build of the programs writes it beside them (internal/tools/programs). Programs that were not built
// together have none, and it is then "unknown" for each of their runs.
func MadeWith() string {
	beside, err := program.Beside("manifest.json")
	if err != nil {
		return "unknown"
	}
	return madeWithIn(filepath.Dir(beside))
}

func madeWithIn(folder string) string {
	if made, err := jsonfile.Object(filepath.Join(folder, "manifest.json")); err == nil {
		if value := made.Text("backtests"); value != "" {
			return value
		}
	}
	return "unknown"
}
