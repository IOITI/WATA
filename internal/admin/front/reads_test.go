package front

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
)

// Every GET of the console's is in the list, compared or not and why, and the list names no other.
func TestReadsAreTheConsoles(t *testing.T) {
	looking := looking(t)
	var served []string
	for _, path := range looking.Reads() {
		if path != "/assets/{path:path}" && path != "/{path:path}" {
			served = append(served, path)
		}
	}
	listed := []string{}
	for _, one := range reads {
		listed = append(listed, one.path)
	}
	slices.Sort(served)
	slices.Sort(listed)
	if !slices.Equal(served, listed) {
		for _, path := range served {
			if !slices.Contains(listed, path) {
				t.Errorf("not listed: %s", path)
			}
		}
		for _, path := range listed {
			if !slices.Contains(served, path) {
				t.Errorf("listed, not served: %s", path)
			}
		}
		if len(served) != len(listed) {
			t.Errorf("%d served, %d listed", len(served), len(listed))
		}
	}
}

func looking(t *testing.T) *admin.Looking {
	t.Helper()
	example, err := os.ReadFile(filepath.Join("..", "..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse([]byte(strings.ReplaceAll(string(example), `"/app/`, `"`+t.TempDir()+`/`)))
	if err != nil {
		t.Fatal(err)
	}
	made, err := admin.Look(c, &logging.Log{Logger: slog.New(slog.DiscardHandler), Secrets: &logging.Secrets{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(made.Close)
	return made
}

func TestWhichReadAPathIs(t *testing.T) {
	for path, want := range map[string]string{
		"/api/backtests":                             "/api/backtests",
		"/api/backtests/paper":                       "/api/backtests/paper",
		"/api/backtests/20260101-ab":                 "/api/backtests/{run_id}",
		"/api/backtests/paper/live":                  "/api/backtests/paper/live",
		"/api/backtests/x/days/2026-01-02/indicator": "/api/backtests/{run_id}/days/{day}/indicator",
		"/api/data/assets/capital/US100/live":        "/api/data/assets/{provider}/{key}/live",
		"/api/backtests/":                            "",
		"/api/nothing":                               "",
		"/mcp":                                       "",
	} {
		found, is := match(path)
		if found.path != want || is != (want != "") {
			t.Errorf("%s: %q %v, want %q", path, found.path, is, want)
		}
	}
}
