package luxalgo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A check is kept for its source, and for the PineTS it was made on: the built runner says which one a check would run
// on now.
func TestACheckMadeOnAnotherPineTSIsMadeAgain(t *testing.T) {
	folder := t.TempDir()
	runner := filepath.Join(folder, "runner.mjs")
	checker := NewChecker(NewStore(folder), New(quiet, nil), &studies{}, nil, runner, quiet)
	if err := checker.Store.Record(pyjson.Obj("slug", "one", "sha256", sha256Of("source"), "pinets", "0.13.1+zone-format")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		written string // the runner; "" for none built
		kept    bool
	}{
		{"", true},
		{`say({ pinets: "0.13.1+zone-format" })`, true},
		{`say({ pinets: "0.14.0" })`, false},
		{"nothing said", true},
	} {
		if c.written != "" {
			if err := os.WriteFile(runner, []byte(c.written), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if kept, err := checker.kept("one", "source"); err != nil || kept != c.kept {
			t.Errorf("%q: kept %v, %v", c.written, kept, err)
		}
	}
	if kept, err := checker.kept("one", "another source"); err != nil || kept {
		t.Error("another source", kept, err)
	}
}
