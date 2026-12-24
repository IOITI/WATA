package rulehistory

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// A line that cannot be read is passed over, one that was cut among them; one that cannot be written is said, and nothing
// else comes of it.
func TestAHistoryThatCannotBeReadOrWritten(t *testing.T) {
	folder := t.TempDir()
	var said strings.Builder
	history := New(folder, slog.New(slog.NewTextHandler(&said, nil)))
	if lines, err := history.Lines(); err != nil || len(lines) != 0 {
		t.Errorf("no file: %v, %v", lines, err)
	}
	path := filepath.Join(folder, "rules.history.jsonl")
	if err := os.WriteFile(path, []byte("{\"rule_id\":\"a\"}\nnot a line\n[1]\n\n{\"rule_id\":\"b\"}\n{\"rule_id\":\"c"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := history.Lines()
	if err != nil || len(lines) != 2 || lines[0].Text("rule_id") != "a" || lines[1].Text("rule_id") != "b" {
		t.Errorf("read %v, %v", lines, err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	history.append(pyjson.Obj("rule_id", "d"))
	if !strings.Contains(said.String(), "could not be written") {
		t.Errorf("said %q", said.String())
	}
}
