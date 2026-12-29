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

// A note says which strategy it explains, and one that answers another is of its day and about the same strategy, which it
// takes from it when it says none. The operator writes some too.
func TestANoteIsAboutAStrategyAndAnswersAnother(t *testing.T) {
	notes := New(t.TempDir(), func(text string) string { return text },
		func() time.Time { return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC) })
	friday, monday := pytime.NewDate(2026, 10, 16), pytime.NewDate(2026, 10, 19)
	rule, other := Rule+":0123456789ab", Script+":0123456789ab"
	write := func(note Note) string {
		t.Helper()
		note.Window, note.Text = "day", "n"
		if note.Causes == nil {
			note.Causes = []string{"gap"}
		}
		found, err := notes.Add(note)
		if err != nil {
			t.Fatal(err)
		}
		return found.Text("id")
	}
	first := write(Note{By: "claude:desk", Day: friday, About: rule})
	silent := write(Note{By: "claude:desk", Day: friday})
	mine := write(Note{Operator: true, Day: friday, Answers: first, Causes: []string{"worked"}})
	write(Note{Operator: true, Day: friday, Answers: silent, About: other})

	kept, err := notes.Every()
	if err != nil || len(kept) != 4 {
		t.Fatal(kept, err)
	}
	if kept[0].Get("by") != "claude:desk" || kept[2].Get("by") != "operator" {
		t.Errorf("by %v and %v", kept[0].Get("by"), kept[2].Get("by"))
	}
	if _, err := notes.Add(Note{By: "operator", Day: friday, Window: "day", Text: "n", Causes: []string{"gap"}}); err == nil {
		t.Error("a name alone wrote under the operator's")
	}
	for i, want := range []string{rule, "", rule, other} {
		if got := kept[i].Text("about"); got != want {
			t.Errorf("note %d is about %q, not %q", i, got, want)
		}
	}
	if kept[1].Has("about") || kept[1].Has("answers") {
		t.Errorf("a note that says neither holds them: %v", kept[1])
	}
	if answered := Answered(kept); len(answered) != 2 || !answered[first] || !answered[silent] || answered[mine] {
		t.Errorf("answered: %v", answered)
	}

	for said, note := range map[string]Note{
		"its answer is about the same strategy": {Day: friday, Answers: first, About: other},
		"a note answers one of its own day":     {Day: monday, Answers: first},
		"No note n00000000":                     {Day: friday, Answers: "n00000000"},
		"answers is a note's id":                {Day: friday, Answers: "first"},
		"about is the strategy":                 {Day: friday, About: "rule:mine"},
	} {
		note.Operator, note.Window, note.Text, note.Causes = true, "day", "n", []string{"gap"}
		if _, err := notes.Add(note); err == nil || !strings.Contains(err.Error(), said) {
			t.Errorf("%q: %v", said, err)
		}
	}
	if kept, _ := notes.Every(); len(kept) != 4 {
		t.Errorf("%d notes once five were refused", len(kept))
	}
}
