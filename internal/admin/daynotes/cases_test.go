package daynotes

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pytime"
)

// The notes hold 10,000 at most, and a line cut by a stop, or without its day, loses only itself.
func TestTheNotesHoldANumberAtMostAndACutLineLosesOnlyItself(t *testing.T) {
	root := t.TempDir()
	notes := New(root, func(text string) string { return text },
		func() time.Time { return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC) })
	one := Note{By: "claude:desk", Day: pytime.DateOf(time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)), Window: "day",
		Causes: []string{"gap"}, Text: "n"}
	if _, err := notes.Add(one); err != nil {
		t.Fatal(err)
	}
	line := `{"id":"n00000000","day":"2026-10-15","causes":["gap"]}` + "\n"
	content := strings.Repeat(line, mostNotes-1) + `{"id":"nodate"}` + "\n" + `{"id":"cut","day":"2026-10-1`
	if err := os.WriteFile(notes.path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	total := func() any {
		page, err := notes.Read(Query{Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		return page.Get("total")
	}
	if total() != mostNotes-1 {
		t.Fatal(total())
	}
	if err := os.WriteFile(notes.path, []byte(strings.Repeat(line, mostNotes)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := notes.Add(one); err == nil || !strings.Contains(err.Error(), "10,000 notes at most") || total() != mostNotes {
		t.Error(err, total())
	}
}
