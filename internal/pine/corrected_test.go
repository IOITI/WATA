package pine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// Python reads an hour by the places of its characters: 2115 was 21:05, and 21:60 was 22:00.
func TestARestartTimeIsATimeOfDayOrIsRefused(t *testing.T) {
	for _, clock := range []string{"2115", "21-15", "21:5", "21:60", "24:00", "", "9:15", " 9:15", "21:15:30", "21:15\n", "+9:15", "٢١:١٥", "aa:bb"} {
		if minute, err := RestartMinute(clock); err == nil || !strings.Contains(err.Error(), "HH:MM") {
			t.Errorf("%q: %d, %v", clock, minute, err)
		}
	}
}

func TestNoNameTakesALineBreakAfterIt(t *testing.T) {
	if _, err := CheckAsset(pyjson.Obj("provider", "capital", "key", "US100\n")); err == nil {
		t.Error("an epic and a line break after it make an asset")
	}
	if _, err := CheckInputs([]any{pyjson.Obj("id", "in_4\n", "value", 1)}); err == nil {
		t.Error("an input's id takes a line break after it")
	}
}

const twoLines = "//@version=6\nindicator(\"Two\")\nalertcondition(close > open, \"Up\")\n"

// Python gives a script kept with Windows line ends the fingerprint of those, and reads it back without them: the rule that
// pins it never runs, "changed on disk since the rule was saved".
func TestAScriptOfWindowsIsTheOneThatIsReadBack(t *testing.T) {
	scripts := NewScripts(t.TempDir())
	made, err := scripts.Create(Draft{Name: "Two", Source: strings.ReplaceAll(twoLines, "\n", "\r\n")})
	if err != nil {
		t.Fatal(err)
	}
	if source, err := scripts.Source(made.ID, 1); err != nil || source != twoLines {
		t.Errorf("read back: %q, %v", source, err)
	}
	pinned, _, err := NewRules(scripts).Pin(made.ID, 1)
	if err != nil || pinned.SHA256 != digest(twoLines) {
		t.Errorf("its fingerprint is %s, %v", pinned.SHA256, err)
	}
	// Saved again with those line ends, it is the same script: no version more.
	again := strings.ReplaceAll(twoLines, "\n", "\r\n")
	if saved, err := scripts.Save(made.ID, 1, Change{Source: &again}); err != nil || saved.Version != 1 {
		t.Errorf("saved again: version %d, %v", saved.Version, err)
	}
}

// One that Python kept so has the fingerprint of its file: it is the script that was pinned, and runs.
func TestAScriptPythonKeptOfWindowsStillRuns(t *testing.T) {
	folder := t.TempDir()
	scripts := NewScripts(folder)
	made, err := scripts.Create(Draft{Name: "Two", Source: twoLines})
	if err != nil {
		t.Fatal(err)
	}
	kept := strings.ReplaceAll(twoLines, "\n", "\r\n")
	path := filepath.Join(folder, "scripts", made.ID, "v0001.pine")
	if err := os.WriteFile(path, []byte(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	rule := &Rule{Name: "On it", Script: Pin{ID: made.ID, Version: 1, SHA256: digest(kept)}}
	if err := NewRules(scripts).Verify(rule); err != nil {
		t.Errorf("it is not the one that was pinned: %v", err)
	}
	if err := os.WriteFile(path, []byte(kept+"// more\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := NewRules(scripts).Verify(rule); err == nil {
		t.Error("changed by hand, it is still taken for the one that was pinned")
	}
}
