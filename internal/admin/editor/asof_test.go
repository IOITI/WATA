package editor

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A service reads config.json once, as it starts: the version it runs with is found among those that were kept, or is said not
// to be known. A version that was changed by hand on the server is kept by nobody.
func TestTheConfigurationAsItWasAtAMoment(t *testing.T) {
	e := &Editor{Path: filepath.Join(t.TempDir(), "config.json")}
	nine := time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local)
	at := func(minutes float64) time.Time { return nine.Add(time.Duration(minutes * float64(time.Minute))) }
	holds := func(path, content string, written time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, written, written); err != nil {
			t.Fatal(err)
		}
	}
	kept := func(content string, written, replaced time.Time) {
		t.Helper()
		holds(e.Path+".bak-"+replaced.Format(stamp), content, written)
	}
	kept(`{"version": 1}`, at(0), at(10))
	kept(`{"version": 2}`, at(10), at(20))
	// Changed by hand at 30, which keeps nothing of what it replaces, then saved from the page at 40.
	kept(`{"version": 4}`, at(30), at(40))
	kept(`no JSON`, at(40), at(50))
	holds(e.Path, `{"version": 6}`, at(50))
	holds(e.Path+".bak-by-hand", `{"version": 0}`, at(-60))

	for _, c := range []struct {
		minutes float64
		version any // nil when it is not known
		current bool
	}{
		{-1, nil, false}, {0, 1, false}, {9.9, 1, false}, {10, 2, false}, {19.9, 2, false},
		{21, nil, false}, {29, nil, false}, {30, 4, false}, {39, 4, false}, {45, nil, false}, {50, 6, true}, {500, 6, true},
	} {
		config, current := e.AsOf(at(c.minutes))
		if (config == nil) != (c.version == nil) || current != c.current {
			t.Errorf("at %v minutes: %v (still the file: %t), not version %v", c.minutes, config, current, c.version)
			continue
		}
		if version := config.Get("version"); c.version != nil && version != int64(c.version.(int)) {
			t.Errorf("at %v minutes: version %v, not %v", c.minutes, version, c.version)
		}
	}
	if err := os.Remove(e.Path); err != nil {
		t.Fatal(err)
	}
	if config, current := e.AsOf(at(500)); config != nil || current {
		t.Errorf("without a file: %v, %t", config, current)
	}
}
