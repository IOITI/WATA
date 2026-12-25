package backtests

import (
	"os"
	"path/filepath"
	"testing"
)

func TestARunIsKnownByWhatTheBuildWroteBesideThePrograms(t *testing.T) {
	folder := t.TempDir()
	for kept, want := range map[string]string{
		"":                              "unknown",
		"{":                             "unknown",
		`{"programs": {}}`:              "unknown", // built before the fingerprint was
		`{"backtests": 3}`:              "unknown",
		`{"backtests": "0123456789ab"}`: "0123456789ab",
	} {
		path := filepath.Join(folder, "manifest.json")
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if kept != "" {
			if err := os.WriteFile(path, []byte(kept), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := madeWithIn(folder); got != want {
			t.Errorf("%q gives %q, not %q", kept, got, want)
		}
	}
}
