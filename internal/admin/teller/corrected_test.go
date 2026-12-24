package teller

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// broken is an agent one of whose conversations cannot be read.
type broken struct{ agent }

func (b *broken) Conversation(ctx context.Context, id string) (*pyjson.Object, error) {
	if id == "unread" {
		return nil, errors.New("its file cannot be read")
	}
	return b.agent.Conversation(ctx, id)
}

func TestOneNoteKeepsNoOtherFromBeingTold(t *testing.T) {
	var sent []string
	teller := New(t.TempDir(), func(_ context.Context, text string) error { sent = append(sent, text); return nil },
		time.Now, func(text string) string { return text }, slog.New(slog.DiscardHandler))
	over := pyjson.Obj("title", "T", "requests", []any{pyjson.Obj("index", 0, "status", "done", "answer", pyjson.Obj("text", "All is said."))})
	teller.Read(&broken{agent{conversations: pyjson.Obj("day", over, "last", over)}})
	request := 0
	for _, note := range []Note{
		{Kind: Answer, Conversation: "unread", Request: &request},
		{Kind: Debrief, Conversation: "day", Request: &request, Label: "yesterday"},
		{Kind: Answer, Conversation: "last", Request: &request},
	} {
		if _, err := teller.Add(note); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := teller.TellDue(t.Context()); err != nil {
		t.Error(err)
	}
	if len(sent) != 2 || !strings.Contains(sent[0], "debrief of yesterday:\n\nAll is said.") || !strings.Contains(sent[1], "All is said.") {
		t.Errorf("%q is said", sent)
	}
	if left := teller.Notes(); len(left) != 1 || left[0].Get("conversation") != "unread" {
		t.Errorf("%v is still to tell", left)
	}
}
